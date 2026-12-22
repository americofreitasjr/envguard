package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/runner"
)

type fakeReleaser struct {
	grant *release.Grant
	err   error
	fn    func(ctx context.Context, req *request.Request) (*release.Grant, error)
}

func (f fakeReleaser) Release(ctx context.Context, req *request.Request) (*release.Grant, error) {
	if f.fn != nil {
		return f.fn(ctx, req)
	}
	return f.grant, f.err
}

func chdirTemp(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func newTestApp(t *testing.T, tmp string) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	// Stdout and Stderr share one buffer: assertions look at everything the user sees.
	var out, errb bytes.Buffer
	app := &App{
		Stdin:          strings.NewReader("s\n"),
		Stdout:         &out,
		Stderr:         &out,
		DevicePath:     filepath.Join(tmp, "device"),
		AuditPath:      filepath.Join(tmp, "audit.jsonl"),
		Getwd:          os.Getwd,
		VaultPath:      filepath.Join(t.TempDir(), "cofre"),
		HomePort:       -1,
		homeAfterSetup: func() int { return 0 },
	}
	registerInvariants(t, app, &out, tmp, filepath.Dir(app.VaultPath))
	return app, &out, &errb
}

func mustRun(t *testing.T, app *App, want int, args ...string) {
	t.Helper()
	if got := app.Main(args); got != want {
		t.Fatalf("Main(%v) = %d, want %d", args, got, want)
	}
}

func setupInit(t *testing.T, tmp string, app *App, canary string) {
	t.Helper()
	chdirTemp(t, tmp)
	if _, err := exec.LookPath("git"); err == nil {
		_ = exec.Command("git", "init", "-q", tmp).Run()
	}
	mustRun(t, app, 0, "setup", "--client-id", "test-client", "--client-secret", "secret", "--email", "dev@example.com")
	if err := os.WriteFile(".env", []byte("SECRET="+canary+"\nOTHER=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
}

func envContains(env []string, key, value string) bool {
	prefix := key + "="
	for _, e := range env {
		if strings.HasPrefix(e, prefix) && strings.TrimPrefix(e, prefix) == value {
			return true
		}
	}
	return false
}

func hasType(events []audit.Event, typ string) bool {
	for _, ev := range events {
		if ev.Type == typ {
			return true
		}
	}
	return false
}

func TestSetupCreatesDeviceAndSecondFails(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "cid", "--client-secret", "secret", "--email", "dev@example.com")
	if _, err := os.Stat(app.DevicePath); err != nil {
		t.Fatalf("device não criado: %v", err)
	}
	out.Reset()
	mustRun(t, app, 1, "setup", "--client-id", "cid", "--client-secret", "secret", "--email", "dev@example.com")
	if !strings.Contains(out.String(), "computador já está configurado") {
		t.Fatalf("saída não contém erro de dispositivo existente: %q", out.String())
	}
}

func TestInitCreatesEncRemovesPlainGitignoreHookNoCanary(t *testing.T) {
	tmp := t.TempDir()
	app, out, errb := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)

	if _, err := os.Stat(".env"); !os.IsNotExist(err) {
		t.Fatalf(".env deveria ter sido removido")
	}
	data, err := os.ReadFile(".env.enc")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), canary) {
		t.Fatalf(".env.enc vazou o canary")
	}
	gitignore, err := os.ReadFile(".gitignore")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".env", ".env.*", "!.env.enc", "!.env.*.enc"} {
		if !strings.Contains(string(gitignore), want) {
			t.Fatalf(".gitignore não contém %q", want)
		}
	}
	if strings.Contains(out.String()+errb.String(), canary) {
		t.Fatalf("stdout/stderr vazaram o canary")
	}
	if _, err := exec.LookPath("git"); err == nil {
		hook := filepath.Join(tmp, ".git", "hooks", "pre-commit")
		if _, err := os.Stat(hook); err != nil {
			t.Fatalf("hook não instalado: %v", err)
		}
	}
}

func TestEncryptMergesAndRemovesPlain(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)

	canary2 := "ENVGUARD_CANARY_999"
	if err := os.WriteFile(".env", []byte("NEWVAR="+canary2+"\nSECRET=changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	mustRun(t, app, 0, "encrypt", "--yes")
	if _, err := os.Stat(".env"); !os.IsNotExist(err) {
		t.Fatalf(".env deveria ter sido removido")
	}
	data, err := os.ReadFile(".env.enc")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), canary2) {
		t.Fatalf(".env.enc vazou o canary")
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, l := range enc.Vars() {
		keys[l.Key] = true
	}
	if !keys["NEWVAR"] || !keys["SECRET"] {
		t.Fatalf("variáveis mescladas ausentes: %v", keys)
	}
	if !strings.Contains(out.String(), "NEWVAR") {
		t.Fatalf("saída não contém NEWVAR: %q", out.String())
	}
}

func TestRunApproved(t *testing.T) {
	tmp := t.TempDir()
	app, out, errb := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)

	var gotArgv []string
	var gotEnv []string
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{grant: &release.Grant{Method: "oidc", Subject: "sub-1", Email: "dev@example.com", AuthTime: time.Now()}}
	}
	app.Exec = func(argv, env []string) (int, error) {
		gotArgv = append([]string(nil), argv...)
		gotEnv = append([]string(nil), env...)
		return 7, nil
	}
	out.Reset()
	errb.Reset()
	mustRun(t, app, 7, "run", "--", "cmd", "arg1")

	if !reflect.DeepEqual(gotArgv, []string{"cmd", "arg1"}) {
		t.Fatalf("argv = %v, want [cmd arg1]", gotArgv)
	}
	if !envContains(gotEnv, "SECRET", canary) {
		t.Fatalf("env não contém SECRET=%s", canary)
	}
	if strings.Contains(out.String()+errb.String(), canary) {
		t.Fatalf("stdout/stderr vazaram o canary")
	}
	// T218 (issue #31): the terminal says it was approved, before the command.
	if want := "EnvGuard: aprovado. Rodando cmd arg1 com 2 variáveis de .env.enc."; !strings.Contains(out.String(), want) {
		t.Fatalf("sem a linha de aprovado: %q", out.String())
	}
	auditData, err := os.ReadFile(app.AuditPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(auditData), canary) {
		t.Fatalf("auditoria vazou o canary")
	}
	events, err := audit.ReadAll(app.AuditPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"requested", "approved", "executed"} {
		if !hasType(events, typ) {
			t.Fatalf("auditoria não contém evento %s", typ)
		}
	}
	if !runner.ReplacesProcess && !hasType(events, "exited") {
		t.Fatalf("auditoria deveria conter exited quando o processo não substitui")
	}
}

func TestRunDenied(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)

	execCalled := false
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{err: &release.DenyError{Reason: "x"}}
	}
	app.Exec = func(argv, env []string) (int, error) {
		execCalled = true
		return 1, nil
	}
	out.Reset()
	mustRun(t, app, 3, "run", "--", "cmd")
	if strings.Contains(app.Stderr.(*bytes.Buffer).String(), "aprovado") {
		t.Fatal("negado não diz aprovado")
	}
	if execCalled {
		t.Fatal("Exec não deveria ter sido chamado")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if !hasType(events, "denied") {
		t.Fatal("auditoria não contém evento denied")
	}
}

func TestRunExpired(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)

	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{err: release.ErrExpired}
	}
	app.Exec = func(argv, env []string) (int, error) { t.Fatal("rodou sem aprovação"); return 0, nil }
	out.Reset()
	mustRun(t, app, 3, "run", "--", "cmd")
	events, _ := audit.ReadAll(app.AuditPath)
	if !hasType(events, "expired") {
		t.Fatal("auditoria não contém evento expired")
	}
}

func TestRunTamperedAfterApproval(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)

	execCalled := false
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			f, err := os.OpenFile(".env.enc", os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				_, _ = f.WriteString("\n# tampered\n")
				_ = f.Close()
			}
			return &release.Grant{Method: "oidc", Subject: "sub-1", Email: "dev@example.com", AuthTime: time.Now()}, nil
		}}
	}
	app.Exec = func(argv, env []string) (int, error) {
		execCalled = true
		return 1, nil
	}
	out.Reset()
	mustRun(t, app, 3, "run", "--", "cmd")
	if execCalled {
		t.Fatal("Exec não deveria ter sido chamado")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if !hasType(events, "denied") {
		t.Fatal("auditoria não contém evento denied")
	}
}

func TestCheckCleanOK(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)
	out.Reset()
	mustRun(t, app, 0, "check")
	if !strings.Contains(out.String(), "OK") {
		t.Fatalf("saída não contém OK: %q", out.String())
	}
}

func TestCheckPlainLineInEnc(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)
	f, err := os.OpenFile(".env.enc", os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("PLAIN_KEY=abc\n")
	_ = f.Close()
	out.Reset()
	mustRun(t, app, 1, "check")
	if !strings.Contains(out.String(), "erro:") || !strings.Contains(out.String(), "PLAIN_KEY") {
		t.Fatalf("saída de check inesperada: %q", out.String())
	}
	if strings.Contains(out.String(), "abc") {
		t.Fatalf("saída de check expôs valor: %q", out.String())
	}
}

func TestCheckTrackedDotenv(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git indisponível")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)
	if err := os.WriteFile(".env", []byte("SECRET=tracked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", tmp, "add", "-f", ".env").Run()
	out.Reset()
	mustRun(t, app, 1, "check")
	if !strings.Contains(out.String(), "erro:") || !strings.Contains(out.String(), ".env") {
		t.Fatalf("saída de check inesperada: %q", out.String())
	}
}

// Templates (.env.example etc.) are versioned on purpose: check accepts them, and
// the .gitignore written by init does not hide them.
func TestCheckAcceptsTemplates(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git indisponível")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_tpl")
	_ = os.MkdirAll(filepath.Join(tmp, "api"), 0o755)
	for _, f := range []string{".env.example", filepath.Join("api", ".env.example"), ".env.sample"} {
		if err := os.WriteFile(filepath.Join(tmp, f), []byte("SECRET=\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec.Command("git", "-C", tmp, "add", ".env.example", "api/.env.example", ".env.sample").Run(); err != nil {
		t.Fatalf("o .gitignore do init esconde os modelos: %v", err)
	}
	out.Reset()
	mustRun(t, app, 0, "check")
	if strings.Contains(out.String(), "example") || strings.Contains(out.String(), "sample") {
		t.Fatalf("check reclamou de modelo: %q", out.String())
	}
}

func TestLogVerifyAfterEvents(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_123"
	setupInit(t, tmp, app, canary)
	out.Reset()
	mustRun(t, app, 0, "log", "--verify")
	if !strings.Contains(out.String(), "auditoria íntegra") {
		t.Fatalf("saída de log --verify inesperada: %q", out.String())
	}
}
