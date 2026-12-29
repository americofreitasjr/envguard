package cli

import (
	"context"
	"errors"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// captureRun makes run record the request and the environment.
func captureRun(app *App) (*request.Request, *[]string) {
	got := &request.Request{}
	env := &[]string{}
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, r *request.Request) (*release.Grant, error) {
			*got = *r
			return testGrant, nil
		}}
	}
	app.Exec = func(argv, e []string) (int, error) { *env = e; return 0, nil }
	return got, env
}

// T106 and T110: init registers the folder; another folder of this machine
// (a clone without remote) added to the project runs with the project's files
// and default; the approval shows the project.
func TestRegistryRunUsesProject(t *testing.T) {
	canary := "EGCAN-24rg00aa11bb22cc"
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET="+canary+"\n")
	mustRun(t, app, 0, "init", "--yes")
	lk := app.regFind(tmp)
	if lk.Project == nil || lk.Project.Entry != "github.com/voce/loja" || lk.Project.Name != "loja" {
		t.Fatalf("init não registrou a pasta: %+v", lk)
	}
	if _, err := app.renameProject(lk.ID, "Loja"); err != nil {
		t.Fatal(err)
	}

	other := t.TempDir()
	if _, err := app.addProjectFolder(lk.ID, other); err != nil {
		t.Fatal(err)
	}
	chdirTemp(t, other)
	app.Getwd = func() (string, error) { return other, nil }
	got, env := captureRun(app)
	mustRun(t, app, 0, "run", "--", "node")
	if !envContains(*env, "SECRET", canary) {
		t.Fatal("a pasta nova não usou o arquivo do projeto")
	}
	if got.Project != "Loja" || got.ProjectRoot != other {
		t.Fatalf("pedido: projeto=%q pasta=%q", got.Project, got.ProjectRoot)
	}

	// The default is the project's: marked in one folder, used in the other.
	enc := filepath.Join(app.VaultPath, "github.com", "voce", "loja", ".env.enc")
	data, _ := os.ReadFile(enc)
	_ = os.WriteFile(filepath.Join(filepath.Dir(enc), "dev.env.enc"), data, 0o644)
	if _, err := app.setDefault(tmp, filepath.Join(tmp, "dev.env.enc")); err != nil {
		t.Fatal(err)
	}
	if fd := app.folderDefault(other); fd.Marked != "dev.env.enc" || fd.File == nil || fd.File.Name != "dev.env.enc" {
		t.Fatalf("padrão na outra pasta = %+v", fd)
	}
	if _, err := app.removeProjectFolder(other); err != nil {
		t.Fatal(err)
	}
	if app.regFind(other).Project != nil {
		t.Fatal("a pasta removida continua no registro")
	}
}

// T107: this machine's section changed outside EnvGuard stops run.
func TestRegistryTamperStopsRun(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24tp00aa11bb22cc\n")
	mustRun(t, app, 0, "init", "--yes")
	reg, _, err := registry.Load(app.VaultPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range reg.Machines {
		m.Folders[filepath.Join(tmp, "outra")] = reg.ByEntry("github.com/voce/loja")
	}
	if err := reg.Save(app.VaultPath); err != nil {
		t.Fatal(err)
	}
	app.regInvalidate()
	captureRun(app)
	mustRun(t, app, 1, "run", "--", "node")
	if out := app.Stdout.(interface{ String() string }).String(); !strings.Contains(out, "alterada fora do EnvGuard") {
		t.Fatalf("sem o erro de registro alterado: %s", out)
	}
	if v := app.homeRegistry(); !v.Tampered {
		t.Fatal("a home não mostra o registro alterado")
	}
}

// Decision 45: projetos.json changed here and in the remote keeps the
// remote's version and discards the local change.
func TestRegistryConflictDiscards(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24cf00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID

	tmpB := t.TempDir()
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", bare)

	// B changes the registry offline (commit, no push)...
	s, _ := appB.regSigner()
	reg, _, _ := appB.loadRegistry()
	reg.Projects[id].Name = "Nome de B"
	reg.Section(s).AddFolder(tmpB, id)
	reg.Sign(s, id)
	_ = reg.Save(appB.VaultPath)
	repoB := appB.vaultRepo(mustDevice(t, appB))
	if err := repoB.Commit("b", []string{registry.File}); err != nil {
		t.Fatal(err)
	}
	// ...while A renames and pushes.
	chdirTemp(t, tmp)
	if _, err := app.renameProject(id, "Nome de A"); err != nil {
		t.Fatal(err)
	}
	res, err := repoB.Sync(context.Background())
	if err != nil || !res.RegistryDropped {
		t.Fatalf("sync de B: %+v %v", res, err)
	}
	appB.regInvalidate()
	reg, _, _ = appB.loadRegistry()
	if reg.Projects[id].Name != "Nome de A" {
		t.Fatalf("ficou %q, quer a versão do remote", reg.Projects[id].Name)
	}
	if !errors.Is(ErrRegistryConflict, ErrRegistryConflict) || !strings.Contains(ErrRegistryConflict.Error(), "faça de novo") {
		t.Fatal("mensagem do conflito")
	}
}

// T108: ligacoes.json and padroes.json become the registry after the
// conference screen, and then leave.
func TestRegistryMigration(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24mg00aa11bb22cc\n")
	mustRun(t, app, 0, "init", "--yes")
	// Back to before doc 06 §24: no registry, the old files of this machine.
	_ = os.Remove(registry.Path(app.VaultPath))
	repo := app.vaultRepo(mustDevice(t, app))
	_ = repo.Commit("sem registro", []string{registry.File})
	app.regInvalidate()
	local := filepath.Join(app.VaultPath, "local", "scripts")
	_ = os.MkdirAll(local, 0o700)
	data, _ := os.ReadFile(filepath.Join(app.VaultPath, "github.com", "voce", "loja", ".env.enc"))
	_ = os.WriteFile(filepath.Join(local, ".env.enc"), data, 0o644)
	scripts := t.TempDir()
	_ = (vault.Links{"local/scripts": scripts}).Save(app.linksPath())
	_ = (vault.Defaults{tmp: "dev.env.enc", filepath.Join(tmp, "api"): "prd.env.enc"}).Save(app.defaultsPath())

	v := app.homeRegistry()
	if v.Migrate == nil || len(v.Migrate.Rows) != 2 {
		t.Fatalf("plano: %+v", v.Migrate)
	}
	var loja homepageRow
	for _, r := range v.Migrate.Rows {
		if r.Entry == "github.com/voce/loja" {
			loja = homepageRow{r.Folders, r.Defaults}
		}
	}
	if len(loja.defaults) != 2 {
		t.Fatalf("dois padrões diferentes deveriam pedir escolha: %+v", loja)
	}
	if _, err := app.migrate(map[string]string{"github.com/voce/loja": "dev.env.enc"}); err != nil {
		t.Fatal(err)
	}
	if lk := app.regFind(scripts); lk.Project == nil || lk.Project.Entry != "local/scripts" {
		t.Fatalf("ligação não migrou: %+v", lk)
	}
	if lk := app.regFind(tmp); lk.Project == nil || lk.Project.Default != "dev.env.enc" {
		t.Fatalf("padrão não migrou: %+v", lk)
	}
	if len(app.legacyFiles()) != 0 {
		t.Fatal("ligacoes.json e padroes.json ficaram")
	}
	if app.homeRegistry().Migrate != nil {
		t.Fatal("a migração continua pendente")
	}
}

type homepageRow struct {
	folders, defaults []string
}

// Juntar com outro projeto: the files move inside the vault, the folders follow.
func TestRegistryJoin(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24jn00aa11bb22cc\n")
	mustRun(t, app, 0, "init", "--yes")
	into := app.regFind(tmp).ID
	other := t.TempDir()
	gitT(t, other, "init", "-q")
	_ = os.WriteFile(filepath.Join(other, "dev.env"), []byte("B=EGCAN-24jn00aa11bb22dd\n"), 0o600)
	chdirTemp(t, other)
	app.Getwd = func() (string, error) { return other, nil }
	mustRun(t, app, 0, "init", "--yes", "--nome", "loja-wsl", "dev.env")
	from := app.regFind(other).ID
	if from == "" || from == into {
		t.Fatal("segundo projeto")
	}
	msg, err := app.joinProjects(into, from)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "loja-wsl foi juntado a loja (1 arquivo).") {
		t.Fatalf("mensagem de juntar: %q", msg)
	}
	if _, err := os.Stat(filepath.Join(app.VaultPath, "github.com", "voce", "loja", "dev.env.enc")); err != nil {
		t.Fatal("o arquivo não foi para o projeto")
	}
	if lk := app.regFind(other); lk.ID != into {
		t.Fatalf("a pasta não seguiu o projeto: %+v", lk)
	}
	if n := len(app.homeRegistry().Projects); n != 1 {
		t.Fatalf("%d projetos depois de juntar", n)
	}
}

// On macOS the temporary folder is behind a link (/var → /private/var): a
// folder that does not exist yet still resolves through its parent.
func TestRealPathMissingFolder(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "atalho")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("sem links")
	}
	r, _ := filepath.EvalSymlinks(real)
	if got := realPath(filepath.Join(link, "api", "v2")); got != filepath.Join(r, "api", "v2") {
		t.Fatalf("realPath = %s", got)
	}
}

// Ligar a um projeto by name (doc 06 §24): into the project's folder here, or
// straight into its vault folder when this computer has none.
func TestOrganizeLinkByProject(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24ol00aa11bb22cc\n")
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID
	rel, _, err := app.uploadStore("hml.env", []byte("A=EGCAN-24ol00aa11bb22dd\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.organizeLink(rel, id, "", "", homepage.FilePlace{Tag: "hml"}, false); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(app.VaultPath, "github.com", "voce", "loja")
	if _, err := os.Stat(filepath.Join(entry, "hml.env.enc")); err != nil {
		t.Fatal("não foi para o projeto")
	}
	if _, err := app.removeProjectFolder(tmp); err != nil {
		t.Fatal(err)
	}
	rel, _, _ = app.uploadStore("prd.env", []byte("A=EGCAN-24ol00aa11bb22ee\n"))
	if _, err := app.organizeLink(rel, id, "", "", homepage.FilePlace{Tag: "hml"}, false); err == nil || !strings.Contains(err.Error(), "já é de hml.env.enc") {
		t.Fatalf("tag repetida sem pasta aqui: %v", err)
	}
	if _, err := app.organizeLink(rel, id, "", "", homepage.FilePlace{Tag: "prd"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(entry, "prd.env.enc")); err != nil {
		t.Fatal("sem pasta aqui, não foi para o cofre do projeto")
	}
	if _, err := app.organizeLink(rel, "ffffffffffffffff", "", "", homepage.FilePlace{}, false); err == nil {
		t.Fatal("projeto inexistente aceito")
	}
}

// T111: in the home, saving answers without waiting for the remote; the
// sending comes after, and writes in a row become one sending.
func TestHomeSendsInBackground(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24bg00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID
	remoteHead := func() string { return gitT(t, bare, "rev-parse", vault.Branch) }
	before := remoteHead()

	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	app.send.hold.Lock() // the worker is busy: saving does not wait for it
	start := time.Now()
	if _, err := app.renameProject(id, "Loja nova"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.renameProject(id, "Loja de novo"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 3*time.Second { // folga para o Windows do CI
		t.Fatalf("salvar esperou o repositório: %v", took)
	}
	if remoteHead() != before {
		t.Fatal("enviou antes de responder")
	}
	app.send.hold.Unlock()
	if !app.send.wait(30 * time.Second) {
		t.Fatal("o envio não terminou")
	}
	if remoteHead() == before {
		t.Fatal("o envio em segundo plano não aconteceu")
	}
	// One round for both: one commit, sent at once (doc 06 §25.8).
	if log := gitT(t, bare, "log", "--format=%s", before+".."+vault.Branch); len(strings.Split(log, "\n")) != 1 {
		t.Fatalf("commits enviados: %q, quer um só com as duas gravações", log)
	}
	if reg, _, _ := app.loadRegistry(); reg.Projects[id].Name != "Loja de novo" {
		t.Fatalf("nome no cofre: %q", reg.Projects[id].Name)
	}
	if msg := app.send.takeAlert(); msg != "" {
		t.Fatalf("alerta sem conflito: %s", msg)
	}
}

// T112: a registry conflict found by the background sending discards this
// side's change and leaves the alert for the next page.
func TestHomeSendConflictAlert(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24ba00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID

	tmpB := t.TempDir()
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", bare)
	if _, err := appB.renameProject(id, "Nome de B"); err != nil { // B sends first
		t.Fatal(err)
	}

	chdirTemp(t, tmp)
	app.send = newGitQueue(app)
	app.send.interval = 10 * time.Millisecond
	defer app.send.close(30 * time.Second)
	if _, err := app.renameProject(id, "Nome de A"); err != nil {
		t.Fatal(err)
	}
	app.send.wait(30 * time.Second)
	if msg := app.send.takeAlert(); !strings.Contains(msg, "faça de novo") {
		t.Fatalf("alerta: %q", msg)
	}
	if app.send.takeAlert() != "" {
		t.Fatal("o alerta aparece uma vez só")
	}
	reg, _, _ := app.loadRegistry()
	if reg.Projects[id].Name != "Nome de B" {
		t.Fatalf("ficou %q, quer a versão do remote", reg.Projects[id].Name)
	}
}

// Achado 2 das telas da v0.5.0-rc.11: a second computer configured with the
// vault of the first, on a version with the registry, is not offered the
// migration ("Seus projetos no novo formato"): nothing there is old.
func TestRegistryNoMigrationOnSecondComputer(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-24sc00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")

	tmpB := t.TempDir()
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", bare)
	appB.regInvalidate()
	v := appB.homeRegistry()
	if len(v.Projects) != 1 {
		t.Fatalf("projetos no segundo computador: %+v", v.Projects)
	}
	if v.Migrate != nil {
		t.Fatalf("migração oferecida no segundo computador: %+v", v.Migrate)
	}

	// A vault project that is not in the registry (made before it) still
	// asks for the conference.
	_ = os.MkdirAll(filepath.Join(appB.VaultPath, "local", "antigo"), 0o700)
	data, _ := os.ReadFile(filepath.Join(appB.VaultPath, "github.com", "voce", "loja", ".env.enc"))
	_ = os.WriteFile(filepath.Join(appB.VaultPath, "local", "antigo", ".env.enc"), data, 0o644)
	appB.regInvalidate()
	if v := appB.homeRegistry(); v.Migrate == nil {
		t.Fatal("projeto fora do registro deveria pedir a conferência")
	}
}
