package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/vault"
)

const cName = "EGCAN-59byname0000000001"

// outText is what the app printed since the last call.
func outText(app *App) func() string {
	out := app.Stdout.(interface{ String() string })
	at := len(out.String())
	return func() string {
		s := out.String()[at:]
		at += len(s)
		return s
	}
}

// panelSetup is inheritSetup plus Painel Web, only with a name, with dev and
// prd and no default.
func panelSetup(t *testing.T) (*inheritLab, string) {
	t.Helper()
	l := inheritSetup(t)
	id, err := l.app.newProject("Painel Web", "")
	if err != nil {
		t.Fatal(err)
	}
	reg, _, _ := l.app.loadRegistry()
	entry := reg.Projects[id].Entry
	vaultEnv(t, l.app, entry, "dev.env.enc", "dev", "K="+cName+"\n")
	vaultEnv(t, l.app, entry, "prd.env.enc", "prd", "K="+cName+"P\n")
	return l, id
}

// T369 (doc 06 §59): a project is a record with a name. Without a folder it
// gets a place in the vault that nothing uses; with one, the repository's;
// a repeated name, a folder of another project and an empty name are refused.
func TestT369NewProject(t *testing.T) {
	l := inheritSetup(t)
	app := l.app
	id, err := app.newProject("  Painel  Web ", "")
	if err != nil {
		t.Fatal(err)
	}
	reg, _, _ := app.loadRegistry()
	p := reg.Projects[id]
	if !vault.ValidEntry(p.Entry) || !strings.HasPrefix(p.Entry, "local/painel") || !reg.ProjectOK(id) {
		t.Fatalf("projeto = %+v", p)
	}
	if _, mine := app.myRegistry(); len(mine.Folders) != 1 {
		t.Errorf("sem pasta, e as pastas = %v", mine.Folders)
	}
	for _, name := range []string{"", "   ", "LOJA", "painel web", "Painel-Web", "!!!"} {
		if _, err := app.newProject(name, ""); err == nil {
			t.Errorf("nome %q aceito", name)
		}
	}
	// Files already in local/avulso never come into a new project.
	vaultEnv(t, app, "local/avulso", ".env.enc", "dev", "K="+cName+"\n")
	id, err = app.newProject("Avulso", "")
	if err != nil {
		t.Fatal(err)
	}
	reg, _, _ = app.loadRegistry()
	if e := reg.Projects[id].Entry; e != "local/avulso-2" || len(app.namedFiles(id, reg.Projects[id])) != 0 {
		t.Errorf("lugar usado de novo: %s", e)
	}
	if _, err := app.newProject("Outra", l.dir); err == nil || !strings.Contains(err.Error(), "já é do projeto loja") {
		t.Errorf("pasta de outro projeto: %v", err)
	}
	dir := t.TempDir()
	id, err = app.newProject("Entregas", dir)
	if err != nil {
		t.Fatal(err)
	}
	if lk := app.regFind(dir); lk.ID != id {
		t.Errorf("a pasta não é do projeto: %+v", lk)
	}
}

// T370: run and edit take the project by its name from any folder; the word
// is the environment of the folder first; without a default, nothing is
// guessed and the message has the command that works.
func TestT370RunByName(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	said := outText(app)
	got, env := captureRun(app)
	t.Chdir(t.TempDir())
	mustRun(t, app, 1, "run", "painel-web", "--", "node")
	if s := said(); got.File != "" || !strings.Contains(s, "não tem ambiente padrão") || !strings.Contains(s, "run painel-web:dev -- <comando>") || !strings.Contains(s, "dev, prd") {
		t.Fatalf("sem padrão: %s", s)
	}
	for _, ref := range []string{"painel-web:prd", "Painel Web:PRD", "PAINEL-WEB:prd"} {
		*env = nil
		mustRun(t, app, 0, "run", ref, "--", "node")
		if !envContains(*env, "K", cName+"P") || got.Tag != "prd" || got.Project != "Painel Web" || got.ByDefault {
			t.Fatalf("%s: %+v", ref, got)
		}
	}
	if cwd, _ := os.Getwd(); got.Cwd != cwd || got.ProjectRoot != "" || got.GitRemote != "" {
		t.Errorf("a aprovação mostra a pasta %q, raiz %q", got.Cwd, got.ProjectRoot)
	}
	mustRun(t, app, 1, "run", "painel-web:hml", "--", "node")
	if s := said(); !strings.Contains(s, "não tem o ambiente hml; ele tem: dev, prd") {
		t.Errorf("ambiente que não existe: %s", s)
	}
	mustRun(t, app, 1, "run", "nada", "--", "node")
	if s := said(); !strings.Contains(s, "nenhum projeto se chama nada") {
		t.Errorf("projeto que não existe: %s", s)
	}
	// The default, without a folder in this computer; its change is said in
	// the next approval, whatever the folder.
	if _, err := app.projectDefault(panel, "dev.env.enc"); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "run", "painel-web", "--", "node")
	if !envContains(*env, "K", cName) || !got.ByDefault || !got.Default || got.DefaultWas != "" {
		t.Fatalf("padrão: %+v", got)
	}
	if _, err := app.projectDefault(panel, "prd.env.enc"); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	mustRun(t, app, 0, "run", "painel-web", "--", "node")
	if got.Tag != "prd" || got.DefaultWas != "dev.env.enc" {
		t.Fatalf("troca do padrão sem aviso: %+v", got)
	}
	// In the folder of loja: dev is its environment, even with a project dev.
	regProjectFor(t, app, "dev", "local/dev")
	vaultEnv(t, app, "local/dev", ".env.enc", "prd", "K="+cName+"D\n")
	t.Chdir(l.dir)
	mustRun(t, app, 0, "run", "dev", "--", "node")
	if got.Project != "loja" || got.Tag != "dev" {
		t.Fatalf("o ambiente da pasta não venceu: %+v", got)
	}
	mustRun(t, app, 0, "run", "dev:prd", "--", "node")
	if got.Project != "dev" || !envContains(*env, "K", cName+"D") {
		t.Fatalf("dev:prd: %+v", got)
	}
	// Another project's name inside this folder: its files, and never the
	// git of the folder in the approval.
	mustRun(t, app, 0, "run", "comuns:prd", "--", "node")
	if got.Project != "comuns" || got.GitRemote != "" {
		t.Fatalf("outro projeto daqui: %+v", got)
	}
	mustRun(t, app, 0, "run", "--", "node")
	if got.Project != "loja" || got.DefaultWas != "" {
		t.Errorf("o uso pelo nome mudou o último padrão da pasta: %+v", got)
	}
	// Two names the terminal cannot tell apart.
	regProjectFor(t, app, "Páinel_Web", "local/p3")
	regProjectFor(t, app, "painel web", "local/p4")
	mustRun(t, app, 1, "run", "painel-web:dev", "--", "node")
	if s := said(); !strings.Contains(s, "mais de um projeto se chama") {
		t.Errorf("nome repetido: %s", s)
	}
}

// T371 (R62): a name or a default changed in the repository, without the
// signature, is refused by name until the person confirms it.
func TestT371TamperedName(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	said := outText(app)
	got, _ := captureRun(app)
	t.Chdir(t.TempDir())
	tamper(t, app, func(r *registry.Registry) { r.Projects[panel].Entry = "local/comuns" })
	app.regInvalidate()
	mustRun(t, app, 1, "run", "painel-web:dev", "--", "node")
	if s := said(); got.File != "" || !strings.Contains(s, "pode ter sido mudado fora do EnvGuard") {
		t.Fatalf("nome mudado por fora aceito: %s", s)
	}
	if _, err := app.confirmProject(panel); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "run", "painel-web:dev", "--", "node")
	if got.File != l.comDev {
		t.Errorf("depois de conferir: %s", got.File)
	}
}

// T372: taking a file out keeps it, encrypted, among the ones without a
// project; the default that named it goes; a file others inherit from stays.
// .env comes back as .env in a project without one.
func TestT372DetachFile(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	l.link(t, "dev", "prd")
	if _, err := app.detachFile(l.comDev); err == nil || !strings.Contains(err.Error(), "herda") {
		t.Errorf("arquivo herdado saiu: %v", err)
	}
	if _, err := app.projectDefault(panel, "dev.env.enc"); err != nil {
		t.Fatal(err)
	}
	reg, _, _ := app.loadRegistry()
	file := filepath.Join(app.VaultPath, filepath.FromSlash(reg.Projects[panel].Entry), "dev.env.enc")
	before, _ := os.ReadFile(file)
	msg, err := app.detachFile(file)
	if err != nil || !strings.Contains(msg, "ficou sem ambiente padrão") {
		t.Fatalf("%q %v", msg, err)
	}
	loose := app.organizeList()
	if len(loose) != 1 || loose[0].Tag != "dev" {
		t.Fatalf("sem projeto = %+v", loose)
	}
	if after, _ := os.ReadFile(loose[0].File); string(after) != string(before) {
		t.Error("o arquivo mudou ao sair do projeto")
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("o arquivo continua no projeto")
	}
	if reg, _, _ = app.loadRegistry(); reg.Projects[panel].Default != "" {
		t.Error("o padrão ainda aponta para o arquivo que saiu")
	}
	if _, err := app.detachFile(loose[0].File); err == nil {
		t.Error("tirou de um projeto um arquivo sem projeto")
	}
	if _, err := app.organizeLink(loose[0].Rel, panel, "", "", homepage.FilePlace{Tag: "dev"}, false); err != nil {
		t.Fatal(err)
	}
	// .env-2 only avoided a clash among the loose ones.
	vaultEnv(t, app, "a-organizar", ".env-2.enc", "hml", "K="+cName+"\n")
	if msg, err := app.organizeLink("a-organizar/.env-2.enc", panel, "", "", homepage.FilePlace{Tag: "hml"}, false); err != nil || !strings.Contains(msg, ".env.enc guardado em Painel Web") {
		t.Errorf("%q %v", msg, err)
	}
}

// T373: an SSH key goes to several projects; attaching changes no recipient
// and no key; joining keeps the keys; one deleted does not show.
func TestT373AttachKeys(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	var ids []string
	for _, n := range []string{"loja-web", "testes"} {
		k, err := sshkeys.Generate()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.sshAddKey(k, n, false); err != nil {
			t.Fatal(err)
		}
	}
	st, _, err := app.sshStore()
	if err != nil {
		t.Fatal(err)
	}
	for id := range st.Keys {
		ids = append(ids, id)
	}
	if _, err := app.projectKeys(panel, []string{"nao-existe"}, ""); err == nil {
		t.Error("chave fora da lista anexada")
	}
	if _, err := app.projectKeys(panel, ids, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := app.projectKeys(l.loja, ids[:1], ""); err != nil {
		t.Fatal(err)
	}
	keys := func(id string) int {
		for _, p := range app.homeRegistry().Projects {
			if p.ID == id {
				return len(p.Keys)
			}
		}
		return -1
	}
	if keys(panel) != 2 || keys(l.loja) != 1 {
		t.Fatalf("chaves = %d e %d", keys(panel), keys(l.loja))
	}
	if _, err := app.projectKeys(panel, nil, ids[0]); err != nil || keys(panel) != 1 {
		t.Errorf("tirar = %v, %d", err, keys(panel))
	}
	if _, err := app.joinProjects(l.loja, panel); err != nil {
		t.Fatal(err)
	}
	if keys(l.loja) != 2 {
		t.Errorf("juntar perdeu chaves: %d", keys(l.loja))
	}
	if st2, _, _ := app.sshStore(); len(st2.Keys) != 2 {
		t.Error("anexar mexeu nas chaves")
	}
	if err := app.regUpdate(nil, "teste", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		reg.Projects[l.loja].Attach("excluida")
		return []string{l.loja}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if keys(l.loja) != 2 {
		t.Error("uma chave excluída ainda aparece")
	}
}
