package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

func windowApp(t *testing.T) *App {
	t.Helper()
	app, _, _ := newTestApp(t, t.TempDir())
	return app
}

func appendApproved(t *testing.T, app *App, method string) {
	t.Helper()
	if err := audit.Open(app.auditPath()).Append("approved", "r1", map[string]any{"method": method}); err != nil {
		t.Fatal(err)
	}
}

func isConfirm(r release.Releaser) bool {
	_, ok := r.(*release.Confirm)
	return ok
}

// T39: with window 0 (default) every request authenticates.
func TestWindowZeroAlwaysAuthenticates(t *testing.T) {
	app := windowApp(t)
	appendApproved(t, app, keystore.MethodTOTP)
	if r := app.confirmReleaser(keystore.Config{Method: keystore.MethodTOTP}, nil); r != nil {
		t.Fatal("janela 0 não deve dispensar a autenticação")
	}
}

// T40: inside the window after a full authentication, only the click.
func TestWindowInsideUsesConfirm(t *testing.T) {
	app := windowApp(t)
	appendApproved(t, app, keystore.MethodOIDC)
	app.Now = func() time.Time { return time.Now().Add(10 * time.Minute) }
	cfg := keystore.Config{Method: keystore.MethodOIDC, ReauthWindowSec: 15 * 60}
	if r := app.confirmReleaser(cfg, nil); !isConfirm(r) {
		t.Fatalf("esperava confirmação só com clique, veio %T", r)
	}
	app.Now = func() time.Time { return time.Now().Add(16 * time.Minute) }
	if r := app.confirmReleaser(cfg, nil); r != nil {
		t.Fatal("fora da janela deve autenticar")
	}
}

// T41: a click-only approval does not extend the window; nor does a future event.
func TestWindowCountsOnlyFullAuth(t *testing.T) {
	app := windowApp(t)
	cfg := keystore.Config{Method: keystore.MethodTOTP, ReauthWindowSec: 15 * 60}
	appendApproved(t, app, release.MethodConfirm)
	if r := app.confirmReleaser(cfg, nil); r != nil {
		t.Fatal("aprovação por clique não abre janela")
	}
	appendApproved(t, app, keystore.MethodTOTP)
	app.Now = func() time.Time { return time.Now().Add(-time.Hour) } // evento "no futuro"
	if r := app.confirmReleaser(cfg, nil); r != nil {
		t.Fatal("evento com data futura não abre janela")
	}
}

// T42: a broken audit chain closes the window.
func TestWindowBrokenAuditAuthenticates(t *testing.T) {
	app := windowApp(t)
	allowBrokenAudit(t) // o teste adultera a auditoria de propósito
	appendApproved(t, app, keystore.MethodTOTP)
	data, err := os.ReadFile(app.auditPath())
	if err != nil {
		t.Fatal(err)
	}
	forged := strings.Replace(string(data), `"r1"`, `"r2"`, 1)
	if err := os.WriteFile(app.auditPath(), []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := keystore.Config{Method: keystore.MethodTOTP, ReauthWindowSec: 15 * 60}
	if r := app.confirmReleaser(cfg, nil); r != nil {
		t.Fatal("auditoria adulterada não pode abrir janela")
	}
}

func TestWindowCapped(t *testing.T) {
	if got := reauthWindow(keystore.Config{ReauthWindowSec: 48 * 3600}); got != 12*time.Hour {
		t.Fatalf("janela sem limite: %v", got)
	}
}

func TestParseWindow(t *testing.T) {
	ok := map[string]int{"0": 0, "15": 900, "30m": 1800, "1h": 3600, "12h": 43200}
	for in, want := range ok {
		if got, err := parseWindow(in); err != nil || got != want {
			t.Errorf("parseWindow(%q) = %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"-5m", "13h", "abc", ""} {
		if _, err := parseWindow(in); err == nil {
			t.Errorf("parseWindow(%q) deveria falhar", in)
		}
	}
	if formatWindow(0) != "a cada pedido" || formatWindow(900) != "15 minutos" || formatWindow(3600) != "1 hora" {
		t.Error("formatWindow inesperado")
	}
}

// T43: changing the window needs a full authentication and is recorded.
func TestConfigReauthNeedsAuthentication(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	dev, err := keystore.New(keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: "JBSWY3DPEHPK3PXP"})
	if err != nil {
		t.Fatal(err)
	}
	if err := keystore.Save(filepath.Join(tmp, "device"), dev); err != nil {
		t.Fatal(err)
	}
	// Denied: nothing changes.
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{err: &release.DenyError{Reason: "negado pelo usuário"}}
	}
	mustRun(t, app, 3, "config", "reauth", "15m")
	if d, _ := keystore.Load(app.devicePath()); d.Config.ReauthWindowSec != 0 {
		t.Fatal("negado, mas a janela mudou")
	}
	// Even inside an open window, config asks for the full method, never the click.
	var sawOp string
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, req *request.Request) (*release.Grant, error) {
			sawOp = req.Op
			return &release.Grant{Method: keystore.MethodTOTP, TOTPStep: 1}, nil
		}}
	}
	mustRun(t, app, 0, "config", "reauth", "15m")
	if sawOp != "config" {
		t.Fatalf("pedido com op %q", sawOp)
	}
	d, _ := keystore.Load(app.devicePath())
	if d.Config.ReauthWindowSec != 900 {
		t.Fatalf("janela gravada: %d", d.Config.ReauthWindowSec)
	}
	events, _ := audit.ReadAll(app.auditPath())
	if last := events[len(events)-1]; last.Type != "config" || last.Fields["reauth_window_sec"] != float64(900) {
		t.Fatalf("evento de configuração ausente: %+v", last)
	}
	out.Reset()
	mustRun(t, app, 0, "config")
	if !strings.Contains(out.String(), "Reautenticar depois:  15 minutos") {
		t.Fatalf("config não mostra a janela:\n%s", out.String())
	}
	mustRun(t, app, 2, "config", "reauth", "24h")
}

// T214: the click-only page names this computer as the other approval pages
// do (the name given in the setup), never the installation's.
func TestWindowConfirmNamesThisComputer(t *testing.T) {
	app := windowApp(t)
	appendApproved(t, app, keystore.MethodTOTP)
	release.SetMachine("outro nome")
	t.Cleanup(func() { release.SetMachine("") })
	cfg := keystore.Config{Method: keystore.MethodTOTP, ReauthWindowSec: 15 * 60}
	if r := app.confirmReleaser(cfg, nil); !isConfirm(r) {
		t.Fatalf("esperava confirmação só com clique, veio %T", r)
	}
	if got, want := release.Machine(), app.machineName(); got != want {
		t.Fatalf("a página diz %q; o computador se chama %q", got, want)
	}
}
