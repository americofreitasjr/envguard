package setup

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/totp"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// fakeGoogle signs ID tokens for the next email in emails (verified unless listed in unverified).
func fakeGoogle(t *testing.T, emails []string, unverified map[string]bool) *httptest.Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	var mu sync.Mutex
	nonces := map[string]string{}
	n := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token",
			"jwks_uri": srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		n++
		code := "c" + string(rune('0'+n))
		nonces[code] = q.Get("nonce")
		mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?code="+code+"&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		code := r.PostFormValue("code")
		nonce := nonces[code]
		if len(emails) == 0 {
			mu.Unlock()
			http.Error(w, "no more accounts", http.StatusBadRequest)
			return
		}
		email := emails[0]
		emails = emails[1:]
		mu.Unlock()
		now := time.Now().Unix()
		payload, _ := json.Marshal(map[string]any{
			"iss": srv.URL, "aud": "cid", "sub": "s-" + email, "email": email, "email_verified": !unverified[email],
			"nonce": nonce, "iat": now, "exp": now + 600,
		})
		obj, _ := signer.Sign(payload)
		tok, _ := obj.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "token_type": "Bearer", "expires_in": 600, "id_token": tok})
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

var csrfRE = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

type harness struct {
	t      *testing.T
	page   string
	client *http.Client
	saved  *keystore.Config
}

func (h *harness) get() string {
	h.t.Helper()
	resp, err := h.client.Get(h.page)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		h.t.Fatalf("GET = %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'none'") {
		h.t.Fatal("CSP ausente")
	}
	return string(b)
}

func (h *harness) post(action string, form url.Values) (int, string) {
	h.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	if form.Get("csrf") == "" {
		m := csrfRE.FindStringSubmatch(h.get())
		if m == nil {
			h.t.Fatal("csrf não encontrado: " + h.get())
		}
		form.Set("csrf", m[1])
	}
	resp, err := h.client.PostForm(h.page+"/"+action, form)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func run(t *testing.T, srv *Server, flow func(h *harness)) (*Result, error) {
	t.Helper()
	return run2(t, srv, func(string) (string, bool, error) { return "/home/u/recuperacao-envguard.txt", false, nil }, flow)
}

// run2 is run with the test's own CreateRecovery.
func run2(t *testing.T, srv *Server, create func(string) (string, bool, error), flow func(h *harness)) (*Result, error) {
	t.Helper()
	h := &harness{t: t, client: &http.Client{Timeout: 10 * time.Second}}
	srv.Save = func(cfg keystore.Config) (string, error) { c := cfg; h.saved = &c; return "age1pub", nil }
	srv.CreateRecovery = create
	srv.Out = io.Discard
	if srv.Timeout == 0 {
		srv.Timeout = 10 * time.Second
	}
	var wg sync.WaitGroup
	srv.OpenBrowser = func(u string) error {
		h.page = u
		wg.Add(1)
		go func() { defer wg.Done(); flow(h) }()
		return nil
	}
	res, err := srv.Run(context.Background())
	wg.Wait()
	if res != nil && h.saved == nil {
		t.Fatal("resultado sem dispositivo salvo")
	}
	return res, err
}

func TestTOTPFlow(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var secret string
	res, err := run(t, &Server{Now: func() time.Time { return now }, Account: "pc", Hostname: "pc-casa"}, func(h *harness) {
		page := h.get()
		if !strings.Contains(page, `value="google"`) || !strings.Contains(page, "disabled") {
			t.Error("Google deveria aparecer desabilitado sem o cliente oficial")
		}
		if strings.Contains(page, `name="reauth"`) || strings.Contains(page, `name="cofre"`) {
			t.Error("o passo 1 deveria ter só o método (doc 06 J1)")
		}
		h.post("choose", url.Values{"method": {"totp"}})
		page = h.get()
		if !strings.Contains(page, `<svg class="qr"`) {
			t.Error("QR ausente")
		}
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(page)
		if m == nil {
			t.Fatal("chave manual ausente")
		}
		secret = strings.ReplaceAll(m[1], " ", "")
		if _, p := h.post("totp", url.Values{"code": {"000000"}}); !strings.Contains(p, "Código incorreto") {
			t.Error("código errado não avisou")
		}
		code, _ := totp.Code(secret, now)
		_, p := h.post("totp", url.Values{"code": {code}})
		if !strings.Contains(p, "Último passo") || !strings.Contains(p, "recuperacao-envguard.txt") || !strings.Contains(p, `value="pc-casa"`) {
			t.Error("passo 3 sem a chave criada ou sem o nome do computador preenchido")
		}
		if _, p := h.post("recovery", url.Values{"action": {"finish"}, "nome": {"Notebook do trabalho"}}); !strings.Contains(p, "Este computador está configurado") || !strings.Contains(p, "Notebook do trabalho") {
			t.Error("página final ausente ou sem o nome")
		}
	})
	if err != nil || res.Method != keystore.MethodTOTP || res.RecoveryPath == "" || res.PublicKey != "age1pub" || res.ReauthWindowSec != 0 || res.Name != "Notebook do trabalho" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestTOTPSavedSecretMatchesPage(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var shown string
	var saved *keystore.Config
	srv := &Server{Now: func() time.Time { return now }}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		shown = strings.ReplaceAll(m[1], " ", "")
		code, _ := totp.Code(shown, now)
		h.post("totp", url.Values{"code": {code}})
		saved = h.saved
		h.post("recovery", url.Values{"action": {"finish"}})
	})
	if err != nil || saved == nil || saved.TOTPSecret != shown || saved.Method != keystore.MethodTOTP {
		t.Fatalf("res=%+v err=%v saved=%+v", res, err, saved)
	}
}

func TestGoogleFlowTwoAccounts(t *testing.T) {
	g := fakeGoogle(t, []string{"a@example.com", "b@example.com", "c@example.com"}, nil)
	var saved *keystore.Config
	res, err := run(t, &Server{ClientID: "cid", ClientSecret: "sec", Issuer: g.URL, HTTPClient: g.Client()}, func(h *harness) {
		code, page := h.post("choose", url.Values{"method": {"google"}})
		if code != http.StatusOK || !strings.Contains(page, "a@example.com") || !strings.Contains(page, "Login confirmado") {
			i := strings.Index(page, `class="note`)
			t.Fatalf("login não concluiu: %d %s", code, page[i:min(len(page), i+300)])
		}
		h.post("google", nil)
		h.post("google", nil)
		page = h.get()
		if !strings.Contains(page, "b@example.com") || !strings.Contains(page, "c@example.com") {
			t.Fatal("contas extras ausentes")
		}
		h.post("remove", url.Values{"email": {"c@example.com"}})
		h.post("accounts", nil)
		saved = h.saved
		h.post("recovery", url.Values{"action": {"finish"}})
	})
	if err != nil || res.Method != keystore.MethodOIDC {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if saved == nil || strings.Join(saved.AllowedEmails, ",") != "a@example.com,b@example.com" || saved.ClientID != "cid" || saved.Issuer != g.URL {
		t.Fatalf("config salva inesperada: %+v", saved)
	}
}

func TestGoogleUnverifiedEmailRejected(t *testing.T) {
	g := fakeGoogle(t, []string{"x@example.com"}, map[string]bool{"x@example.com": true})
	_, err := run(t, &Server{ClientID: "cid", ClientSecret: "sec", Issuer: g.URL, HTTPClient: g.Client()}, func(h *harness) {
		_, page := h.post("choose", url.Values{"method": {"google"}})
		if !strings.Contains(page, "e-mail não verificado") || strings.Contains(page, "x@example.com") {
			t.Error("e-mail não verificado foi aceito")
		}
		h.post("cancel", nil)
	})
	if !IsCanceled(err) {
		t.Fatalf("esperava cancelamento, obteve %v", err)
	}
}

func TestCSRFAndCancel(t *testing.T) {
	_, err := run(t, &Server{}, func(h *harness) {
		if code, _ := h.post("choose", url.Values{"csrf": {strings.Repeat("0", 64)}, "method": {"totp"}}); code != http.StatusForbidden {
			t.Errorf("CSRF errado = %d", code)
		}
		resp, err := h.client.Get(strings.Replace(h.page, "/s/", "/s/x", 1))
		if err == nil {
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("caminho errado = %d", resp.StatusCode)
			}
			resp.Body.Close()
		}
		if _, page := h.post("cancel", nil); !strings.Contains(page, "Nada foi salvo") {
			t.Error("cancelamento sem confirmação")
		}
	})
	if !IsCanceled(err) {
		t.Fatalf("esperava cancelamento, obteve %v", err)
	}
}

func TestExpires(t *testing.T) {
	_, err := run(t, &Server{Timeout: 200 * time.Millisecond}, func(h *harness) {})
	if err != ErrExpired {
		t.Fatalf("esperava expiração, obteve %v", err)
	}
}

// "Já tenho um cofre": the remote is tested before anything is saved, kept in
// the device and cloned after saving; the done page explains how to give this
// computer access (doc 05 §7).
func TestExistingVault(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var prepared []string
	srv := &Server{Now: func() time.Time { return now }, Account: "pc",
		TestVault: func(remote string) error {
			if remote != "git@github.com:voce/envguard-cofre.git" {
				return errors.New("repositório não encontrado")
			}
			return nil
		},
		PrepareVault: func(remote string) (int, error) { prepared = append(prepared, remote); return 6, nil },
	}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		if m == nil {
			t.Fatal("chave manual ausente")
		}
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		_, page := h.post("totp", url.Values{"code": {code}})
		if !strings.Contains(page, "Seus segredos") || !strings.Contains(page, `value="novo" checked`) || h.saved != nil {
			t.Error("passo 2 ausente, sem o padrão 'novo', ou salvou antes da escolha")
		}
		if _, p := h.post("vault", url.Values{"cofre": {"existente"}}); !strings.Contains(p, "Informe o endereço") {
			t.Error("aceitou cofre existente sem endereço")
		}
		if _, p := h.post("vault", url.Values{"cofre": {"existente"}, "cofre_url": {"git@x:y/z.git"}}); !strings.Contains(p, "Não foi possível acessar o repositório do cofre") || strings.Contains(p, "repositório não encontrado") {
			t.Error("endereço inválido não avisou")
		}
		h.post("vault", url.Values{"cofre": {"existente"}, "cofre_url": {"git@github.com:voce/envguard-cofre.git"}})
		_, p := h.post("recovery", url.Values{"action": {"finish"}})
		if !strings.Contains(p, "a mesma do primeiro computador") {
			t.Error("página final não diz que a recuperação é a do primeiro computador")
		}
		if !strings.Contains(p, "trazido de git@github.com:voce/envguard-cofre.git (6 arquivos)") || !strings.Contains(p, "Dar acesso a outro computador") {
			t.Error("página final sem o cofre ou sem as instruções de acesso")
		}
	})
	if err != nil || res.VaultRemote != "git@github.com:voce/envguard-cofre.git" || res.VaultFiles != 6 || res.RecoveryPath != "" || !res.SharedRecovery {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if len(prepared) != 1 || prepared[0] != res.VaultRemote {
		t.Fatalf("PrepareVault = %v", prepared)
	}
}

// Perdi meu computador (doc 06 J5): the recovery key is checked before anything
// is saved, no new recovery key is created in the setup, and rotation comes
// checked by default (§13.2-2).
func TestLostComputer(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	dir := t.TempDir()
	key := filepath.Join(dir, "recuperacao-envguard.txt")
	other := filepath.Join(dir, ".env")
	for _, f := range []string{key, other} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{Now: func() time.Time { return now },
		TestVault:    func(string) error { return nil },
		PrepareVault: func(string) (int, error) { return 3, nil },
		OtherKeys: func() []Holder {
			return []Holder{{Name: "NOTE-ANA", Key: "age1qv0lw5kx8yhn3c6tu4rm9sa7ejdz2pgf5xq8w0nlk3vyt6hcmu4sr9qzj"}, {Name: "Notebook do trabalho", Key: "age1nmmp9aqefx36trzwsy4v9vyx53c0n5tdp0dkl86gjsfrd4v7lapsh7k3qx"},
				{Key: "age1semnome", Name: ""}, {Key: "age1anterior", Recovery: true}}
		},
		CheckRecovery: func(p string) error {
			if p != key {
				return errors.New("open: arquivo de identidade inválido")
			}
			return nil
		},
	}
	created := 0
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		_, page := h.post("totp", url.Values{"code": {code}})
		if !strings.Contains(page, `name="trocar" value="1" checked`) {
			t.Error("trocar a chave de recuperação deveria vir marcado")
		}
		u := "git@github.com:voce/envguard-cofre.git"
		if _, p := h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}}); !strings.Contains(p, "Informe onde está a chave") {
			t.Error("aceitou sem a chave de recuperação")
		}
		missing := filepath.Join(dir, "nao-existe.txt")
		if _, p := h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}, "recuperacao": {missing}}); !strings.Contains(p, "Não achei a chave de recuperação em "+missing+".") || strings.Contains(p, "no such file") || h.saved != nil {
			t.Error("caminho inexistente sem a mensagem certa, ou configuração salva antes")
		}
		if _, p := h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}, "recuperacao": {other}}); !strings.Contains(p, "Este arquivo não é uma chave de recuperação do EnvGuard.") || strings.Contains(p, "identidade") || h.saved != nil {
			t.Error("arquivo que não é a chave sem a mensagem certa, ou configuração salva antes")
		}
		h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}, "recuperacao": {key}, "trocar": {"1"}})
		// Who still has access (doc 06 §58.6): nothing comes marked.
		page = h.get()
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, "recuperar.html"), []byte(page), 0o600)
		}
		if strings.Count(page, `name="ficam"`) != 4 || strings.Contains(page, `value="age1nmmp9aqefx36trzwsy4v9vyx53c0n5tdp0dkl86gjsfrd4v7lapsh7k3qx" checked`) || !strings.Contains(page, "NOTE-ANA") {
			t.Error("não pergunta quais computadores ainda são seus")
		}
		// T461 (doc 06 §70): a key that is not proved to be of a computer.
		if !strings.Contains(page, "Chave sem nome") || strings.Count(page, "Pode ser uma chave de recuperação.") != 1 || !strings.Contains(page, "Diz ser uma chave de recuperação anterior") || strings.Count(page, "public key") != 2 {
			t.Error("não avisa que pode ser uma chave de recuperação")
		}
		h.post("recovery", url.Values{"action": {"finish"}, "ficam": {"age1nmmp9aqefx36trzwsy4v9vyx53c0n5tdp0dkl86gjsfrd4v7lapsh7k3qx", "age1inventada"}})
	})
	if !slices.Equal(res.Keep, []string{"age1nmmp9aqefx36trzwsy4v9vyx53c0n5tdp0dkl86gjsfrd4v7lapsh7k3qx"}) {
		t.Errorf("ficam: %v", res.Keep)
	}
	_ = created
	if err != nil || res.RecoverWith != key || !res.Rotate || res.RecoveryPath != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// T88: the WSL setup with the Windows side configured offers "Usar o mesmo
// cofre do Windows deste computador" first; choosing it clones that vault and
// asks the Windows home for access with this side's public key and name only.
func TestSameVault(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var asked []string
	srv := &Server{Now: func() time.Time { return now }, Account: "DEV-2024", Hostname: "DEV-2024 · WSL (Ubuntu)",
		TestVault:    func(string) error { return nil },
		PrepareVault: func(string) (int, error) { return 4, nil },
		SameVault: &SameVault{Side: "Windows", Where: "DEV-2024 · Windows", Remote: "git@github.com:ana/envguard-cofre.git",
			RequestAccess: func(pub, name string) error { asked = append(asked, pub, name); return nil }},
	}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		_, page := h.post("totp", url.Values{"code": {code}})
		i, j := strings.Index(page, "Usar o mesmo cofre do Windows deste computador"), strings.Index(page, "Primeiro computador")
		if i < 0 || j < i || !strings.Contains(page, `value="mesmo" checked`) {
			t.Error("a opção do mesmo cofre não vem primeiro e marcada")
		}
		_, p3 := h.post("vault", url.Values{"cofre": {"mesmo"}})
		// T201 (doc 06 §35.1): nothing is asked before the name is chosen.
		if len(asked) != 0 {
			t.Errorf("pediu acesso antes do nome: %q", asked)
		}
		if !strings.Contains(p3, "o pedido de acesso vai para o EnvGuard do Windows com este nome") {
			t.Error("o passo 3 não diz que o pedido sai com o nome")
		}
		_, p := h.post("recovery", url.Values{"action": {"finish"}, "nome": {"Notebook da Ana · WSL"}})
		if !strings.Contains(p, "Falta aprovar no EnvGuard do Windows") {
			t.Error("página final sem a aprovação no Windows")
		}
	})
	if err != nil || res.VaultRemote != "git@github.com:ana/envguard-cofre.git" || !res.SameVault || !res.SharedRecovery || res.RecoveryPath != "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	// T201: the Windows receives the name typed in step 3.
	if len(asked) != 2 || asked[0] != "age1pub" || asked[1] != "Notebook da Ana · WSL" || res.Name != "Notebook da Ana · WSL" {
		t.Fatalf("pedido de acesso = %q", asked)
	}
}

// T201: the request fails at the end of step 3: the last page says why and
// the setup still ends well.
func TestSameVaultRequestFails(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	srv := &Server{Now: func() time.Time { return now }, Hostname: "DEV-2024 · WSL (Ubuntu)",
		TestVault:    func(string) error { return nil },
		PrepareVault: func(string) (int, error) { return 4, nil },
		SameVault: &SameVault{Side: "Windows", Where: "DEV-2024 · Windows", Remote: "git@github.com:ana/envguard-cofre.git",
			RequestAccess: func(pub, name string) error { return errors.New("a interop não respondeu") }},
	}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		h.post("totp", url.Values{"code": {code}})
		h.post("vault", url.Values{"cofre": {"mesmo"}})
		_, p := h.post("recovery", url.Values{"action": {"finish"}})
		if !strings.Contains(p, "O EnvGuard do Windows não abriu") || !strings.Contains(p, "a interop não respondeu") {
			t.Error("página final sem o erro do pedido")
		}
	})
	if err != nil || !res.SameVault || res.AccessError == "" || res.Name != "DEV-2024 · WSL (Ubuntu)" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// T88: without a private repository on the Windows side, the option shows
// why and cannot be chosen.
func TestSameVaultNoRemote(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	srv := &Server{Now: func() time.Time { return now },
		TestVault:    func(string) error { return nil },
		PrepareVault: func(string) (int, error) { return 0, nil },
		SameVault:    &SameVault{Side: "Windows", Where: "DEV-2024 · Windows", RequestAccess: func(string, string) error { t.Error("pediu acesso"); return nil }},
	}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		_, page := h.post("totp", url.Values{"code": {code}})
		if !strings.Contains(page, `value="mesmo" disabled`) || !strings.Contains(page, "ligue o repositório privado no Windows primeiro") || !strings.Contains(page, `value="novo" checked`) {
			t.Error("a opção sem repositório não explica o porquê")
		}
		if _, p := h.post("vault", url.Values{"cofre": {"mesmo"}}); !strings.Contains(p, "Escolha uma das opções") || h.saved != nil {
			t.Error("aceitou o mesmo cofre sem repositório")
		}
		h.post("vault", url.Values{"cofre": {"novo"}})
		h.post("recovery", url.Values{"action": {"finish"}})
	})
	if err != nil || res.SameVault {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// T115 (doc 06 §26): in step 2, the repository address shows only with
// "Já uso" or "Perdi" and the recovery fields only with "Perdi", by CSS
// :has() (no script); without :has() everything shows, with the old hint.
// The server still ignores an address typed with "Primeiro computador".
func TestVaultStepShowsOnlyChosenFields(t *testing.T) {
	var b strings.Builder
	if err := pageTmpl.Execute(&b, pageData{State: stVault, VaultMode: "novo", VaultChoice: true}); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{
		`<label class="field so-repo" for="cofre_url">`,
		`<span class="field so-perdi"`, `<span class="so-perdi"`,
		`@supports selector(:has(*))`, `.so-repo, .so-perdi, .so-novo { display:none !important; }`,
		`form:has(input[name=cofre][value=existente]:checked) .so-repo`,
		`form:has(input[name=cofre][value=perdi]:checked) .so-repo`,
		`form:has(input[name=cofre][value=perdi]:checked) .so-perdi`,
		`@supports not selector(:has(*)) { .so-sem-has { display:inline; } }`,
		`<span class="so-sem-has">Só para as duas últimas opções. </span>Usa as credenciais do seu git; nenhum token é pedido nem guardado.`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("passo 2 sem %q", want)
		}
	}
	if strings.Count(page, "so-perdi") != 4 || strings.Count(page, "so-repo") != 4 {
		t.Error("campos marcados a mais ou a menos")
	}
	// The recovery fields live inside the "Perdi" option, and the address after the options.
	perdi := strings.Index(page, `value="perdi"`)
	if perdi < 0 || strings.Index(page, `name="recuperacao"`) < perdi || strings.Index(page, `name="trocar"`) < perdi || strings.Index(page, `name="cofre_url"`) < perdi {
		t.Error("ordem dos campos mudou")
	}

	now := time.Unix(1_800_000_000, 0)
	var prepared []string
	srv := &Server{Now: func() time.Time { return now },
		TestVault:    func(string) error { return nil },
		PrepareVault: func(remote string) (int, error) { prepared = append(prepared, remote); return 0, nil },
	}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		h.post("totp", url.Values{"code": {code}})
		h.post("vault", url.Values{"cofre": {"novo"}, "cofre_url": {"git@github.com:voce/envguard-cofre.git"}, "recuperacao": {"/media/pendrive/recuperacao-envguard.txt"}})
		h.post("recovery", url.Values{"action": {"finish"}})
	})
	if err != nil || res.VaultRemote != "" || len(prepared) != 1 || prepared[0] != "" || res.RecoverWith != "" {
		t.Fatalf("o endereço com 'Primeiro computador' não foi ignorado: res=%+v prepared=%q err=%v", res, prepared, err)
	}
}

// enrollTOTP goes through step 1 with the authenticator app.
func enrollTOTP(t *testing.T, h *harness, now time.Time) string {
	t.Helper()
	h.post("choose", url.Values{"method": {"totp"}})
	m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
	if m == nil {
		t.Fatal("chave manual ausente")
	}
	code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
	_, page := h.post("totp", url.Values{"code": {code}})
	return page
}

// The authenticator app is the recommended option (doc 06 §21.2); a disabled
// option never carries a badge.
func TestChooseRecommendsAuthenticator(t *testing.T) {
	_, err := run(t, &Server{}, func(h *harness) {
		page := h.get()
		i, j := strings.Index(page, `value="totp" checked`), strings.Index(page, `value="google"`)
		if i < 0 || j < 0 || i > j {
			t.Error("o app autenticador deveria vir primeiro e marcado")
		}
		if strings.Count(page, "Recomendado") != 1 || strings.Index(page, "Recomendado") > j {
			t.Error("o selo Recomendado deveria estar só no app autenticador")
		}
		if strings.Contains(page[j:], "badge") && strings.Index(page[j:], "badge") < strings.Index(page[j:], "</label>") {
			t.Error("selo numa opção desabilitada")
		}
		h.post("cancel", nil)
	})
	if !IsCanceled(err) {
		t.Fatal(err)
	}
}

// The QR and the steps sit side by side (the list shrinks), and the text does
// not depend on where the QR is.
func TestTOTPEnrollLayout(t *testing.T) {
	_, _ = run(t, &Server{}, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		page := h.get()
		if strings.Contains(page, "ao lado") || !strings.Contains(page, ".enroll ol { flex:1 1 240px; min-width:0; }") {
			t.Error("cadastro do app sem a lista que encolhe ou com 'ao lado'")
		}
		h.post("cancel", nil)
	})
}

// An empty name keeps the suggested one, so the computer is never "Sem nome".
func TestEmptyNameKeepsSuggested(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	res, err := run(t, &Server{Now: func() time.Time { return now }, Hostname: "DEV-2024 · Linux"}, func(h *harness) {
		enrollTOTP(t, h, now)
		if _, p := h.post("recovery", url.Values{"action": {"finish"}, "nome": {"   "}}); !strings.Contains(p, "<dt>Nome</dt><dd>DEV-2024 · Linux</dd>") {
			t.Error("página final sem o nome sugerido")
		}
	})
	if err != nil || res.Name != "DEV-2024 · Linux" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// Configured in another window meanwhile: a clear page in Portuguese, the
// setup ends and nothing is saved here.
func TestConfiguredElsewhere(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	srv := &Server{Now: func() time.Time { return now }}
	h := &harness{t: t, client: &http.Client{Timeout: 10 * time.Second}}
	srv.Save = func(keystore.Config) (string, error) {
		return "", &os.PathError{Op: "open", Path: "/x", Err: os.ErrExist}
	}
	srv.CreateRecovery = func(string) (string, bool, error) { return "", false, nil }
	srv.Out, srv.Timeout = io.Discard, 10*time.Second
	done := make(chan struct{})
	srv.OpenBrowser = func(u string) error {
		h.page = u
		go func() {
			defer close(done)
			h.post("choose", url.Values{"method": {"totp"}})
			m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
			code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
			_, p := h.post("totp", url.Values{"code": {code}})
			if !strings.Contains(p, "Este computador já está configurado") || strings.Contains(p, "file already exists") {
				t.Errorf("página sem o aviso claro: %s", p)
			}
		}()
		return nil
	}
	res, err := srv.Run(context.Background())
	<-done
	if res != nil || !errors.Is(err, ErrConfiguredElsewhere) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// Step 2 errors in plain Portuguese, without git's or the CLI's detail.
func TestVaultErrorMessages(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{vault.ErrNoGit, "instale o git"},
		{ErrVaultEmpty, "ainda não tem um cofre"},
		{errors.New("o remote está vazio; num primeiro computador, escolha começar um cofre novo"), "ainda não tem um cofre"},
		{errors.New("não foi possível acessar git@x:y.git: Could not read from remote repository."), "Confira o endereço"},
	} {
		got := vaultErrMsg(c.err)
		if !strings.Contains(got, c.want) || strings.Contains(got, "remote") || strings.Contains(got, "Could not") {
			t.Errorf("vaultErrMsg(%v) = %q", c.err, got)
		}
	}
}

// A wrong path shows a page of the EnvGuard, not the browser's.
func TestNotFoundPage(t *testing.T) {
	_, _ = run(t, &Server{}, func(h *harness) {
		resp, err := h.client.Get(h.page + "x")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(b), "Página não encontrada") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("404 = %d %s", resp.StatusCode, b)
		}
		h.post("cancel", nil)
	})
}

// With HomeNext the last page says the home opens next, instead of asking to
// type envguard in a terminal; without it, it names the shortcut too.
func TestDoneHomeNext(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, next := range []bool{true, false} {
		_, err := run(t, &Server{Now: func() time.Time { return now }, HomeNext: next}, func(h *harness) {
			enrollTOTP(t, h, now)
			_, p := h.post("recovery", url.Values{"action": {"finish"}})
			if next && (!strings.Contains(p, "O EnvGuard abre em seguida") || strings.Contains(p, `class="code-box"`)) {
				t.Error("HomeNext: página final sem 'A home abre em seguida' ou ainda com o comando")
			}
			if !next && (!strings.Contains(p, "atalho EnvGuard") || strings.Contains(p, "terminal:")) {
				t.Error("sem HomeNext: página final sem o atalho")
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// One setup per installation: a second one asks the first to open its page
// again and returns ErrAlreadyOpen; another installation is not answered.
func TestSingleSetup(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	reopened := make(chan string, 4)
	first := &Server{SinglePort: port, Install: "wsl:Ubuntu"}
	_, _ = run(t, first, func(h *harness) {
		page := h.page
		defer h.post("cancel", nil)
		h.get()
		// A second setup of the same installation.
		second := &Server{SinglePort: port, Install: "wsl:Ubuntu", Out: io.Discard,
			Save:           func(keystore.Config) (string, error) { return "", errors.New("não deveria salvar") },
			CreateRecovery: func(string) (string, bool, error) { return "", false, nil },
			OpenBrowser:    func(string) error { t.Error("o segundo setup abriu uma página própria"); return nil },
		}
		first.OpenBrowser = func(u string) error { reopened <- u; return nil }
		if res, err := second.Run(context.Background()); res != nil || !errors.Is(err, ErrAlreadyOpen) {
			t.Errorf("segundo setup: res=%+v err=%v", res, err)
		}
		select {
		case u := <-reopened:
			if u != page {
				t.Errorf("reabriu %q, queria %q", u, page)
			}
		default:
			t.Error("o primeiro setup não reabriu a página")
		}
		if ok, _ := askOpen(port, "windows"); ok {
			t.Error("respondeu a outra instalação")
		}
	})
}

// T165 (doc 06 §30.3): a conta do app é o nome da instalação, a mesma que a
// página mostra; Windows e WSL do mesmo computador têm contas diferentes; na
// instalação de teste, emissor e prefixo são "EnvGuard RC".
func TestT165AppAccountIsInstallationName(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	wsl := &Server{Now: func() time.Time { return now }, Account: "DEV-2024 · WSL (Ubuntu)", Hostname: "DEV-2024"}
	_, _ = run(t, wsl, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		page := h.get()
		if !strings.Contains(page, "No app, procure a conta <b>DEV-2024 · WSL (Ubuntu)</b>, do emissor EnvGuard.") {
			t.Errorf("página sem a conta: %s", page)
		}
		h.post("cancel", nil)
	})
	win := &Server{Account: "DEV-2024 · Windows"}
	a, b := wsl.enrollURI("JBSWY3DPEHPK3PXP"), win.enrollURI("JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(a, "otpauth://totp/EnvGuard:DEV-2024%20%C2%B7%20WSL%20%28Ubuntu%29?") || a == b {
		t.Fatalf("contas: %s / %s", a, b)
	}
	rc := &Server{Account: "DEV-2024 · Windows", AppIssuer: "EnvGuard RC"}
	if u := rc.enrollURI("JBSWY3DPEHPK3PXP"); !strings.HasPrefix(u, "otpauth://totp/EnvGuard%20RC:DEV-2024") || !strings.Contains(u, "issuer=EnvGuard+RC") {
		t.Fatalf("instalação de teste: %s", u)
	}
}

// T172 (doc 06 §30.10): voltar do passo 2 e escolher o app de novo vai direto
// ao passo 2, com "Código do app já verificado"; escolher o Google descarta a
// verificação, e o app volta a pedir o código.
func TestT172SetupRemembersVerifiedCode(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	srv := &Server{Now: func() time.Time { return now },
		TestVault:    func(string) error { return nil },
		PrepareVault: func(string) (int, error) { return 0, nil },
	}
	res, err := run(t, srv, func(h *harness) {
		enrollTOTP(t, h, now)
		h.post("back", nil)
		_, page := h.post("choose", url.Values{"method": {"totp"}})
		if !strings.Contains(page, "Código do app já verificado.") || strings.Contains(page, `<svg class="qr"`) || !strings.Contains(page, `name="cofre"`) {
			t.Fatalf("não foi direto ao passo 2: %s", page)
		}
		h.post("back", nil)
		h.post("choose", url.Values{"method": {"google"}}) // unavailable here, but discards
		_, page = h.post("choose", url.Values{"method": {"totp"}})
		if !strings.Contains(page, `<svg class="qr"`) || strings.Contains(page, "já verificado") {
			t.Fatalf("escolher o Google não descartou a verificação: %s", page)
		}
		enrollTOTP(t, h, now.Add(30*time.Second))
		h.post("vault", url.Values{"cofre": {"novo"}})
		h.post("recovery", url.Values{"action": {"finish"}})
	})
	if err != nil || res.Method != keystore.MethodTOTP {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// T171 (doc 06 §30.9): no passo 3, Abrir a pasta abre a pasta da chave criada;
// apagar só com a confirmação e só o arquivo que o setup criou, nunca um
// caminho do formulário.
func TestT171SetupRecoveryButtons(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	created := "/home/u/recuperacao-envguard.txt" // the harness's CreateRecovery
	var opened, deleted []string
	srv := &Server{Now: func() time.Time { return now },
		OpenFolder:     func(dir string) error { opened = append(opened, dir); return nil },
		DeleteRecovery: func(p string) error { deleted = append(deleted, p); return nil },
	}
	res, err := run(t, srv, func(h *harness) {
		page := enrollTOTP(t, h, now)
		if !strings.Contains(page, ">Abrir a pasta</button>") || !strings.Contains(page, "Já guardei: apagar daqui") || !strings.Contains(page, "Você copiou a chave para fora deste computador?") {
			t.Fatalf("passo 3 sem os botões: %s", page)
		}
		h.post("recovery", url.Values{"action": {"pasta"}, "caminho": {"/media/pendrive"}})
		if len(opened) != 1 || opened[0] != filepath.Dir(created) {
			t.Fatalf("pasta aberta: %v", opened)
		}
		h.post("recovery", url.Values{"action": {"apagar"}})
		if len(deleted) != 0 {
			t.Fatal("apagou sem confirmação")
		}
		_, page = h.post("recovery", url.Values{"action": {"apagar"}, "confirmo": {"1"}, "caminho": {"/media/pendrive/recuperacao-envguard.txt"}})
		if len(deleted) != 1 || deleted[0] != created {
			t.Fatalf("apagou: %v", deleted)
		}
		if !strings.Contains(page, "Chave apagada deste computador.") || strings.Contains(page, "Já guardei: apagar daqui") {
			t.Fatalf("depois de apagar: %s", page)
		}
		_, page = h.post("recovery", url.Values{"action": {"finish"}})
		if !strings.Contains(page, "criada e apagada deste computador") {
			t.Fatalf("página final: %s", page)
		}
	})
	if err != nil || !res.RecoveryDeleted || res.RecoveryPath != created {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// T166 (doc 06 §30.4): em "Primeiro computador", o repositório é opcional; um
// com cofre ou com qualquer outro conteúdo é recusado antes de concluir, sem
// salvar nada; um vazio vira o endereço do cofre sem aprovação, o cofre é
// criado novo (não trazido) e a chave de recuperação vem depois.
func TestT166NewVaultRepository(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var order []string
	answers := map[string]error{
		"git@github.com:voce/cofre-antigo.git":   ErrRepoHasVault,
		"git@github.com:voce/loja-api.git":       ErrRepoHasContent,
		"git@github.com:voce/envguard-cofre.git": nil,
	}
	srv := &Server{Now: func() time.Time { return now },
		TestVault:    func(string) error { t.Error("TestVault em Primeiro computador"); return nil },
		TestNewVault: func(u string) error { order = append(order, "testar "+u); return answers[u] },
		PrepareVault: func(remote string) (int, error) { order = append(order, "preparar "+remote); return 0, nil },
	}
	res, err := run(t, srv, func(h *harness) {
		page := enrollTOTP(t, h, now)
		if !strings.Contains(page, "Repositório privado para a cópia do cofre (pode ficar para depois)") || !strings.Contains(page, `name="novo_url"`) {
			t.Fatalf("campo opcional ausente: %s", page)
		}
		_, page = h.post("vault", url.Values{"cofre": {"novo"}, "novo_url": {"git@github.com:voce/cofre-antigo.git"}})
		if !strings.Contains(page, "Esse repositório já tem um cofre: escolha Já uso o EnvGuard em outro computador.") {
			t.Fatalf("com cofre: %s", page)
		}
		_, page = h.post("vault", url.Values{"cofre": {"novo"}, "novo_url": {"git@github.com:voce/loja-api.git"}})
		if !strings.Contains(page, "Esse repositório já tem conteúdo; use um repositório vazio só para o cofre.") {
			t.Fatalf("com conteúdo: %s", page)
		}
		if h.saved != nil {
			t.Fatal("salvou antes de um repositório vazio")
		}
		h.post("vault", url.Values{"cofre": {"novo"}, "novo_url": {"git@github.com:voce/envguard-cofre.git"}})
		_, page = h.post("recovery", url.Values{"action": {"finish"}})
		if !strings.Contains(page, "novo, com a cópia em git@github.com:voce/envguard-cofre.git") {
			t.Fatalf("página final: %s", page)
		}
		// No approval: the address is the device's first one, saved with it.
		if h.saved == nil || h.saved.VaultRemote != "git@github.com:voce/envguard-cofre.git" {
			t.Fatalf("endereço salvo: %+v", h.saved)
		}
	})
	if err != nil || res.ConnectTo != "git@github.com:voce/envguard-cofre.git" || res.VaultRemote != "" || res.RecoveryPath == "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	if res2 := order[len(order)-1]; res2 != "preparar " {
		t.Fatalf("o cofre não foi criado novo: %v", order)
	}
}

func readAll(r *http.Response) string {
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}
