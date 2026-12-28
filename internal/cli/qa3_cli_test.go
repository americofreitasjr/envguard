package cli

import (
	"bytes"
	"filippo.io/age"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Terceira rodada da bateria de QA (grupo cli).

func outOf(app *App) *bytes.Buffer { return app.Stdout.(*bytes.Buffer) }

// Novo 11: run -f and edit <arquivo> in a subfolder find the file of the
// project folder, as run without -f does.
func TestRunNamedFileFromSubfolder(t *testing.T) {
	canary := "EGCAN-qa3-11aa22bb"
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET="+canary+"\n")
	mustRun(t, app, 0, "init", "--yes")
	deep := filepath.Join(tmp, "src", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	chdirTemp(t, deep)
	app.Getwd = func() (string, error) { return deep, nil }
	approveAll(app)
	_, env := captureRun(app)
	mustRun(t, app, 0, "run", "-f", ".env.enc", "--", "node")
	if !envContains(*env, "SECRET", canary) {
		t.Fatal("run -f na subpasta não usou o arquivo do projeto")
	}

	// Novo 17: a name that is not in the project names the project and its
	// files, never the vault's inner path, and does not suggest init.
	out := outOf(app)
	out.Reset()
	mustRun(t, app, 1, "run", "-f", "nada.enc", "--", "node")
	msg := out.String()
	if !strings.Contains(msg, "nada.enc não existe em loja-api") || !strings.Contains(msg, "os arquivos deste projeto: .env.enc") {
		t.Fatalf("mensagem: %q", msg)
	}
	if strings.Contains(msg, "github.com/") || strings.Contains(msg, "envguard init") {
		t.Fatalf("mensagem com caminho do cofre ou init: %q", msg)
	}
}

// Novo 13: in a subfolder, the approval of run without a tag has the
// "padrão" mark, as in the project folder.
func TestRunFromSubfolderKeepsDefaultMark(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET=EGCAN-qa3-13\n")
	mustRun(t, app, 0, "init", "--yes")
	deep := filepath.Join(tmp, "src")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	chdirTemp(t, deep)
	app.Getwd = func() (string, error) { return deep, nil }
	got, _ := captureRun(app)
	mustRun(t, app, 0, "run", "--", "node")
	if !got.Default {
		t.Fatalf("pedido sem a marca de padrão: %+v", got)
	}
}

// Novo 15: check with an unknown option says so, in lower case, with the help.
func TestCheckUnknownOption(t *testing.T) {
	app, out, _ := newTestApp(t, t.TempDir())
	mustRun(t, app, 2, "check", "--xyz")
	s := out.String()
	if !strings.HasPrefix(s, "erro: opção desconhecida: --xyz") || !strings.Contains(s, "envguard check [arquivos...]") {
		t.Fatalf("saída: %q", s)
	}
	if strings.Contains(s, "ERRO") || strings.Contains(s, "no such file") {
		t.Fatalf("erro cru: %q", s)
	}
}

// Novo 16: run -f without a value, run without "--" and init with an unknown
// option.
func TestOptionErrors(t *testing.T) {
	app, out, _ := newTestApp(t, t.TempDir())
	mustRun(t, app, 2, "run", "-f")
	if s := out.String(); !strings.HasPrefix(s, "erro: a opção -f precisa de um valor") {
		t.Fatalf("run -f: %q", s)
	}
	out.Reset()
	mustRun(t, app, 2, "run", "dev")
	if s := out.String(); !strings.Contains(s, "falta o -- antes do comando") {
		t.Fatalf("run dev: %q", s)
	}
	out.Reset()
	mustRun(t, app, 2, "init", "--xyz")
	if s := out.String(); strings.Contains(s, "aviso:") || !strings.HasPrefix(s, "erro: opção desconhecida: --xyz") {
		t.Fatalf("init --xyz: %q", s)
	}
}

// Novo 14: the terminal help speaks of the EnvGuard window and of the
// project's default, and the commands that are leaving say so.
func TestHelpTexts(t *testing.T) {
	app, out, _ := newTestApp(t, t.TempDir())
	mustRun(t, app, 0, "help")
	if strings.Contains(out.String(), "abre a home no navegador") {
		t.Errorf("ajuda geral: %q", out.String())
	}
	for _, cmd := range []string{"run", "edit"} {
		out.Reset()
		mustRun(t, app, 0, "help", cmd)
		if s := out.String(); strings.Contains(s, "padrão desta pasta") || strings.Contains(s, "aprovação no navegador com") {
			t.Errorf("help %s: %q", cmd, s)
		}
	}
	for cmd, page := range retired {
		out.Reset()
		mustRun(t, app, 0, "help", cmd)
		if s := out.String(); !strings.HasPrefix(s, "Este comando sai do terminal numa próxima versão; use o EnvGuard (envguard) → "+page) {
			t.Errorf("help %s sem aviso de saída: %q", cmd, s)
		}
	}
}

// Novo 17 (log): each event on one line, with the command as the shell
// reads it.
func TestLogCommandLine(t *testing.T) {
	ev := audit.Event{Type: "executed", Time: time.Now(), Fields: map[string]any{
		"argv": []any{"printf", "%s|", "a b", "c'd", "", "x\ny $HOME"},
	}}
	got := formatAuditEvent(ev, shortField)
	if strings.Contains(got, "\n") {
		t.Fatalf("quebra de linha: %q", got)
	}
	want := `printf '%s|' 'a b' 'c'\''d' '' $'x\ny $HOME'`
	if !strings.HasSuffix(got, want) {
		t.Fatalf("linha: %q, queria terminar com %q", got, want)
	}
	ev = audit.Event{Type: "executed", Time: time.Now(), Fields: map[string]any{
		"argv": []any{"sh", "-c", `test -n "$API_KEY" && echo tem`},
	}}
	if got := formatAuditEvent(ev, shortField); !strings.HasSuffix(got, `sh -c 'test -n "$API_KEY" && echo tem'`) {
		t.Fatalf("aspas: %q", got)
	}
	ev = audit.Event{Type: "denied", Time: time.Now(), Fields: map[string]any{"reason": "a\nb"}}
	if got := formatAuditEvent(ev, shortField); strings.Contains(got, "\n") {
		t.Fatalf("motivo em duas linhas: %q", got)
	}
}

// Novo 21: the errors of Proteger are whole sentences; init in a folder
// already protected says so in the terminal, without opening the home.
func TestProtectErrorsAreSentences(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET=EGCAN-qa3-21\n")
	mustRun(t, app, 0, "init", "--yes")
	_, err := app.protectPlan(tmp)
	if err == nil || !strings.HasPrefix(err.Error(), "Este projeto já está protegido") || !strings.HasSuffix(err.Error(), ".") {
		t.Fatalf("erro: %v", err)
	}
	empty := t.TempDir()
	if _, err := app.protectPlan(empty); err == nil || !strings.HasPrefix(err.Error(), "Não há .env") || !strings.HasSuffix(err.Error(), ".") {
		t.Fatalf("erro: %v", err)
	}
	app.Getwd = func() (string, error) { return tmp, nil }
	out := outOf(app)
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "já está protegido") {
		t.Fatalf("init: %q", s)
	}
}

// Novo 3: joining keeps the default of the project that stays and says that
// the absorbed project's default stopped being one.
func TestJoinSaysWhichDefaultStays(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-qa3-03aa\n")
	mustRun(t, app, 0, "init", "--yes")
	into := app.regFind(tmp).ID
	other := t.TempDir()
	gitT(t, other, "init", "-q")
	_ = os.WriteFile(filepath.Join(other, "dev.env"), []byte("B=EGCAN-qa3-03bb\n"), 0o600)
	chdirTemp(t, other)
	app.Getwd = func() (string, error) { return other, nil }
	mustRun(t, app, 0, "init", "--yes", "--nome", "painel", "dev.env")
	from := app.regFind(other).ID
	dev := mustDevice(t, app)
	if err := app.regUpdate(dev, "teste", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		reg.Projects[from].Default = "dev.env.enc"
		return []string{from}, nil
	}); err != nil {
		t.Fatal(err)
	}
	msg, err := app.joinProjects(into, from)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "O ambiente padrão do projeto continua .env.enc; o dev.env.enc de painel deixou de ser o padrão") {
		t.Fatalf("mensagem: %q", msg)
	}
	if lk := app.regFind(tmp); lk.Project == nil || lk.Project.Default != "" {
		t.Fatalf("o padrão do projeto mudou: %+v", lk.Project)
	}
}

// Novo 30: Desinstalar → tudo with "Tirar também o acesso" sends the removal
// to the repository before deleting the vault here. Achado 88: the hooks of
// projects that left the vault are listed and removed too.
func TestUninstallRevokeReachesRepository(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-qa3-30aa\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	other, _ := age.GenerateX25519Identity()
	mustRun(t, app, 0, "recipients", "add", other.Recipient().String(), "--cofre")
	self := mustDevice(t, app).Recipient()
	app.setComputerName(app.vaultRepo(mustDevice(t, app)), self, "Notebook da Ana")

	// A project that only the audit remembers, with EnvGuard's hook.
	gone := t.TempDir()
	gitT(t, gone, "init", "-q")
	app.installHookIfMissing(gone)
	_ = audit.Open(app.AuditPath).Append("init", "", map[string]any{"project": gone})

	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	app.send = newGitQueue(app)
	app.send.interval = 2 * time.Second
	u := newHomeUninstall(app)
	u.exe = func() (string, error) { return bin, nil }
	v := u.view([]string{tmp})
	listed := false
	for _, c := range v.Projects {
		listed = listed || (c.Dir == gone && c.Hook)
	}
	if !listed {
		t.Fatalf("projeto fora do cofre não listado: %+v", v.Projects)
	}
	u.run(nil, true, true, true)
	if fileExists(app.vaultDir()) {
		t.Fatalf("o cofre ficou: %s", u.finished())
	}
	enc := gitT(t, bare, "show", vault.Branch+":github.com/voce/loja/.env.enc")
	if strings.Contains(enc, self) || !strings.Contains(enc, other.Recipient().String()) {
		t.Fatal("a retirada do acesso não chegou ao repositório")
	}
	if names := gitT(t, bare, "show", vault.Branch+":"+computersFile); strings.Contains(names, `"`+self+`"`) || !strings.Contains(names, doorEntry+self) {
		t.Fatalf("computadores.json ainda lista este computador: %s", names)
	}
	if fileExists(hookPathFor(gone)) {
		t.Fatal("o hook do projeto fora do cofre ficou")
	}
}

// Novo 30: without the repository, nothing is removed.
func TestUninstallRevokeNeedsRepository(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-qa3-30bb\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	other, _ := age.GenerateX25519Identity()
	mustRun(t, app, 0, "recipients", "add", other.Recipient().String(), "--cofre")
	if err := os.RemoveAll(bare); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	u := newHomeUninstall(app)
	u.exe = func() (string, error) { return bin, nil }
	u.run(nil, true, true, true)
	if !fileExists(app.vaultDir()) || !fileExists(bin) || u.finished() != "" {
		t.Fatal("removeu sem enviar a retirada do acesso")
	}
	if !strings.Contains(outOf(app).String(), "o repositório do cofre não respondeu") {
		t.Fatalf("sem aviso: %s", outOf(app).String())
	}
}

// Achado 75: a folder searched is walked once and kept for a while, not on
// each visit to the Cofre page.
func TestScanCacheKeepsSearch(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "a", ".git"), 0o700)
	app, _, _ := newTestApp(t, t.TempDir())
	if roots := app.knownRoots([]string{dir}); len(roots) != 1 {
		t.Fatalf("primeira busca: %v", roots)
	}
	_ = os.MkdirAll(filepath.Join(dir, "b", ".git"), 0o700)
	if roots := app.knownRoots([]string{dir}); len(roots) != 1 {
		t.Fatalf("a pasta foi varrida de novo: %v", roots)
	}
	old := scanTTL
	scanTTL = 0
	defer func() { scanTTL = old }()
	if roots := app.knownRoots([]string{dir}); len(roots) != 2 {
		t.Fatalf("depois do prazo: %v", roots)
	}
}

// Novo 21: the lines of a change of access name the project and the file,
// never the vault's folder; after Perdi meu computador the home opens on the
// Cofre page, where the lost computer's access is taken.
func TestAccessLinesAndHomeAfterRecover(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-qa3-21bb\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	other, _ := age.GenerateX25519Identity()
	out := outOf(app)
	out.Reset()
	mustRun(t, app, 0, "recipients", "add", other.Recipient().String(), "--cofre")
	if s := out.String(); strings.Contains(s, app.VaultPath) || !strings.Contains(s, "loja · .env.enc: acesso atualizado (2 chaves com acesso)") {
		t.Fatalf("saída: %q", s)
	}
	if code := app.openHomeAt("/cofre", ""); code != 0 || app.homeStart != "/cofre" {
		t.Fatalf("home depois da recuperação: %d %q", code, app.homeStart)
	}
}

// Novo 34: a file of the vault is named by its project, as in the tables.
func TestVaultLabelNamesProject(t *testing.T) {
	app, tmp := vaultProject(t, "", "SECRET=EGCAN-qa3-34\n")
	mustRun(t, app, 0, "init", "--yes", "--nome", "pagamentos")
	id := app.regFind(tmp).ID
	if _, err := app.renameProject(id, "Pagamentos – çãõ"); err != nil {
		t.Fatal(err)
	}
	if got := app.vaultLabel("local/pagamentos/.env.enc"); got != "Pagamentos – çãõ · .env.enc" {
		t.Fatalf("rótulo: %q", got)
	}
	if got := app.vaultLabel("outro/lugar.enc"); got != "outro/lugar.enc" {
		t.Fatalf("fora de projeto: %q", got)
	}
}
