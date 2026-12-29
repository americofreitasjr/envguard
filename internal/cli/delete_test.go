package cli

import (
	"context"
	"errors"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// T73, T74 (CLI): one approval deletes a vault file, a file of "A organizar"
// and a project-folder file; the other files stay; the vault gets a commit and
// the audit records each file; a denied approval deletes nothing.
func TestDeleteFiles(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "ENVGUARD_CANARY_delete_3b7a"
	proj := filepath.Join(t.TempDir(), "loja")
	_ = os.MkdirAll(proj, 0o755)
	for _, n := range []string{"dev.env", "prd.env", "hml.env"} {
		if _, _, err := app.uploadStore(n, []byte("K="+canary+n+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"dev", "prd"} {
		if _, err := app.organizeLink("a-organizar/"+n+".env.enc", "", proj, "", homepage.FilePlace{Tag: n}, false); err != nil {
			t.Fatal(err)
		}
	}
	dev := filepath.Join(app.VaultPath, "local", "loja", "dev.env.enc")
	prd := filepath.Join(app.VaultPath, "local", "loja", "prd.env.enc")
	hml := filepath.Join(app.VaultPath, "a-organizar", "hml.env.enc")
	chdirTemp(t, proj)
	_ = os.WriteFile(filepath.Join(proj, "velho.env"), []byte("V="+canary+"v\n"), 0o600)
	mustRun(t, app, 0, "init", "--no-cofre", "--yes", "velho.env")
	velho := filepath.Join(proj, "velho.env.enc")
	if where, warn := app.deleteInfo(velho); where != "na pasta do projeto" || warn == "" {
		t.Fatalf("aviso de arquivo fora do git: %q %q", where, warn)
	}
	if where, _ := app.deleteInfo(hml); where != "no cofre, sem projeto" {
		t.Fatalf("onde: %q", where)
	}

	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{err: release.ErrDenied}
	}
	if _, err := app.deleteNow([]string{prd, hml}); err == nil {
		t.Fatal("excluiu com a aprovação negada")
	}
	for _, f := range []string{prd, hml} {
		if _, err := os.Stat(f); err != nil {
			t.Fatal("arquivo sumiu sem aprovação")
		}
	}

	var seen *request.Request
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			seen = req
			return &release.Grant{Method: "oidc", Subject: "s", Email: "dev@example.com", AuthTime: time.Now()}, nil
		}}
	}
	if _, err := app.deleteNow([]string{prd, hml, velho}); err != nil {
		t.Fatal(err)
	}
	if seen == nil || seen.Op != "delete" || len(seen.Files) != 3 || seen.Files[0].Tag != "prd" {
		t.Fatalf("pedido: %+v", seen)
	}
	for _, f := range []string{prd, hml, velho} {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s continua", f)
		}
	}
	if _, err := os.Stat(dev); err != nil {
		t.Fatal("o outro arquivo do projeto saiu junto")
	}
	if log, _ := exec.Command("git", "-C", app.VaultPath, "log", "--oneline", "-1").Output(); !strings.Contains(string(log), "excluir 2 arquivos") {
		t.Fatalf("commit no cofre: %s", log)
	}
	auditData, _ := os.ReadFile(app.AuditPath)
	if strings.Count(string(auditData), `"type":"deleted"`) != 3 || strings.Contains(string(auditData)+out.String(), canary) {
		t.Fatal("auditoria sem os 3 deleted, ou valor vazado")
	}
}
