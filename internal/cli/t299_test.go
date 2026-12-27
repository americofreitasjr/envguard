package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/update"
)

type noRelease struct{ t *testing.T }

func (n noRelease) Release(context.Context, *request.Request) (*release.Grant, error) {
	n.t.Error("a atualização pediu aprovação")
	return nil, &release.DenyError{Reason: release.ReasonUser}
}

// T299 (doc 06 §50, R26): the update swaps the program without an approval,
// keeps the request and the result in the audit, and swaps nothing when the
// audit cannot be written.
func TestT299UpdateWithoutApproval(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	app.Releaser = func(keystore.Config) release.Releaser { return noRelease{t} }
	exe := filepath.Join(tmp, "envguard-teste")
	if err := os.WriteFile(exe, []byte("antiga"), 0o755); err != nil {
		t.Fatal(err)
	}
	rel := &update.Release{Version: "9.9.9", Tag: "v9.9.9"}
	targets := []update.Target{{Path: exe, Data: []byte("nova")}}
	if err := app.installUpdate(rel, exe, targets); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "nova" {
		t.Fatal("não trocou o programa")
	}
	log, _ := os.ReadFile(app.auditPath())
	for want, there := range map[string]bool{`"requested"`: true, `"updated"`: true, `"approved"`: false} {
		if strings.Contains(string(log), want) != there {
			t.Errorf("auditoria com %s: esperado %v", want, there)
		}
	}

	kept := app.AuditPath
	defer func() { app.AuditPath = kept }()           // the invariants read it at the end
	app.AuditPath = filepath.Join(exe, "audit.jsonl") // inside a file: cannot be written
	targets[0].Data = []byte("outra")
	if err := app.installUpdate(rel, exe, targets); err == nil || !strings.Contains(err.Error(), "auditoria") {
		t.Fatalf("sem auditoria: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "nova" {
		t.Fatal("trocou o programa sem gravar na auditoria")
	}
}
