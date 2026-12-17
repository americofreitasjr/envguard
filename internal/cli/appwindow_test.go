package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
)

// T78: "navegador padrão" is saved in this computer's configuration without
// approval, and the change goes to the audit as config, without values.
// T79: "Limpar a janela" deletes only the window's profile.
func TestAppWindowFromHome(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-70aw00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	w := &homeAppWindow{a: app}
	if v := w.view(); !v.App || !v.Configured {
		t.Fatalf("padrão deveria ser a janela própria: %+v", v)
	}
	if err := w.set(false); err != nil {
		t.Fatal(err)
	}
	if dev := app.loadDeviceQuiet(); dev == nil || !dev.Config.DefaultBrowser {
		t.Fatal("a escolha não foi gravada")
	}
	if v := w.view(); v.App {
		t.Fatal("a página deveria mostrar o navegador padrão")
	}
	events, err := audit.ReadAll(app.auditPath())
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Type != "config" || last.Fields["app_window"] != false || shortField(last) != "abrir no navegador padrão" {
		t.Fatalf("auditoria: %+v", last)
	}
	raw, _ := os.ReadFile(app.auditPath())
	if strings.Contains(string(raw), "EGCAN-70aw00aa11bb22cc") {
		t.Fatal("valor na auditoria")
	}
	if err := w.set(true); err != nil {
		t.Fatal(err)
	}
	if dev := app.loadDeviceQuiet(); dev.Config.DefaultBrowser {
		t.Fatal("não voltou para a janela própria")
	}

	prof, err := appwindow.ProfileDir()
	if err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(filepath.Dir(prof), "outra")
	for _, d := range []string{filepath.Join(prof, "Default"), sibling} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	msg, err := w.clear()
	if err != nil || !strings.Contains(msg, "limpa") {
		t.Fatalf("limpar: %q %v", msg, err)
	}
	if fileExists(prof) || !fileExists(sibling) {
		t.Fatal("limpar deveria apagar só o perfil")
	}
	_ = os.RemoveAll(sibling)
}
