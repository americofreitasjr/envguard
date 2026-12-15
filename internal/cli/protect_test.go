package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// doc 06 §13.1: the home protects a folder it was given, without depending on
// the process folder; the plan changes nothing; no value appears in messages.
func TestProtectFromHome(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "ENVGUARD_CANARY_protect_51c2"
	proj := filepath.Join(t.TempDir(), "site")
	_ = os.MkdirAll(proj, 0o755)
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("API_KEY="+canary+"\nDB_URL="+canary+"2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(proj, "package.json"), []byte("{}"), 0o644)

	plan, err := app.protectPlan(proj)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan.Steps, "\n"), "Cifrar as 2 variáveis") || plan.Hint == "" {
		t.Fatalf("plano inesperado: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(proj, ".env")); err != nil {
		t.Fatal("o plano não pode mudar nada")
	}
	msg, err := app.protect(proj)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg+out.String(), canary) {
		t.Fatal("valor na mensagem")
	}
	if _, err := os.Stat(filepath.Join(proj, ".env")); !os.IsNotExist(err) {
		t.Fatal(".env em texto puro continua na pasta")
	}
	if _, err := os.Stat(filepath.Join(app.VaultPath, "local", "site", ".env.enc")); err != nil {
		t.Fatalf("arquivo não foi para o cofre: %v (%s)", err, msg)
	}
	if _, err := app.protectPlan(proj); err == nil || !strings.Contains(err.Error(), "já está protegido") {
		t.Fatalf("segunda vez deveria dizer que já está protegido: %v", err)
	}
	// New variables pasted in a .env join the protected file (the old encrypt).
	_ = os.WriteFile(filepath.Join(proj, ".env"), []byte("NEW_KEY="+canary+"3\n"), 0o600)
	if msg, err = app.protect(proj); err != nil || strings.Contains(msg, canary) {
		t.Fatalf("juntar variáveis: %v %q", err, msg)
	}
	if _, err := app.protectPlan("relativo/pasta"); err == nil {
		t.Fatal("caminho relativo deveria ser recusado")
	}
}
