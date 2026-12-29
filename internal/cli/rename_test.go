package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
)

// T210 and T211 (doc 06 §36.1): a file sent as .env.example is renamed to
// .env in the vault, with the same encrypted content and tag; the project's
// default follows it; run without a tag finds it. Model names, names the
// project already has, invalid names and files outside the vault are
// refused, and nothing changes.
func TestT210RenameVaultFile(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "ENVGUARD_CANARY_rename_7c21"
	proj := filepath.Join(t.TempDir(), "gateway")
	_ = os.MkdirAll(proj, 0o755)

	rel, _, err := app.uploadStore(".env.example", []byte("API_KEY="+canary+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.organizeLink(rel, "", proj, "", homepage.FilePlace{}, false); err != nil {
		t.Fatal(err)
	}
	rel2, _, _ := app.uploadStore("dev.env", []byte("API_KEY="+canary+"2\n"))
	if _, err := app.organizeLink(rel2, "", proj, "", homepage.FilePlace{Tag: "dev"}, false); err != nil {
		t.Fatal(err)
	}
	vdir := filepath.Join(app.VaultPath, "local", "gateway")
	src := filepath.Join(vdir, ".env.example.enc")
	cipher, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.setDefault(proj, ".env.example.enc"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(app.AuditPath)

	for name, want := range map[string]string{
		".env.sample": "arquivo modelo",
		"dev.env":     "já tem dev.env.enc",
		"../x":        "nome de arquivo inválido",
		"  ":          "escreva o nome novo",
	} {
		if _, err := app.renameFile(src, name); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("renomear para %q: %v", name, err)
		}
	}
	plain := filepath.Join(proj, "fora.env.enc")
	_ = os.WriteFile(plain, cipher, 0o644)
	if _, err := app.renameFile(plain, ".env"); err == nil || !strings.Contains(err.Error(), "só arquivos do cofre") {
		t.Fatalf("arquivo fora do cofre: %v", err)
	}
	if after, _ := os.ReadFile(app.AuditPath); string(after) != string(before) {
		t.Fatal("recusa mudou a auditoria")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("recusa mexeu no arquivo")
	}

	msg, err := app.renameFile(src, ".env")
	if err != nil || msg != ".env.example.enc agora se chama .env.enc. Ele continua o ambiente padrão: envguard run -- <comando>, sem ambiente, usa este arquivo." {
		t.Fatalf("renomear: %q %v", msg, err)
	}
	dst := filepath.Join(vdir, ".env.enc")
	if got, _ := os.ReadFile(dst); string(got) != string(cipher) {
		t.Fatal("o conteúdo cifrado mudou")
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("o nome antigo continua no cofre")
	}
	reg, _, err := app.loadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if id := reg.ByEntry("local/gateway"); id == "" || reg.Projects[id].Default != ".env.enc" {
		t.Fatal("o padrão do projeto não seguiu o nome novo")
	}
	chdirTemp(t, proj)
	if got, byDefault, err := app.pickEnc(".env.enc", "", false, "run"); err != nil || got.Path != dst || !byDefault {
		t.Fatalf("run sem tag: %s %v %v", got.Path, byDefault, err)
	}
	if m, err := app.renameFile(dst, ".env"); err != nil || m != "" {
		t.Fatalf("mesmo nome: %q %v", m, err)
	}
	auditData, _ := os.ReadFile(app.AuditPath)
	if !strings.Contains(string(auditData), `"type":"rename"`) || !strings.Contains(string(auditData), `"from":".env.example.enc"`) {
		t.Fatal("auditoria sem rename")
	}
	if strings.Contains(msg+out.String()+string(auditData), canary) {
		t.Fatal("valor na mensagem, na saída ou na auditoria")
	}
}

// T215 (doc 06 §36.1): a project with only .env.enc and no default marked
// has .env.enc as its default by itself; renaming it marks the new name, so
// run without a tag keeps working.
func TestT215RenameImplicitDefault(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	proj := filepath.Join(t.TempDir(), "loja")
	_ = os.MkdirAll(proj, 0o755)
	rel, _, err := app.uploadStore(".env", []byte("API_KEY=ENVGUARD_CANARY_impl_41\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.organizeLink(rel, "", proj, "", homepage.FilePlace{}, false); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(app.VaultPath, "local", "loja", ".env.enc")
	msg, err := app.renameFile(src, "loja.env")
	if err != nil || !strings.Contains(msg, "continua o ambiente padrão") {
		t.Fatalf("renomear: %q %v", msg, err)
	}
	// One file, one name in the vault's commit: never "renomear 2 arquivos".
	if out, err := exec.Command("git", "-C", app.VaultPath, "log", "-2", "--format=%s").Output(); err != nil ||
		!strings.Contains(string(out), "renomear local/loja/.env.enc → local/loja/loja.env.enc\n") {
		t.Fatalf("commit do cofre: %q %v", out, err)
	}
	chdirTemp(t, proj)
	got, byDefault, err := app.pickEnc(".env.enc", "", false, "run")
	if err != nil || filepath.Base(got.Path) != "loja.env.enc" || !byDefault {
		t.Fatalf("run sem tag: %s %v %v", got.Path, byDefault, err)
	}
}
