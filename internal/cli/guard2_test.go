package cli

import (
	"context"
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
