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

// T66 (CLI side, doc 06 §14): a .env sent from the home is encrypted from
// memory into the vault; a second one joins it; nothing is written or removed in
// the folder, and no value reaches messages or the audit.
func TestUploadFromHome(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "ENVGUARD_CANARY_upload_9e41"
	proj := filepath.Join(t.TempDir(), "loja")
	_ = os.MkdirAll(proj, 0o755)
	// A .env already in the folder is not the one sent: it must stay untouched.
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("LOCAL=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir, status, err := app.uploadCheck(proj, ".env.enc", []string{"API_KEY"})
	if err != nil || dir != proj || status != "novo" {
		t.Fatalf("check: %q %q %v", dir, status, err)
	}
	if _, _, err := app.uploadCheck(proj, "../x.enc", nil); err == nil {
		t.Fatal("nome protegido com caminho aceito")
	}
	msg, err := app.uploadProtect(proj, ".env.enc", []byte("API_KEY="+canary+"\nDB_URL="+canary+"2\n"))
	if err != nil {
		t.Fatal(err)
	}
	vaultFile := filepath.Join(app.VaultPath, "local", "loja", ".env.enc")
	data, err := os.ReadFile(vaultFile)
	if err != nil {
		t.Fatalf("arquivo não foi para o cofre: %v (%s)", err, msg)
	}
	if strings.Contains(string(data), canary) {
		t.Fatal("valor em texto puro no cofre")
	}
	if b, _ := os.ReadFile(filepath.Join(proj, ".env")); string(b) != "LOCAL=1\n" {
		t.Fatal("o .env da pasta foi mudado ou removido")
	}

	_, status, err = app.uploadCheck(proj, ".env.enc", []string{"API_KEY", "NEW_KEY"})
	if err != nil || status != "juntar: 1 nova, 1 substituída" {
		t.Fatalf("check de juntar: %q %v", status, err)
	}
	if msg, err = app.uploadProtect(proj, ".env.enc", []byte("NEW_KEY="+canary+"3\n")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "NEW_KEY") {
		t.Fatalf("juntar: %q", msg)
	}
	if _, err := app.uploadProtect(proj, ".env.production.enc", []byte("P="+canary+"4\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app.VaultPath, "local", "loja", ".env.production.enc")); err != nil {
		t.Fatal("segundo arquivo do mesmo projeto não foi para o cofre")
	}
	auditData, _ := os.ReadFile(app.AuditPath)
	if strings.Contains(msg+out.String()+string(auditData), canary) {
		t.Fatal("valor na mensagem, na saída ou na auditoria")
	}
	if !strings.Contains(string(auditData), `"upload":true`) {
		t.Fatal("auditoria não marca o envio")
	}
}
