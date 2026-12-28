package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Achado 8 da bateria de QA: uma opção desconhecida responde em português,
// com a ajuda do comando, sem a mensagem do Go nem as opções internas.
func TestUnknownFlagInPortuguese(t *testing.T) {
	tmp := t.TempDir()
	for _, args := range [][]string{
		{"app", "--xyz"},
		{"run", "--xyz", "--", "true"},
		{"log", "--tail", "3"},
	} {
		app, out, _ := newTestApp(t, tmp)
		mustRun(t, app, 2, args...)
		got := out.String()
		bad := strings.TrimLeft(args[1], "-")
		if !strings.Contains(got, "erro: opção desconhecida: --"+bad) {
			t.Errorf("%v: sem o erro em português:\n%s", args, got)
		}
		for _, no := range []string{"flag provided", "Usage of", "(default", "-janela", "uso interno"} {
			if strings.Contains(got, no) {
				t.Errorf("%v: a saída tem %q:\n%s", args, no, got)
			}
		}
		if !strings.Contains(got, "Uso:") {
			t.Errorf("%v: sem a ajuda do comando:\n%s", args, got)
		}
	}
}

func TestFlagErrorTexts(t *testing.T) {
	for _, c := range []struct{ msg, want string }{
		{"flag needs an argument: -f", "a opção -f precisa de um valor"},
		{`invalid value "x" for flag -n: parse error`, "valor inválido para -n: x"},
		{`invalid boolean value "x" for -yes: parse error`, "valor inválido para --yes: x"},
	} {
		if got := flagError(errString(c.msg), []string{"--yes=x", "-n", "x", "-f"}); got != c.want {
			t.Errorf("flagError(%q) = %q, want %q", c.msg, got, c.want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// Achado 21: --version e -v são sinônimos de version.
func TestVersionFlag(t *testing.T) {
	for _, arg := range []string{"version", "--version", "-v"} {
		app, out, _ := newTestApp(t, t.TempDir())
		mustRun(t, app, 0, arg)
		if !strings.Contains(out.String(), "EnvGuard versão") {
			t.Errorf("%s: %q", arg, out.String())
		}
	}
}

// Achados 6 e 7: a ajuda de home, init e setup descreve o comportamento de hoje.
func TestHelpDescribesToday(t *testing.T) {
	for cmd, want := range map[string][]string{
		"app":   {"--fechar", "home.log", "envguardw.exe", "fecha quando você fecha a janela"},
		"init":  {"Proteger um projeto", "saem numa próxima versão"},
		"setup": {"saem numa próxima versão"},
	} {
		app, out, _ := newTestApp(t, t.TempDir())
		mustRun(t, app, 0, "help", cmd)
		for _, w := range want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("help %s sem %q", cmd, w)
			}
		}
		for _, no := range []string{"recipients", "Abrir no editor", "Baixar zip", "Ctrl+C", "Remover .env?"} {
			if strings.Contains(out.String(), no) {
				t.Errorf("help %s ainda tem %q", cmd, no)
			}
		}
	}
}

// Achado 11: um comando que não existe é avisado antes de pedir aprovação.
func TestRunMissingCommandBeforeApproval(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_CMD")
	app.Releaser = func(keystore.Config) release.Releaser {
		t.Fatal("pediu aprovação para um comando que não existe")
		return nil
	}
	out.Reset()
	mustRun(t, app, 127, "run", "--", "comando-que-nao-existe-envguard")
	if !strings.Contains(out.String(), "erro: comando não encontrado: comando-que-nao-existe-envguard") {
		t.Fatalf("saída: %q", out.String())
	}
}

// Achado 16: o negado no terminal segue o padrão "erro: …".
func TestDeniedLine(t *testing.T) {
	for reason, want := range map[string]string{
		"negado pelo usuário": "erro: pedido negado.",
		"negado":              "erro: pedido negado.",
		"código do app autenticador incorreto (3 tentativas)": "erro: pedido negado: código do app autenticador incorreto (3 tentativas).",
	} {
		if got := deniedLine(reason); got != want {
			t.Errorf("deniedLine(%q) = %q, want %q", reason, got, want)
		}
	}
}

// Achado 19: run numa subpasta do projeto (src/, sem arquivos próprios)
// usa os arquivos da pasta do projeto, com e sem tag.
func TestRunFromSubfolder(t *testing.T) {
	canary := "EGCAN-sub00aa11bb22cc"
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET="+canary+"\n")
	mustRun(t, app, 0, "init", "--yes")
	src := filepath.Join(tmp, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	chdirTemp(t, src)
	app.Getwd = func() (string, error) { return src, nil }
	_, env := captureRun(app)
	mustRun(t, app, 0, "run", "--", "node")
	if !envContains(*env, "SECRET", canary) {
		t.Fatal("a subpasta não usou o arquivo do projeto")
	}
}

// Achado 0: a home separada do terminal começa dizendo que está na janela;
// se a janela não aparece, o acompanhamento volta ao tempo de hoje.
func TestAssumedWindowFallsBack(t *testing.T) {
	start := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	f := &fakeWatch{t: start, window: []bool{false}}
	w := f.watch()
	w.assumed = true
	var got []bool
	var when []time.Time
	w.expire = func(t time.Time, in bool) { got = append(got, in); when = append(when, t) }
	if w.run(nil) != watchTimeout || len(got) != 1 || got[0] || !when[0].Equal(start.Add(defaultHomeTimeout)) {
		t.Fatalf("janela que não abriu: %v %v", got, when)
	}
}

// Achados 12 e 115: envguard init com a janela também devolve o terminal,
// abrindo a home separada direto em "Proteger um projeto".
func TestInitDetachedOpensProtect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Windows, o envguardw.exe abre a home sem terminal")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	app.Getwd = func() (string, error) { return tmp, nil }
	// A folder with something to protect: an empty one stays in the
	// terminal (doc 06 §30.13).
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte("PORTA=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.HomePort = freeHomePort(t)
	oldFind, oldSpawn := findAppWindow, spawnHome
	t.Cleanup(func() { findAppWindow, spawnHome = oldFind, oldSpawn })
	findAppWindow = func() (appwindow.Browser, bool) {
		return appwindow.Browser{Name: "Chrome", Path: "/usr/bin/google-chrome"}, true
	}
	var gotArgs []string
	spawnHome = func(exe string, args []string) error { gotArgs = args; return nil }
	out.Reset()
	if code := app.Main([]string{"init"}); code != 0 {
		t.Fatalf("código %d: %s", code, out.String())
	}
	want := "app --janela --inicio " + homepage.ProtectStart(tmp)
	if strings.Join(gotArgs, " ") != want {
		t.Fatalf("argumentos: %q, want %q", gotArgs, want)
	}
	if s := out.String(); strings.Contains(s, "navegador") || strings.Contains(s, "30m0s") || strings.Contains(s, "outro terminal") {
		t.Fatalf("mensagem: %q", s)
	}
}

// Achado 17: o log mostra tipos em português e o vault aponta para a home.
func TestLogAndVaultTexts(t *testing.T) {
	ev := audit.Event{Type: "projects", Time: time.Now(), Fields: map[string]any{"action": "add_folder", "folder": "/home/ana/loja"}}
	if got := formatAuditEvent(ev, shortField); !strings.Contains(got, "projetos: pasta incluída: /home/ana/loja") {
		t.Errorf("projects: %q", got)
	}
	if got := formatAuditEvent(audit.Event{Type: "recovery_created", Time: time.Now()}, shortField); !strings.Contains(got, "recuperação criada: chave de recuperação nova") || strings.Contains(got, "recovery_created") {
		t.Errorf("recovery_created: %q", got)
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	if err := os.MkdirAll(filepath.Join(app.VaultPath, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	app.Main([]string{"vault"})
	if s := out.String(); strings.Contains(s, "vault remote") || strings.Contains(s, "Remote:") {
		t.Errorf("vault: %q", s)
	}
}

// Achado 60: exportar pelo editor um arquivo do cofre mostra o projeto, não
// a pasta do cofre, e o arquivo baixado leva o nome do projeto.
func TestExportVaultFileNamesProject(t *testing.T) {
	app, tmp := vaultProject(t, "", "SECRET=EGCAN-exp00aa11bb22\n")
	mustRun(t, app, 0, "init", "--yes", "--nome", "loja-api")
	file := filepath.Join(app.VaultPath, "local", "loja-api", ".env.enc")
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	var got request.Request
	app.ExportReleaser = func(_ keystore.Config, _ release.Continuation) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, r *request.Request) (*release.Grant, error) {
			got = *r
			return nil, release.ErrDenied
		}}
	}
	_, _ = app.exportFiles(context.Background(), opExport, []string{file}, originEditor)
	if got.Project != "loja-api" || got.Vault != "local/loja-api/.env.enc" || !samePath(got.ProjectRoot, tmp) {
		t.Fatalf("pedido: projeto=%q cofre=%q pasta=%q", got.Project, got.Vault, got.ProjectRoot)
	}
	// Novo 28 (terceira rodada): the request says it came from the editor,
	// and its folder is the project's, not the home's.
	if len(got.Origin) == 0 || got.Origin[0] != "editor do EnvGuard" || !samePath(got.Cwd, tmp) {
		t.Fatalf("origem %q, diretório %q", got.Origin, got.Cwd)
	}
	if zp := app.zipPath(file); zp != "loja-api/.env" {
		t.Fatalf("zipPath = %q", zp)
	}
	if zp := app.zipPath(filepath.Join(app.VaultPath, "github.com", "voce", "api", "web", ".env.enc")); zp != "api/web/.env" {
		t.Fatalf("zipPath remoto = %q", zp)
	}
}

// Achado 74: com "Tirar também o acesso", a desinstalação é aprovada antes;
// negada, o acesso deste computador fica como estava.
func TestUninstallApprovedBeforeRevoke(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-74un00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	other, _ := age.GenerateX25519Identity()
	mustRun(t, app, 0, "recipients", "add", other.Recipient().String(), "--cofre")
	dev := app.loadDeviceQuiet()
	dev.Config.VaultRemote = filepath.Join(t.TempDir(), "remoto.git")
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	var ops []string
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, r *request.Request) (*release.Grant, error) {
			ops = append(ops, r.Op)
			return nil, &release.DenyError{Reason: "negado pelo usuário"}
		}}
	}
	u := newHomeUninstall(app)
	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	u.exe = func() (string, error) { return bin, nil }
	u.run(nil, true, true, true)
	if len(ops) != 1 || ops[0] != "uninstall" {
		t.Fatalf("aprovações pedidas: %v", ops)
	}
	enc := filepath.Join(app.VaultPath, "github.com", "voce", "api", ".env.enc")
	if !hasRecipient(enc, dev.Recipient()) || !fileExists(bin) || u.finished() != "" {
		t.Fatal("negada a desinstalação, mexeu no acesso ou removeu")
	}
}

// Achado 88: Desinstalar → tudo também leva o home.log e a chave do
// home --fechar.
func TestUninstallRemovesHomeFiles(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	app.AuditPath = filepath.Join(tmp, "estado", "audit.jsonl")
	_ = os.MkdirAll(filepath.Dir(app.AuditPath), 0o700)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	approveAll(app)
	app.HomePort = 47990
	logf := filepath.Join(tmp, "estado", "home.log")
	ctl := app.controlFile(instance.ControlPort(app.homePort()))
	for _, p := range []string{logf, logf + ".old", ctl} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u := newHomeUninstall(app)
	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	u.exe = func() (string, error) { return bin, nil }
	u.run(nil, true, false, true)
	for _, p := range []string{logf, logf + ".old", ctl, filepath.Join(tmp, "estado")} {
		if fileExists(p) {
			t.Errorf("ficou %s", p)
		}
	}
	if strings.Contains(u.finished(), "terminal") {
		t.Errorf("mensagem final: %q", u.finished())
	}
}

// Achados 77 e 78: Dar acesso a uma chave que já tem acesso, ou à chave de
// recuperação, é recusado sem gravar nada; Tirar acesso de uma chave sem
// acesso, ou da de recuperação, também.
func TestGrantRevokeRefusals(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-77gr00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	rec, _ := age.GenerateX25519Identity()
	other, _ := age.GenerateX25519Identity()
	dev := app.loadDeviceQuiet()
	dev.Config.RecoveryRecipient = rec.Recipient().String()
	dev.Config.RecoveryTrusted = dev.Config.RecoveryRecipient
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	calls := 0
	app.Releaser = countingReleaser(&calls, nil)
	h := &homeVault{a: app}
	names := filepath.Join(app.VaultPath, "computadores.json")

	if _, err := h.grant(nil, rec.Recipient().String(), "recuperação"); err == nil || !strings.Contains(err.Error(), "Criar outra chave de recuperação") {
		t.Errorf("dar acesso à recuperação: %v", err)
	}
	if _, err := h.revoke(nil, rec.Recipient().String()); err == nil || !strings.Contains(err.Error(), "Criar outra chave de recuperação") {
		t.Errorf("tirar acesso da recuperação: %v", err)
	}
	if _, err := h.revoke(nil, other.Recipient().String()); err == nil || !strings.Contains(err.Error(), "não tem acesso") {
		t.Errorf("tirar acesso de chave sem acesso: %v", err)
	}
	// Dar acesso de verdade, depois de novo à mesma chave.
	if err := h.checkKey(other.Recipient().String()); err != nil {
		t.Fatal(err)
	}
	if code := app.cmdRecipients([]string{"add", other.Recipient().String(), "--cofre"}); code != 0 {
		t.Fatal("dar acesso falhou")
	}
	before := calls
	was, _ := os.ReadFile(names)
	if _, err := h.grant(nil, other.Recipient().String(), "notebook"); err == nil || !strings.Contains(err.Error(), "já tem acesso") {
		t.Errorf("dar acesso de novo: %v", err)
	}
	if now, _ := os.ReadFile(names); calls != before || string(now) != string(was) {
		t.Errorf("gravou ou pediu aprovação: %d aprovações", calls-before)
	}
}

// Achado 83: erros do git chegam em português, sem o texto do git.
func TestPlainGitError(t *testing.T) {
	for in, want := range map[string]string{
		"não foi possível acessar /home/ana/nada.git: fatal: '/home/ana/nada.git' does not appear to be a git repository":                                           "não é de um repositório git",
		"não foi possível acessar https://exemplo.invalid/x.git: fatal: unable to access 'https://exemplo.invalid/x.git/': Could not resolve host: exemplo.invalid": "sem conexão",
		"não foi possível acessar ext::sh: fatal: transport 'ext' not allowed":                                                                                      "não é aceito",
		"git push: git@github.com: Permission denied (publickey).":                                                                                                  "chave SSH",
	} {
		got := plainGitError(errString(in)).Error()
		if !strings.Contains(got, want) || strings.Contains(got, "fatal") {
			t.Errorf("%q → %q", in, got)
		}
	}
	if got := plainGitError(errString("outra coisa")).Error(); got != "outra coisa" {
		t.Errorf("desconhecido mudou: %q", got)
	}
}
