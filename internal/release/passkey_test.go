package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

var pkUser = []byte("usuario-de-teste")

// registerTest registers a test authenticator outside any page (the port
// does not matter for the registration: the passkey belongs to localhost).
func registerTest(t *testing.T, a *passkeytest.Authenticator, kind, name string) keystore.Passkey {
	t.Helper()
	reg, err := passkey.NewRegistration("http://localhost:1", pkUser, nil, kind, name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Finish(a.Create(reg.Options(), "http://localhost:1"), time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type pkButton struct {
	options, kind, label string
	main                 bool
}

var pkButtonRE = regexp.MustCompile(`<button class="(btn primary main|method)" type="button" data-passkey="([^"]*)" data-tipo="([^"]*)">(?:<b>)?([^<]*)`)

func pageButtons(page string) []pkButton {
	var out []pkButton
	for _, m := range pkButtonRE.FindAllStringSubmatch(page, -1) {
		out = append(out, pkButton{main: m[1] == "btn primary main", options: html.UnescapeString(m[2]), kind: m[3], label: html.UnescapeString(m[4])})
	}
	return out
}

func origin(t *testing.T, pageURL string) string {
	t.Helper()
	u, err := url.Parse(pageURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Scheme + "://" + u.Host
}

func releasePasskey(t *testing.T, cfg keystore.Config, login Releaser, action func(t *testing.T, pageURL string)) (*Grant, error, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	var wg sync.WaitGroup
	cfg.TimeoutSec = 5
	o := &Passkey{
		Config: cfg,
		UserID: pkUser,
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() { defer wg.Done(); action(t, u) }()
			return nil
		},
		Out:      out,
		Now:      func() time.Time { return totpNow },
		LastStep: func() int64 { return 0 },
		Login:    login,
	}
	req := &request.Request{ID: "pk", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"npm", "run", "dev"}}
	g, err := o.Release(context.Background(), req)
	wg.Wait()
	return g, err, out
}

func postPasskey(t *testing.T, c *http.Client, pageURL, csrf string, answer []byte) string {
	t.Helper()
	return bodyString(t, mustPostForm(t, c, pageURL+"/approve", url.Values{"csrf": {csrf}, "passkey": {string(answer)}}, http.StatusOK))
}

func TestPasskeyApprove(t *testing.T) {
	a := passkeytest.New()
	p := registerTest(t, a, keystore.PasskeyComputer, "Notebook")
	g, err, out := releasePasskey(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, Passkeys: []keystore.Passkey{p}}, nil, func(t *testing.T, u string) {
		if !strings.HasPrefix(u, "http://localhost:") {
			t.Errorf("a página da passkey deveria abrir em localhost: %s", u)
		}
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		bs := pageButtons(page)
		if len(bs) != 1 || !bs[0].main || !strings.HasPrefix(bs[0].label, "Aprovar com ") {
			t.Fatalf("botões: %+v", bs)
		}
		if !strings.Contains(page, "Usar outro método") || strings.Contains(page, "Código do app autenticador") {
			t.Error("a tela principal deveria ter só o método padrão e Usar outro método")
		}
		list := bodyString(t, mustGet(t, c, u+"?metodo=lista", http.StatusOK))
		if !strings.Contains(list, "Código do app autenticador") || strings.Contains(list, "Login com o Google") {
			t.Error("alternativa errada na lista")
		}
		body := postPasskey(t, c, u, extractCSRF(t, page), a.Get(bs[0].options, origin(t, u)))
		if !strings.Contains(body, "Autorizado") {
			t.Errorf("passkey válida não autorizou: %s", body)
		}
	})
	if err != nil || g == nil || g.Method != keystore.MethodPasskey || g.PasskeyKind != keystore.PasskeyComputer || g.PasskeyName != "Notebook" || g.Nonce == "" {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
	f := g.AuditFields()
	if f["method"] != "passkey" || f["passkey_kind"] != "computador" || f["passkey_name"] != "Notebook" {
		t.Fatalf("auditoria: %v", f)
	}
	b, _ := json.Marshal(f)
	if strings.Contains(string(b), "signature") || bytes.Contains(b, []byte(base64.RawURLEncoding.EncodeToString(p.ID))) || bytes.Contains(b, []byte(base64.StdEncoding.EncodeToString(p.ID))) {
		t.Fatalf("auditoria com assinatura ou ID: %s", b)
	}
	if strings.Contains(out.String(), "signature") {
		t.Fatal("assinatura no terminal")
	}
}

// T92: a signature of another request, from another origin (port), without
// user verification or from a passkey not registered is refused; three
// refusals deny the request.
func TestPasskeyRejectedAnswers(t *testing.T) {
	a := passkeytest.New()
	p := registerTest(t, a, keystore.PasskeyComputer, "Notebook")
	other := passkeytest.New()
	_, err, _ := releasePasskey(t, keystore.Config{Method: keystore.MethodOIDC, Passkeys: []keystore.Passkey{p}}, nil, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		csrf := extractCSRF(t, page)
		opts := pageButtons(page)[0].options
		oldReq := sha256.Sum256([]byte("outro pedido"))
		port := strings.TrimPrefix(origin(t, u), "http://localhost:")
		answers := map[string][]byte{
			"outro pedido": a.Sign(oldReq[:], passkey.RPID, origin(t, u)),
			"outra porta":  a.Get(opts, "http://localhost:1"+port),
		}
		for name, ans := range answers {
			if body := postPasskey(t, c, u, csrf, ans); !strings.Contains(body, "não foi aceita") {
				t.Errorf("%s: %s", name, body)
			}
		}
		noUV := *a
		noUV.NoUV = true
		if body := postPasskey(t, c, u, csrf, noUV.Get(opts, origin(t, u))); !strings.Contains(body, "Pedido negado") {
			t.Errorf("a terceira recusa deveria negar: %s", body)
		}
	})
	assertDenied(t, err)

	// Credencial não cadastrada; depois, o pedido ainda aprova com a certa.
	g, err, _ := releasePasskey(t, keystore.Config{Method: keystore.MethodOIDC, Passkeys: []keystore.Passkey{p}}, nil, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		csrf := extractCSRF(t, page)
		opts := pageButtons(page)[0].options
		other.UserHandle = a.UserHandle
		if body := postPasskey(t, c, u, csrf, other.Get(opts, origin(t, u))); !strings.Contains(body, "não foi aceita") {
			t.Errorf("passkey não cadastrada: %s", body)
		}
		if body := postPasskey(t, c, u, csrf, a.Get(opts, origin(t, u))); !strings.Contains(body, "Autorizado") {
			t.Errorf("passkey certa: %s", body)
		}
	})
	if err != nil || g.Method != keystore.MethodPasskey {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
}

// T93: each button asks only for its kind; the preferred is the main button;
// "Usar o código do app" still approves.
func TestPasskeyButtonsAndCode(t *testing.T) {
	pc, phone, key := passkeytest.New(), passkeytest.New(), passkeytest.New()
	p1 := registerTest(t, pc, keystore.PasskeyComputer, "Notebook")
	p2 := registerTest(t, phone, keystore.PasskeyPhone, "iPhone")
	p3 := registerTest(t, key, keystore.PasskeyKey, "YubiKey")
	cfg := keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, Passkeys: []keystore.Passkey{p1, p2, p3}, PreferredPasskey: p2.ID}
	code, _ := totp.Code(testTOTPSecret, totpNow)
	g, err, _ := releasePasskey(t, cfg, nil, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if bs := pageButtons(page); len(bs) != 1 || bs[0].kind != keystore.PasskeyPhone || !bs[0].main || bs[0].label != "Aprovar com o celular" {
			t.Fatalf("tela principal: %+v", bs)
		}
		bs := pageButtons(bodyString(t, mustGet(t, c, u+"?metodo=lista", http.StatusOK)))
		if len(bs) != 3 || bs[0].kind != keystore.PasskeyPhone || bs[0].main || bs[1].main || bs[2].label != "Chave física" {
			t.Fatalf("lista: %+v", bs)
		}
		auth := map[string]*passkeytest.Authenticator{keystore.PasskeyComputer: pc, keystore.PasskeyPhone: phone, keystore.PasskeyKey: key}
		for _, b := range bs {
			for k, a := range auth {
				if a.Allowed(b.options) != (k == b.kind) {
					t.Errorf("botão %s pede a passkey %s: %v", b.kind, k, a.Allowed(b.options))
				}
			}
		}
		if body := postCode(t, c, u, extractCSRF(t, page), code); !strings.Contains(body, "Autorizado") {
			t.Errorf("o código do app não autorizou: %s", body)
		}
	})
	if err != nil || g.Method != keystore.MethodTOTP {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
}

type stubLogin struct{ called bool }

func (s *stubLogin) Release(context.Context, *request.Request) (*Grant, error) {
	s.called = true
	return &Grant{Method: keystore.MethodOIDC, Email: "dev@example.com"}, nil
}

// With the Google login configured, "Entrar com o Google" hands the request
// to the login, in its own page.
func TestPasskeyLoginAlternative(t *testing.T) {
	a := passkeytest.New()
	p := registerTest(t, a, keystore.PasskeyKey, "YubiKey")
	login := &stubLogin{}
	g, err, _ := releasePasskey(t, keystore.Config{Method: keystore.MethodOIDC, Passkeys: []keystore.Passkey{p}}, login, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		list := bodyString(t, mustGet(t, c, u+"?metodo=lista", http.StatusOK))
		if !strings.Contains(list, "Login com o Google") || strings.Contains(list, "Código do app autenticador") {
			t.Error("alternativa errada na lista")
		}
		// Sem o app autenticador, um código não aprova.
		if body := postCode(t, c, u, extractCSRF(t, page), "123456"); strings.Contains(body, "Autorizado") {
			t.Error("código aceito sem app autenticador")
		}
		drain(mustPostForm(t, c, u+"/login", url.Values{"csrf": {extractCSRF(t, page)}}, http.StatusOK))
	})
	if err != nil || !login.called || g.Method != keystore.MethodOIDC {
		t.Fatalf("grant=%+v err=%v login=%v", g, err, login.called)
	}
}

// T91: the registration page exists only after the method already configured
// approved; a passkey sent to the approval page is not registered.
func TestRegisterPasskeyAfterCode(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	a := passkeytest.New()
	var saved []keystore.Passkey
	run := func(action func(t *testing.T, u string)) (*Grant, error) {
		var wg sync.WaitGroup
		o := &TOTP{
			Config:    keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 5},
			Localhost: true,
			Out:       &bytes.Buffer{},
			Now:       func() time.Time { return totpNow },
			OpenBrowser: func(u string) error {
				wg.Add(1)
				go func() { defer wg.Done(); action(t, u) }()
				return nil
			},
			Continue: RegisterPasskey(PasskeyRegistration{
				UserID: pkUser, Kind: keystore.PasskeyComputer, Name: "Notebook",
				Save:    func(p keystore.Passkey) error { saved = append(saved, p); return nil },
				Timeout: 5 * time.Second,
			}),
		}
		req := &request.Request{ID: "reg", Op: "passkey-add", Argv: []string{"passkey", "cadastrar"}}
		g, err := o.Release(context.Background(), req)
		wg.Wait()
		return g, err
	}

	// Sem o código: o agente chama a WebAuthn na página de aprovação e manda
	// uma passkey nova; não há onde cadastrar, e o pedido é negado.
	_, err := run(func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if strings.Contains(page, `data-passkey="`) {
			t.Error("a página de aprovação não deveria ter opções de passkey")
		}
		reg, _ := passkey.NewRegistration(origin(t, u), pkUser, nil, keystore.PasskeyComputer, "Agente")
		evil := passkeytest.New()
		csrf := extractCSRF(t, page)
		drain(mustGet(t, c, strings.Replace(u, "/a/", "/e/", 1)+"/", http.StatusNotFound))
		for i := 0; i < MaxCodeAttempts; i++ {
			drain(mustPostForm(t, c, u+"/approve", url.Values{"csrf": {csrf}, "passkey": {string(evil.Create(reg.Options(), origin(t, u)))}}, http.StatusOK))
		}
	})
	assertDenied(t, err)
	if len(saved) != 0 {
		t.Fatal("cadastrou sem o código")
	}

	// Com o código: a continuação mostra a página de cadastro em localhost.
	g, err := run(func(t *testing.T, u string) {
		if !strings.HasPrefix(u, "http://localhost:") {
			t.Errorf("o cadastro precisa de localhost: %s", u)
		}
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		resp := mustPostForm(t, c, u+"/approve", url.Values{"csrf": {extractCSRF(t, page)}, "code": {code}}, http.StatusSeeOther)
		loc := resp.Header.Get("Location")
		drain(resp)
		reg := bodyString(t, mustGet(t, c, origin(t, u)+loc, http.StatusOK))
		if !strings.Contains(reg, "Só com PIN, a proteção é menor") {
			t.Error("cadastro do computador sem o aviso do PIN")
		}
		m := regexp.MustCompile(`data-action="([^"]*)" data-csrf="([^"]*)"`).FindStringSubmatch(reg)
		o := regexp.MustCompile(`data-passkey="([^"]*)"`).FindStringSubmatch(reg)
		if m == nil || o == nil {
			t.Fatalf("página de cadastro: %s", reg)
		}
		opts := html.UnescapeString(o[1])
		if !strings.Contains(opts, `"authenticatorAttachment":"platform"`) || !strings.Contains(opts, `"userVerification":"required"`) {
			t.Errorf("opções do cadastro: %s", opts)
		}
		// De outra origem, não cadastra.
		body := bodyString(t, mustPostForm(t, c, origin(t, u)+m[1], url.Values{"csrf": {m[2]}, "passkey": {string(a.Create(opts, "http://localhost:1"))}}, http.StatusOK))
		if strings.Contains(body, "Passkey cadastrada") {
			t.Error("cadastrou de outra origem")
		}
		body = bodyString(t, mustPostForm(t, c, origin(t, u)+m[1], url.Values{"csrf": {m[2]}, "passkey": {string(a.Create(opts, origin(t, u)))}}, http.StatusOK))
		if !strings.Contains(body, "Passkey cadastrada") {
			t.Errorf("cadastro: %s", body)
		}
	})
	if err != nil || g == nil {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
	if len(saved) != 1 || !bytes.Equal(saved[0].ID, a.ID) || saved[0].Kind != keystore.PasskeyComputer || saved[0].Name != "Notebook" {
		t.Fatalf("guardado: %+v", saved)
	}
}

func TestRegisterPasskeyCancel(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	var wg sync.WaitGroup
	o := &TOTP{
		Config: keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 5}, Localhost: true,
		Out: &bytes.Buffer{}, Now: func() time.Time { return totpNow },
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := noRedirectClient()
				page := bodyString(t, mustGet(t, c, u, http.StatusOK))
				resp := mustPostForm(t, c, u+"/approve", url.Values{"csrf": {extractCSRF(t, page)}, "code": {code}}, http.StatusSeeOther)
				loc := resp.Header.Get("Location")
				drain(resp)
				reg := bodyString(t, mustGet(t, c, origin(t, u)+loc, http.StatusOK))
				m := regexp.MustCompile(`action="([^"]*/cancelar)"`).FindStringSubmatch(reg)
				drain(mustPostForm(t, c, origin(t, u)+m[1], url.Values{"csrf": {extractCSRF(t, reg)}}, http.StatusOK))
			}()
			return nil
		},
		Continue: RegisterPasskey(PasskeyRegistration{UserID: pkUser, Kind: keystore.PasskeyKey, Name: "Chave",
			Save: func(keystore.Passkey) error { t.Error("não deveria guardar"); return nil }}),
	}
	_, err := o.Release(context.Background(), &request.Request{ID: "c", Op: "passkey-add"})
	wg.Wait()
	if !errors.Is(err, ErrPasskeyCanceled) {
		t.Fatalf("err = %v", err)
	}
}

// T160: the code as the alternative to the passkey follows the same control
// of use: the used one spends no attempt, the next one approves.
func TestPasskeyCodeAlreadyUsed(t *testing.T) {
	a := passkeytest.New()
	p := registerTest(t, a, keystore.PasskeyComputer, "Notebook")
	step := totp.Step(totpNow)
	code, _ := totp.Code(testTOTPSecret, totpNow)
	next, _ := totp.Code(testTOTPSecret, totpNow.Add(totp.Period*time.Second))
	var wg sync.WaitGroup
	o := &Passkey{
		Config: keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, Passkeys: []keystore.Passkey{p}, TimeoutSec: 5},
		UserID: pkUser,
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := noRedirectClient()
				csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
				for i := 0; i < MaxCodeAttempts+1; i++ {
					if b := postCode(t, c, u, csrf, code); !strings.Contains(b, "Este código já foi usado") {
						t.Errorf("código já usado com a passkey: %s", b)
					}
				}
				if b := postCode(t, c, u, csrf, next); !strings.Contains(b, "Autorizado") {
					t.Errorf("o código seguinte não aprovou: %s", b)
				}
			}()
			return nil
		},
		Out:      &bytes.Buffer{},
		Now:      func() time.Time { return totpNow },
		LastStep: func() int64 { return step },
	}
	g, err := o.Release(context.Background(), &request.Request{ID: "pk", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"npm"}})
	wg.Wait()
	if err != nil || g == nil || g.TOTPStep != step+1 {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
}

// T156 (doc 06 §29.2): in the home's window, the registration page goes back
// to the home given by the process (data-volta and the answer's volta); a
// "volta" sent in the form is ignored, and an address that is not a local
// page is never used.
func TestRegisterPasskeyGoesBackToHome(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	for _, c := range []struct{ back, want string }{
		{testHome, testHome},
		{"https://evil.example/", ""},
	} {
		a := passkeytest.New()
		var wg sync.WaitGroup
		o := &TOTP{
			Config:    keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 5},
			Localhost: true,
			Out:       &bytes.Buffer{},
			Now:       func() time.Time { return totpNow },
			OpenBrowser: func(u string) error {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cl := noRedirectClient()
					page := bodyString(t, mustGet(t, cl, u, http.StatusOK))
					resp := mustPostForm(t, cl, u+"/approve", url.Values{"csrf": {extractCSRF(t, page)}, "code": {code}}, http.StatusSeeOther)
					loc := resp.Header.Get("Location")
					drain(resp)
					reg := bodyString(t, mustGet(t, cl, origin(t, u)+loc, http.StatusOK))
					if got := strings.Contains(reg, `data-volta="`+c.want+`"`); got != (c.want != "") || (c.want == "" && strings.Contains(reg, `data-volta="`)) {
						t.Errorf("back %q: página de cadastro com volta errada", c.back)
					}
					m := regexp.MustCompile(`data-action="([^"]*)" data-csrf="([^"]*)"`).FindStringSubmatch(reg)
					opts := html.UnescapeString(regexp.MustCompile(`data-passkey="([^"]*)"`).FindStringSubmatch(reg)[1])
					d := postFetch(t, cl, origin(t, u)+m[1], url.Values{"csrf": {m[2]}, "volta": {"http://127.0.0.1:1/forjado"}, "passkey": {string(a.Create(opts, origin(t, u)))}})
					if d.Result != "autorizado" || d.Back != c.want {
						t.Errorf("back %q: resposta %+v", c.back, d)
					}
				}()
				return nil
			},
			Continue: RegisterPasskey(PasskeyRegistration{
				UserID: pkUser, Kind: keystore.PasskeyKey, Name: "Chave",
				Save:    func(keystore.Passkey) error { return nil },
				Timeout: 5 * time.Second,
				Back:    func() string { return c.back },
			}),
		}
		_, err := o.Release(context.Background(), &request.Request{ID: "reg", Op: "passkey-add", Argv: []string{"passkey", "cadastrar"}})
		wg.Wait()
		if err != nil {
			t.Fatal(err)
		}
	}
}
