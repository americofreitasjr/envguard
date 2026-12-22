package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

const pkSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

var pkNow = time.Unix(1_800_000_015, 0)

func passkeyApp(t *testing.T, cfg keystore.Config) *App {
	t.Helper()
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	dev, err := keystore.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := keystore.Save(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	app.Now = func() time.Time { return pkNow }
	return app
}

var (
	csrfRE   = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)
	regRE    = regexp.MustCompile(`data-action="([^"]*)" data-csrf="([^"]*)"`)
	optionRE = regexp.MustCompile(`data-passkey="([^"]*)"`)
)

func httpBody(resp *http.Response, err error) (string, *http.Response) {
	if err != nil {
		return "erro: " + err.Error(), &http.Response{Header: http.Header{}}
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return string(b), resp
}

func noFollow() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// registerByPage plays the person: the code on the approval page (code ""
// sends three wrong codes), then the passkey on the registration page.
func registerByPage(t *testing.T, a *passkeytest.Authenticator, code string) func(string) error {
	return func(u string) error {
		go func() {
			c := noFollow()
			page, _ := httpBody(c.Get(u))
			m := csrfRE.FindStringSubmatch(page)
			if m == nil {
				t.Errorf("página sem csrf: %s", page)
				return
			}
			if code == "" {
				for i := 0; i < release.MaxCodeAttempts; i++ {
					httpBody(c.PostForm(u+"/approve", url.Values{"csrf": {m[1]}, "code": {"000000"}}))
				}
				return
			}
			_, resp := httpBody(c.PostForm(u+"/approve", url.Values{"csrf": {m[1]}, "code": {code}}))
			pu, _ := url.Parse(u)
			origin := "http://" + pu.Host
			reg, _ := httpBody(c.Get(origin + resp.Header.Get("Location")))
			r, o := regRE.FindStringSubmatch(reg), optionRE.FindStringSubmatch(reg)
			if r == nil || o == nil {
				t.Errorf("página de cadastro: %s", reg)
				return
			}
			body, _ := httpBody(c.PostForm(origin+r[1], url.Values{"csrf": {r[2]}, "passkey": {string(a.Create(html.UnescapeString(o[1]), origin))}}))
			if !strings.Contains(body, "Passkey cadastrada") {
				t.Errorf("cadastro: %s", body)
			}
		}()
		return nil
	}
}

// T91: registering asks for the code first; without it, nothing is kept.
func TestPasskeyAddNeedsCode(t *testing.T) {
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, TimeoutSec: 5})
	a := passkeytest.New()

	app.OpenBrowser = registerByPage(t, a, "")
	if err := app.addPasskey(keystore.PasskeyComputer, "Notebook"); err == nil {
		t.Fatal("cadastrou sem o código")
	}
	if d, _ := keystore.Load(app.devicePath()); len(d.Config.Passkeys) != 0 {
		t.Fatal("passkey guardada sem o código")
	}

	code, _ := totp.Code(pkSecret, pkNow)
	app.OpenBrowser = registerByPage(t, a, code)
	if err := app.addPasskey(keystore.PasskeyComputer, "  Notebook \n do trabalho "); err != nil {
		t.Fatal(err)
	}
	d, _ := keystore.Load(app.devicePath())
	if len(d.Config.Passkeys) != 1 || d.Config.Passkeys[0].Name != "Notebook do trabalho" || !bytes.Equal(d.Config.Passkeys[0].ID, a.ID) ||
		len(d.Config.PasskeyUser) == 0 || !bytes.Equal(d.Config.PreferredPasskey, a.ID) {
		t.Fatalf("configuração: %+v", d.Config)
	}
	if _, ok := app.defaultReleaser(d.Config, nil).(*release.Passkey); !ok {
		t.Fatal("com passkey, a aprovação deveria ser pela passkey")
	}
	events, _ := audit.ReadAll(app.auditPath())
	var added, approvedTOTP bool
	for _, ev := range events {
		added = added || (ev.Type == "config" && ev.Fields["passkey_added"] == "computador" && ev.Fields["passkey_name"] == "Notebook do trabalho")
		approvedTOTP = approvedTOTP || (ev.Type == "approved" && ev.Fields["method"] == keystore.MethodTOTP)
	}
	if !added || !approvedTOTP {
		t.Fatalf("auditoria do cadastro: %+v", events)
	}
	if got := shortField(events[len(events)-1]); !strings.Contains(got, "passkey cadastrada: Notebook do trabalho") {
		t.Errorf("resumo: %q", got)
	}
}

// Registering and removing never accept a passkey: they use the method
// configured, even with passkeys.
func TestPasskeyManagementUsesMethod(t *testing.T) {
	a := passkeytest.New()
	reg, _ := passkey.NewRegistration("http://localhost:1", []byte("u"), nil, keystore.PasskeyKey, "Chave")
	p, err := reg.Finish(a.Create(reg.Options(), "http://localhost:1"), pkNow)
	if err != nil {
		t.Fatal(err)
	}
	cfg := keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, Passkeys: []keystore.Passkey{p}, PasskeyUser: []byte("u")}
	app := passkeyApp(t, cfg)
	if _, ok := app.baseReleaser(cfg, nil, true).(*release.TOTP); !ok {
		t.Fatal("cadastro deveria pedir o código")
	}
	cfg.Method = keystore.MethodOIDC
	if r, ok := app.baseReleaser(cfg, nil, true).(*release.OIDC); !ok || !r.ContinueOnLocalhost {
		t.Fatal("cadastro com o Google deveria voltar para localhost")
	}
	if r, ok := app.defaultReleaser(cfg, nil).(*release.Passkey); !ok || r.Login == nil {
		t.Fatal("com o Google, a página da passkey oferece o login")
	}
}

// T94: with the window on, an approval with passkey spares the next one
// (only the click); with 0, it always asks.
func TestPasskeyWindow(t *testing.T) {
	cfg := keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, Passkeys: []keystore.Passkey{{ID: []byte{1}, Kind: keystore.PasskeyComputer}}, PasskeyUser: []byte("u"), ReauthWindowSec: 15 * 60}
	app := windowApp(t)
	appendApproved(t, app, keystore.MethodPasskey)
	app.Now = func() time.Time { return time.Now().Add(5 * time.Minute) }
	if r := app.runReleaser(cfg); !isConfirm(r) {
		t.Fatalf("dentro da janela, só o clique; veio %T", r)
	}
	cfg.ReauthWindowSec = 0
	if _, ok := app.runReleaser(cfg).(*release.Passkey); !ok {
		t.Fatal("com 0, pede a passkey sempre")
	}
}

// T95: removing the last passkey goes back to the method configured; the
// file of this computer and the audit log have no signature nor session.
func TestPasskeyRemoveLast(t *testing.T) {
	a := passkeytest.New()
	reg, _ := passkey.NewRegistration("http://localhost:1", []byte("u"), nil, keystore.PasskeyComputer, "Notebook")
	p, err := reg.Finish(a.Create(reg.Options(), "http://localhost:1"), pkNow)
	if err != nil {
		t.Fatal(err)
	}
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, Passkeys: []keystore.Passkey{p}, PasskeyUser: []byte("u"), PreferredPasskey: p.ID})
	var asked []string
	app.BaseReleaser = func(cfg keystore.Config, cont release.Continuation) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, req *request.Request) (*release.Grant, error) {
			asked = append(asked, req.Op)
			return &release.Grant{Method: keystore.MethodTOTP, TOTPStep: 1}, nil
		}}
	}
	// An approval with the passkey, as the audit log keeps it.
	g := &release.Grant{Method: keystore.MethodPasskey, PasskeyKind: p.Kind, PasskeyName: p.Name, AuthTime: pkNow, Nonce: "00"}
	if err := audit.Open(app.auditPath()).Append("approved", "r0", g.AuditFields()); err != nil {
		t.Fatal(err)
	}
	if _, err := app.setPreferredPasskey(passkeyID(p.ID)); err != nil {
		t.Fatal(err)
	}
	if err := app.removePasskey(passkeyID(p.ID)); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "passkey-remove" {
		t.Fatalf("pedidos: %v", asked)
	}
	d, _ := keystore.Load(app.devicePath())
	if len(d.Config.Passkeys) != 0 || len(d.Config.PreferredPasskey) != 0 {
		t.Fatalf("passkey ficou: %+v", d.Config)
	}
	app.BaseReleaser = nil
	if _, ok := app.defaultReleaser(d.Config, nil).(*release.TOTP); !ok {
		t.Fatal("sem passkey, a aprovação volta ao app autenticador")
	}
	for _, f := range []string{app.devicePath(), app.auditPath()} {
		data, _ := os.ReadFile(f)
		low := strings.ToLower(string(data))
		for _, bad := range []string{"signature", "assinatura", "session", "token", "clientdata"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s contém %q", filepath.Base(f), bad)
			}
		}
	}
	audits, _ := os.ReadFile(app.auditPath())
	for _, id := range []string{base64.RawURLEncoding.EncodeToString(p.ID), base64.StdEncoding.EncodeToString(p.ID)} {
		if strings.Contains(string(audits), id) {
			t.Error("a auditoria tem o ID da passkey")
		}
	}
	events, _ := audit.ReadAll(app.auditPath())
	if last := events[len(events)-1]; last.Type != "config" || last.Fields["passkey_removed"] != "computador" {
		t.Fatalf("auditoria da remoção: %+v", last)
	}
}

func TestPasskeyHint(t *testing.T) {
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret})
	if st := app.homeStatus(); !st.PasskeyHint || st.PasskeyComputer == "" {
		t.Fatalf("sugestão: %+v", st)
	}
	if err := app.hidePasskeyHint(); err != nil {
		t.Fatal(err)
	}
	if st := app.homeStatus(); st.PasskeyHint {
		t.Fatal("Agora não deveria esconder a sugestão")
	}
	if got := passkeyName(keystore.PasskeyKey, strings.Repeat("é", 50)); len([]rune(got)) != 40 {
		t.Errorf("nome longo: %q", got)
	}
	if passkeyName(keystore.PasskeyPhone, "  ") != "Celular" {
		t.Error("nome vazio")
	}
}

// T231 (doc 06 §39.4): Configuração → Como aprovar makes the code (or the
// login) the default of the approval page; choosing a passkey again puts
// it back. A method not configured here is refused.
func TestSetDefaultMethod(t *testing.T) {
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret})
	if _, err := app.setDefaultMethod(keystore.DefaultLogin); err == nil {
		t.Fatal("login aceito como padrão num computador com o app autenticador")
	}
	msg, err := app.setDefaultMethod(keystore.DefaultCode)
	if err != nil || !strings.Contains(msg, "código do app autenticador") {
		t.Fatalf("%q %v", msg, err)
	}
	d, _ := keystore.Load(app.devicePath())
	if d.Config.DefaultMethod != keystore.DefaultCode {
		t.Fatalf("padrão não gravado: %+v", d.Config)
	}
	p := keystore.Passkey{ID: []byte{1}, Kind: keystore.PasskeyComputer, Name: "Notebook"}
	d.Config.Passkeys = []keystore.Passkey{p}
	if err := keystore.Update(app.devicePath(), d); err != nil {
		t.Fatal(err)
	}
	if views := passkeyViews(d.Config); views[0].Preferred {
		t.Fatal("passkey marcada como padrão com o código escolhido")
	}
	if _, err := app.setPreferredPasskey(passkeyID(p.ID)); err != nil {
		t.Fatal(err)
	}
	d, _ = keystore.Load(app.devicePath())
	if d.Config.DefaultMethod != "" || !passkeyViews(d.Config)[0].Preferred {
		t.Fatalf("passkey não voltou a ser o padrão: %+v", d.Config)
	}
}
