package setup

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/totp"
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
			h.t.Fatal("csrf não encontrado")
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
	h := &harness{t: t, client: &http.Client{Timeout: 10 * time.Second}}
	srv.Save = func(cfg keystore.Config) (string, error) { c := cfg; h.saved = &c; return "age1pub", nil }
	srv.CreateRecovery = func() (string, error) { return "/home/u/recuperacao-envguard.txt", nil }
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
	res, err := run(t, &Server{Now: func() time.Time { return now }, Account: "pc"}, func(h *harness) {
		page := h.get()
		if !strings.Contains(page, `value="google"`) || !strings.Contains(page, "disabled") {
			t.Error("Google deveria aparecer desabilitado sem o cliente oficial")
		}
		if !strings.Contains(page, `name="reauth"`) || !strings.Contains(page, `<option value="0" selected>A cada solicitação (0)</option>`) || !strings.Contains(page, "Com 0, o login ou o código é pedido a cada solicitação") {
			t.Error("campo de reautenticação ausente ou sem o padrão 0")
		}
		if _, p := h.post("choose", url.Values{"method": {"totp"}, "reauth": {"7"}}); !strings.Contains(p, "Escolha um intervalo") {
			t.Error("intervalo fora da lista foi aceito")
		}
		h.post("choose", url.Values{"method": {"totp"}, "reauth": {"900"}})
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
		if _, p := h.post("totp", url.Values{"code": {code}}); !strings.Contains(p, "Chave de recuperação") {
			t.Error("não avançou para a recuperação")
		}
		if _, p := h.post("recovery", url.Values{"action": {"create"}}); !strings.Contains(p, "recuperacao-envguard.txt") {
			t.Error("caminho da recuperação ausente")
		}
		if _, p := h.post("recovery", url.Values{"action": {"finish"}}); !strings.Contains(p, "Este computador está configurado") || !strings.Contains(p, "15 minutos") {
			t.Error("página final ausente ou sem a janela escolhida")
		}
	})
	if err != nil || res.Method != keystore.MethodTOTP || res.RecoveryPath == "" || res.PublicKey != "age1pub" || res.ReauthWindowSec != 900 {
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
		h.post("recovery", url.Values{"action": {"skip"}})
	})
	if err != nil || res.RecoveryPath != "" || saved == nil || saved.TOTPSecret != shown || saved.Method != keystore.MethodTOTP {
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
		h.post("recovery", url.Values{"action": {"skip"}})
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
		page := h.get()
		if !strings.Contains(page, "Já tenho um cofre") || !strings.Contains(page, `value="novo" checked`) {
			t.Error("escolha do cofre ausente ou sem o padrão 'novo'")
		}
		if _, p := h.post("choose", url.Values{"method": {"totp"}, "cofre": {"existente"}}); !strings.Contains(p, "Informe o endereço") {
			t.Error("aceitou cofre existente sem endereço")
		}
		if _, p := h.post("choose", url.Values{"method": {"totp"}, "cofre": {"existente"}, "cofre_url": {"git@x:y/z.git"}}); !strings.Contains(p, "Não foi possível acessar o cofre") {
			t.Error("endereço inválido não avisou")
		}
		h.post("choose", url.Values{"method": {"totp"}, "cofre": {"existente"}, "cofre_url": {"git@github.com:voce/envguard-cofre.git"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		if m == nil {
			t.Fatal("chave manual ausente")
		}
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		h.post("totp", url.Values{"code": {code}})
		_, p := h.post("recovery", url.Values{"action": {"skip"}})
		if !strings.Contains(p, "clonado de git@github.com:voce/envguard-cofre.git (6 arquivos)") || !strings.Contains(p, "envguard recipients add age1pub --cofre") {
			t.Error("página final sem o cofre ou sem as instruções de acesso")
		}
	})
	if err != nil || res.VaultRemote != "git@github.com:voce/envguard-cofre.git" || res.VaultFiles != 6 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if len(prepared) != 1 || prepared[0] != res.VaultRemote {
		t.Fatalf("PrepareVault = %v", prepared)
	}
}
