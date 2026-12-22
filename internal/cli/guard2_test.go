package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// The .env.enc changed between the request and the approval: the editor is
// not opened, the values are not decrypted and the audit says denied (the same
// as TestRunTamperedAfterApproval does for run).
func TestEditRefusesWhenFileChangedBeforeApproval(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_edit_toctou"
	setupInit(t, tmp, app, canary)

	opened := false
	app.EditReleaser = func(_ keystore.Config, cont release.Continuation) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			f, err := os.OpenFile(".env.enc", os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.WriteString("\n# alterado antes da aprovação\n")
			_ = f.Close()
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			defer srv.Close()
			_, _, err = cont(ctx, testGrant, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
			if err == nil {
				opened = true
				return testGrant, nil
			}
			return nil, err
		}}
	}
	out.Reset()
	mustRun(t, app, 3, "edit")
	if opened {
		t.Fatal("o editor foi aberto com o arquivo alterado depois do pedido")
	}
	if !strings.Contains(out.String(), "arquivo alterado após a aprovação") {
		t.Fatalf("saída sem o motivo: %q", out.String())
	}
	if strings.Contains(out.String(), canary) {
		t.Fatal("valor na saída")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if !hasType(events, "denied") {
		t.Fatal("auditoria não contém evento denied")
	}
}

// The window sentence names the methods of this computer; an old event of the
// log, without the method of the time, says "nova autenticação".
func TestWindowSentenceWords(t *testing.T) {
	for _, c := range []struct {
		sec         int
		words, want string
	}{
		{0, "código", "novo código a cada pedido"},
		{300, "login ou passkey", "sem novo login ou passkey por 5 minutos"},
		{0, "", "nova autenticação a cada pedido"},
		{3600, "", "sem nova autenticação por 1 hora"},
	} {
		if got := windowSentence(c.sec, c.words); got != c.want {
			t.Errorf("windowSentence(%d, %q) = %q, queria %q", c.sec, c.words, got, c.want)
		}
	}
}

// The help says what this computer asks to approve, never "login ou código"
// fixed; before the setup, "a autenticação completa".
func TestHelpNamesConfiguredMethod(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	help := func(cmd string) string {
		out.Reset()
		mustRun(t, app, 0, "help", cmd)
		return out.String()
	}
	if h := help("vault"); !strings.Contains(h, "(pede a autenticação completa)") {
		t.Fatalf("antes do setup: %s", h)
	}
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "test-client", "--client-secret", "secret", "--email", "dev@example.com")
	vault, config := help("vault"), help("config")
	if !strings.Contains(vault, "(pede o login)") || !strings.Contains(config, "depois de aprovar com o login, run e edit") {
		t.Fatalf("ajuda com login:\n%s\n%s", vault, config)
	}
	for _, h := range []string{vault, config} {
		if strings.Contains(h, "login ou código") || strings.Contains(h, "{metodo}") {
			t.Fatalf("ajuda com texto fixo: %s", h)
		}
	}
}

// A cancelled operation is written in Portuguese in the audit and on the
// terminal, at the origin: never "context canceled" (reteste).
func TestCancelledOperationInPortuguese(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_cancel")
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{err: fmt.Errorf("aprovação: %w", context.Canceled)}
	}
	app.Exec = func(argv, env []string) (int, error) { t.Fatal("Exec chamado"); return 0, nil }
	out.Reset()
	mustRun(t, app, 1, "run", "--", "cmd")
	if !strings.Contains(out.String(), "erro: cancelada no terminal") || strings.Contains(out.String(), "context canceled") {
		t.Fatalf("saída: %q", out.String())
	}
	events, _ := audit.ReadAll(app.AuditPath)
	last := events[len(events)-1]
	if last.Type != "error" || last.Fields["error"] != "cancelada no terminal" {
		t.Fatalf("auditoria: %s %v", last.Type, last.Fields)
	}

	app.lend = &homeLend{}
	if got := app.failText(context.Canceled); got != "cancelada no EnvGuard" {
		t.Errorf("pelo EnvGuard: %q", got)
	}
	if got := app.failText(errors.New("outro erro")); got != "outro erro" {
		t.Errorf("outro erro: %q", got)
	}
}

// Conectar o repositório is named as such in the summary of the audit (the
// Último of the home and the log), not only "configuração".
func TestConnectVaultSummary(t *testing.T) {
	for _, ev := range []audit.Event{
		{Type: "requested", Fields: map[string]any{"op": "config", "argv": []any{"vault", "remote", "git@github.com:ana/cofre.git"}}},
		{Type: "config", Fields: map[string]any{"vault_remote": "git@github.com:ana/cofre.git", "previous_vault_remote": ""}},
	} {
		if got := shortField(ev); got != "conectar o repositório do cofre" {
			t.Errorf("%s: %q", ev.Type, got)
		}
	}
	reauth := audit.Event{Type: "requested", Fields: map[string]any{"op": "config", "argv": []any{"config", "reauth", "15 minutos"}}}
	if got := shortField(reauth); got != "mudar a configuração" {
		t.Errorf("reauth: %q", got)
	}
}
