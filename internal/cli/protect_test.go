package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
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
	// T216: a .env with a name the protected file has: the plan says which
	// value of the vault it replaces, before anything changes.
	_ = os.WriteFile(filepath.Join(proj, ".env"), []byte("API_KEY=velho\nNEW_KEY="+canary+"3\n"), 0o600)
	if plan, err = app.protectPlan(proj); err != nil || strings.Join(plan.Replaced, ",") != "API_KEY" ||
		!strings.Contains(strings.Join(plan.Steps, "\n"), "1 nova, 1 substituída") {
		t.Fatalf("plano com substituição: %+v %v", plan, err)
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
// T70 (CLI): a sent file goes encrypted to a-organizar/ in the vault, with its
// name and the suggested tag; linking moves it to the project without
// decrypting (the ciphertext is the same); a name conflict asks before joining;
// a tag change is audited; no value in output, audit or vault.
func TestOrganizeFromHome(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "ENVGUARD_CANARY_upload_9e41"
	proj := filepath.Join(t.TempDir(), "loja")
	_ = os.MkdirAll(proj, 0o755)
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("LOCAL=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rel, tag, err := app.uploadStore("dev.env", []byte("API_KEY="+canary+"\nDB_URL="+canary+"2\n"))
	if err != nil || rel != "a-organizar/dev.env.enc" || tag != "dev" {
		t.Fatalf("store: %q %q %v", rel, tag, err)
	}
	rel2, _, _ := app.uploadStore("dev.env", []byte("API_KEY="+canary+"3\nNEW_KEY="+canary+"4\n"))
	if rel2 != "a-organizar/dev-2.env.enc" {
		t.Fatalf("nome repetido em A organizar: %q", rel2)
	}
	if _, _, err := app.uploadStore("../x.env", []byte("A=1\n")); err == nil {
		t.Fatal("nome com caminho aceito")
	}
	list := app.organizeList()
	if len(list) != 2 || list[0].Tag != "dev" || list[0].Count != 2 {
		t.Fatalf("A organizar: %+v", list)
	}
	src := filepath.Join(app.VaultPath, "a-organizar", "dev.env.enc")
	cipher, _ := os.ReadFile(src)
	if strings.Contains(string(cipher), canary) {
		t.Fatal("valor em texto puro no cofre")
	}

	msg, err := app.organizeLink(rel, "", proj, "", homepage.FilePlace{Tag: "dev"}, false)
	if err != nil {
		t.Fatal(err)
	}
	// The final name and the project's name, never local/… (achados 44 e 105).
	if msg != "dev.env.enc guardado em loja" {
		t.Fatalf("mensagem do Ligar: %q", msg)
	}
	dst := filepath.Join(app.VaultPath, "local", "loja", "dev.env.enc")
	moved, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("não foi para o projeto: %v (%s)", err, msg)
	}
	if string(moved) != string(cipher) {
		t.Fatal("ligar mudou o conteúdo cifrado")
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("o arquivo continua em A organizar")
	}
	if b, _ := os.ReadFile(filepath.Join(proj, ".env")); string(b) != "LOCAL=1\n" {
		t.Fatal("o .env da pasta foi mudado")
	}

	// Same name: a conflict with counts; tag dev taken: an error; joining
	// only when asked.
	_, err = app.organizeLink(rel2, "", proj, "dev.env.enc", homepage.FilePlace{Tag: "hml"}, false)
	var c *homepage.NameConflict
	if !errors.As(err, &c) || c.Added != 1 || c.Replaced != 1 || c.Suggest != "dev-2.env.enc" {
		t.Fatalf("conflito de nome: %v", err)
	}
	if _, err := app.organizeLink(rel2, "", proj, "outro.env.enc", homepage.FilePlace{Tag: "dev"}, false); err == nil || !strings.Contains(err.Error(), "já é de dev.env.enc") {
		t.Fatalf("tag repetida aceita: %v", err)
	}
	if _, err := app.organizeLink(rel2, "", proj, "dev.env.enc", homepage.FilePlace{}, true); err != nil {
		t.Fatal(err)
	}
	joined, _ := os.ReadFile(dst)
	enc, err := envfile.ParseEnc(joined)
	if err != nil || len(enc.Vars()) != 3 || enc.Tag() != "dev" {
		t.Fatalf("juntar: %d variáveis, tag %q, %v", len(enc.Vars()), enc.Tag(), err)
	}
	if len(app.organizeList()) != 0 {
		t.Fatal("A organizar deveria estar vazio")
	}

	// run dev in the project folder finds the linked file.
	chdirTemp(t, proj)
	if got, err := app.resolveTag("dev", "run"); err != nil || got.Path != dst {
		t.Fatalf("run dev: %v %v", got.Path, err)
	}
	if m, err := app.setTag(dst, "Local"); err != nil || !strings.Contains(m, "local") {
		t.Fatalf("trocar tag: %q %v", m, err)
	}
	auditData, _ := os.ReadFile(app.AuditPath)
	if strings.Contains(msg+out.String()+string(auditData), canary) {
		t.Fatal("valor na mensagem, na saída ou na auditoria")
	}
	for _, want := range []string{`"upload":true`, `"type":"organize"`, `"from":"dev","to":"local"`} {
		if !strings.Contains(string(auditData), want) {
			t.Fatalf("auditoria sem %s", want)
		}
	}
}
