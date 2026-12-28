package cli

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// T175 (doc 06 §30.13): comando desconhecido diz só a frase e onde achar a
// ajuda, com código 2, sem imprimir a ajuda inteira.
func TestT175UnknownCommandIsShort(t *testing.T) {
	for _, args := range [][]string{{"nao-existe"}, {"help", "nao-existe"}} {
		a, out, errb := helpApp()
		if code := a.Main(args); code != 2 {
			t.Fatalf("%v: código %d, esperado 2", args, code)
		}
		got := errb.String()
		if !strings.Contains(got, "erro: comando desconhecido: nao-existe") || !strings.Contains(got, "Ajuda: envguard help") {
			t.Fatalf("%v: %q", args, got)
		}
		if strings.Count(strings.TrimSpace(got), "\n") != 1 || out.Len() != 0 {
			t.Fatalf("%v: imprimiu mais que duas linhas: %q / %q", args, got, out.String())
		}
	}
}

// T175 (doc 06 §30.13): init com qualquer erro do plano diz a frase no
// terminal, sai com 1 e não abre a home; um projeto só com arquivos de tag
// conta como protegido e o exemplo usa a tag real.
func TestT175InitPlanErrorsStayInTerminal(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET=EGCAN-t175-aa11\n")
	if err := os.Rename(filepath.Join(tmp, ".env"), filepath.Join(tmp, "prd.env")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--yes", "prd.env")
	app.OpenBrowser = func(u string) error { t.Errorf("abriu a home: %s", u); return nil }
	app.homeAfterSetup = func() int { t.Error("abriu a home"); return 0 }
	app.Getwd = func() (string, error) { return tmp, nil }
	out := outOf(app)
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "erro: este projeto já está protegido (prd). Para usar: envguard run prd -- <comando>") {
		t.Fatalf("só tag: %q", s)
	}
	// The home's modal says the same, as a sentence.
	if _, err := app.protectPlan(tmp); err == nil || !strings.HasPrefix(err.Error(), "Este projeto já está protegido (prd)") {
		t.Fatalf("plano: %v", err)
	}

	// A .env that is not a .env: the sentence, code 1, no home.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, ".env"), []byte("isto não é um env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Getwd = func() (string, error) { return bad, nil }
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "erro: o .env desta pasta não pôde ser lido como .env") {
		t.Fatalf(".env ilegível: %q", s)
	}
	// Nothing to protect: the sentence, code 1, no home.
	empty := t.TempDir()
	app.Getwd = func() (string, error) { return empty, nil }
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "erro: não há .env nem .env.example nesta pasta") {
		t.Fatalf("pasta vazia: %q", s)
	}
}

// T170 (doc 06 §30.8): run fora de um projeto diz onde está o problema: na
// pasta pessoal, a da pasta pessoal; com .env sem proteção, a de proteger (sem
// ler o .env); só com o modelo, cita o modelo; o resto, a mensagem de hoje.
func TestT170RunOutsideProject(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	app.Exec = func(argv, env []string) (int, error) { t.Error("rodou o comando"); return 0, nil }
	run := func(dir string) string {
		t.Helper()
		app.Getwd = func() (string, error) { return dir, nil }
		out.Reset()
		mustRun(t, app, 1, "run", "--", "node", "app.js")
		return out.String()
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if s := run(home); !strings.Contains(s, "erro: esta é a sua pasta pessoal, não a pasta de um projeto. Entre na pasta do projeto: cd <pasta> && envguard run -- <comando>") {
		t.Fatalf("pasta pessoal: %q", s)
	}
	if s := run(string(filepath.Separator)); !strings.Contains(s, "raiz do sistema, não a pasta de um projeto") {
		t.Fatalf("raiz: %q", s)
	}

	plain := t.TempDir()
	// Unreadable: the message comes from the file existing, never from its
	// contents (G3).
	if err := os.WriteFile(filepath.Join(plain, ".env"), []byte("PORTA=3000\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if s := run(plain); !strings.Contains(s, "erro: o .env desta pasta ainda não está protegido. Proteja com envguard init (abre o EnvGuard em Proteger) e rode de novo.") {
		t.Fatalf(".env: %q", s)
	}

	tpl := t.TempDir()
	if err := os.WriteFile(filepath.Join(tpl, ".env.example"), []byte("PORTA=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := run(tpl); !strings.Contains(s, "só tem o modelo .env.example") || !strings.Contains(s, "envguard init") {
		t.Fatalf("modelo: %q", s)
	}

	// An empty folder: the advice says to create the .env first, because
	// init there finds nothing to protect (achado do teste da rc.14).
	if s := run(t.TempDir()); !strings.Contains(s, ".env.enc não existe nesta pasta. Para proteger o projeto, crie o .env com as variáveis e rode envguard init") {
		t.Fatalf("resto: %q", s)
	}
	if s := run("/"); !strings.Contains(s, "erro: esta é a raiz do sistema, não a pasta de um projeto.") {
		t.Fatalf("raiz: %q", s)
	}
}

// T173 (doc 06 §30.11): com o setup aberto, run, edit e init pedem a página
// de novo e saem com 1, com a frase do setup; os outros comandos mantêm a
// mensagem de computador não configurado.
func TestT173SetupOpenReopens(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	app.Getwd = func() (string, error) { return tmp, nil }
	app.Exec = func(argv, env []string) (int, error) { t.Error("rodou o comando"); return 0, nil }
	port := freeHomePort(t)
	app.HomePort = port
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Skip(err)
	}
	reopened := 0
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/abrir" || r.Header.Get("X-EnvGuard") != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		reopened++
		fmt.Fprint(w, "envguard-home\n"+install.Current().ID)
	})}
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()

	for _, args := range [][]string{{"run", "--", "node", "app.js"}, {"edit"}, {"init"}} {
		out.Reset()
		before := reopened
		mustRun(t, app, 1, args...)
		if s := out.String(); !strings.Contains(s, "EnvGuard: a configuração deste computador está aberta; abri a página de novo. Conclua lá e rode o comando outra vez.") || strings.Contains(s, "ainda não foi configurado") {
			t.Fatalf("%v: %q", args, s)
		}
		if reopened != before+1 {
			t.Fatalf("%v: não pediu a página de novo", args)
		}
	}
	out.Reset()
	before := reopened
	app.Main([]string{"config"})
	if s := out.String(); strings.Contains(s, "configuração deste computador está aberta") || !strings.Contains(s, "ainda não foi configurado") || reopened != before {
		t.Fatalf("outro comando: %q", s)
	}

	// Without the setup open, the message of today.
	srv.Close()
	out.Reset()
	mustRun(t, app, 1, "run", "--", "node", "app.js")
	if s := out.String(); !strings.Contains(s, "ainda não foi configurado") {
		t.Fatalf("sem setup aberto: %q", s)
	}
}

// T169 (doc 06 §30.7): depois de Proteger, a caixa traz o nome do projeto, o
// comando com a pasta e sem tag (o arquivo padrão), e os avisos em linhas;
// nenhuma mensagem mostra local/…; o init no terminal usa a tag real.
func TestT169AfterProtectRealCommand(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	proj := filepath.Join(t.TempDir(), "loja-api")
	_ = os.MkdirAll(proj, 0o755)
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("API_KEY=EGCAN-t169-aa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(proj, "package.json"), []byte("{}"), 0o644)
	plan, err := app.protectPlan(proj)
	if err != nil || !strings.Contains(plan.Hint, "use envguard run -- antes do comando") {
		t.Fatalf("dica: %+v %v", plan, err)
	}
	msg, err := app.protect(proj)
	if err != nil {
		t.Fatal(err)
	}
	box, ok := parseBox(msg)
	if !ok || box.Name != "loja-api" || box.Command != "cd "+homepage.ShellDir(proj)+" && envguard run -- <comando>" {
		t.Fatalf("caixa: %q", msg)
	}
	if len(box.Notes) < 2 || !strings.Contains(strings.Join(box.Notes, "\n"), "O cofre ainda não tem cópia fora deste computador.") || strings.Contains(msg, "local/") || strings.Contains(msg, "Próximo passo") {
		t.Fatalf("avisos: %q", box.Notes)
	}
	// The note starts with the project's name as written (achado 5 das telas
	// da v0.5.0-rc.11: "Loja-api · .env.enc no cofre").
	if !strings.HasPrefix(box.Notes[0], "loja-api · .env.enc no cofre") {
		t.Fatalf("primeiro aviso: %q", box.Notes[0])
	}

	// init of a file with a tag: the terminal's example uses it.
	other := filepath.Join(t.TempDir(), "pagamentos")
	_ = os.MkdirAll(other, 0o755)
	if err := os.WriteFile(filepath.Join(other, "prd.env"), []byte("API_KEY=EGCAN-t169-bb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Getwd = func() (string, error) { return other, nil }
	out.Reset()
	mustRun(t, app, 0, "init", "--yes", "prd.env")
	if s := out.String(); !strings.Contains(s, "Próximo passo: rode com envguard run prd -- <comando>") || strings.Contains(s, "local/") {
		t.Fatalf("init com tag: %q", s)
	}
	if got := app.runExample(other, "prd.env.enc", "prd"); got != "envguard run prd -- <comando>" {
		t.Fatalf("exemplo: %q", got)
	}
}

func parseBox(msg string) (homepage.ProtectedBox, bool) {
	rest, ok := strings.CutPrefix(msg, "\x1eenvguard-protegido\n")
	if !ok {
		return homepage.ProtectedBox{}, false
	}
	l := strings.Split(rest, "\n")
	return homepage.ProtectedBox{Name: l[0], Command: l[1], Notes: l[2:]}, len(l) >= 2
}

// T169 (doc 06 §30.7): mover para o cofre e o erro de "o cofre já tem" usam o
// nome do projeto, nunca local/….
func TestT169VaultMessagesUseProjectName(t *testing.T) {
	app, tmp := vaultProject(t, "", "SECRET=EGCAN-t169-cc\n")
	mustRun(t, app, 0, "init", "--yes")
	out := outOf(app)
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte("SECRET=EGCAN-t169-dd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	// A second init: the vault already has the file.
	mustRun(t, app, 1, "init", "--yes")
	if s := out.String(); !strings.Contains(s, "o cofre já tem "+filepath.Base(tmp)+" · .env.enc") || strings.Contains(s, "local/") {
		t.Fatalf("o cofre já tem: %q", s)
	}
	_ = os.Remove(filepath.Join(tmp, ".env"))
}

// T167 (doc 06 §30.5): sem janela de aplicativo, envguard init abre a home em
// segundo plano (home --janela, direto em Proteger) e termina com o horário e
// o --fechar.
func TestT167InitGivesTerminalBackWithBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Windows, pelo envguardw.exe (teste manual)")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	app.Getwd = func() (string, error) { return tmp, nil }
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte("PORTA=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.HomePort = freeHomePort(t)
	now := time.Date(2026, 12, 20, 14, 5, 0, 0, time.Local)
	app.Now = func() time.Time { return now }
	oldFind, oldSpawn, oldDesk := findAppWindow, spawnHome, hasDesktop
	t.Cleanup(func() { findAppWindow, spawnHome, hasDesktop = oldFind, oldSpawn, oldDesk })
	findAppWindow = func() (appwindow.Browser, bool) { return appwindow.Browser{}, false }
	hasDesktop = func() bool { return true }
	var gotArgs []string
	spawnHome = func(exe string, args []string) error { gotArgs = args; return nil }
	out.Reset()
	if code := app.Main([]string{"init"}); code != 0 {
		t.Fatalf("código %d: %s", code, out.String())
	}
	if want := "app --janela --inicio " + homepage.ProtectStart(tmp); strings.Join(gotArgs, " ") != want {
		t.Fatalf("argumentos: %q, want %q", gotArgs, want)
	}
	if s := out.String(); !strings.Contains(s, "EnvGuard: abriu no navegador. Ele fecha sozinho às 14:35, pelo botão Fechar o EnvGuard ou com envguard --fechar.") {
		t.Fatalf("mensagem: %q", s)
	}
}

// T171 (doc 06 §30.9, §33.5): a home só apaga um arquivo comum em Downloads ou
// na pasta pessoal, com o nome da chave, cuja chave pública, derivada da
// chave secreta, é a da recuperação atual; um comentário que bate com a chave
// certa mas outra chave dentro, um link ou um arquivo fora dessas pastas (o
// pendrive) é recusado.
func TestT171RecoveryFileChecks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	downloads := filepath.Join(home, "Downloads")
	_ = os.MkdirAll(downloads, 0o700)

	good := filepath.Join(downloads, "recuperacao-envguard.txt")
	want, err := writeRecoveryFile(good)
	if err != nil {
		t.Fatal(err)
	}
	// Another key whose comment claims to be the current one.
	forged := filepath.Join(home, "recuperacao-envguard-2.txt")
	other, err := writeRecoveryFile(forged)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(forged)
	_ = os.WriteFile(forged, []byte(strings.ReplaceAll(string(data), other, want)), 0o600)
	if recoveryKeyOf(forged, want) {
		t.Fatal("aceitou a chave pelo comentário")
	}
	if err := removeRecoveryFile(forged, want); err == nil {
		t.Fatal("apagou outra chave")
	}
	// A link to the right key.
	link := filepath.Join(home, "recuperacao-envguard-3.txt")
	if err := os.Symlink(good, link); err == nil {
		if err := removeRecoveryFile(link, want); err == nil {
			t.Fatal("apagou por um link")
		}
	}
	// The pendrive: the right key, outside the two folders.
	pendrive := filepath.Join(t.TempDir(), "recuperacao-envguard.txt")
	data, _ = os.ReadFile(good)
	_ = os.WriteFile(pendrive, data, 0o600)
	if err := removeRecoveryFile(pendrive, want); err == nil {
		t.Fatal("apagou fora de Downloads e da pasta pessoal")
	}
	// Another name.
	renamed := filepath.Join(home, "minha-chave.txt")
	_ = os.WriteFile(renamed, data, 0o600)
	if err := removeRecoveryFile(renamed, want); err == nil {
		t.Fatal("apagou um arquivo com outro nome")
	}
	if got := currentRecoveryFile(want); got != good {
		t.Fatalf("chave atual: %q", got)
	}
	if err := removeRecoveryFile(good, want); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{forged, pendrive, renamed} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s sumiu", p)
		}
	}
	if _, err := os.Stat(good); !os.IsNotExist(err) {
		t.Fatal("a chave atual não foi apagada")
	}
}

// T171 (doc 06 §30.9): na home, Abrir a pasta e apagar usam a chave atual que
// a home achou; o Início e a Configuração mostram os botões.
func TestT171HomeRecoveryActions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = os.MkdirAll(filepath.Join(home, "Downloads"), 0o700)
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	dev := mustDevice(t, app)
	key := filepath.Join(home, "Downloads", "recuperacao-envguard.txt")
	if _, err := app.writeRecovery(dev, key); err != nil {
		t.Fatal(err)
	}
	if st := app.homeStatus(); st.RecoveryFile != key {
		t.Fatalf("Início: %q", st.RecoveryFile)
	}
	var opened []string
	old := openFolder
	t.Cleanup(func() { openFolder = old })
	openFolder = func(dir string) error { opened = append(opened, dir); return nil }
	if err := app.recoveryFolderFromHome(); err != nil || len(opened) != 1 || opened[0] != filepath.Dir(key) {
		t.Fatalf("abrir a pasta: %v %v", err, opened)
	}
	msg, err := app.recoveryDeleteFromHome()
	if err != nil || !strings.Contains(msg, "apagada") {
		t.Fatalf("apagar: %q %v", msg, err)
	}
	if _, err := os.Stat(key); !os.IsNotExist(err) {
		t.Fatal("não apagou")
	}
	if st := app.homeStatus(); st.RecoveryFile != "" {
		t.Fatalf("depois de apagar: %q", st.RecoveryFile)
	}
	if _, err := app.recoveryDeleteFromHome(); err == nil {
		t.Fatal("apagar de novo deveria dizer que não há chave")
	}
}

// T166 (doc 06 §30.4), com o App: em "Primeiro computador", um repositório
// vazio vira o endereço do cofre sem aprovação e nada é enviado antes de
// concluir; a home, ao abrir, envia o cofre, já com a chave de recuperação.
// Se o envio falhar, o computador continua configurado, com o envio pendente.
func TestT166SetupConnectsEmptyRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	now := time.Unix(1_800_000_000, 0)
	app.Now = func() time.Time { return now }
	remote := filepath.Join(t.TempDir(), "envguard-cofre.git")
	gitT(t, "", "init", "-q", "--bare", remote)
	refs := func() string { return gitT(t, "", "ls-remote", "--", remote) }

	b := browser{t: t, c: &http.Client{Timeout: 10 * time.Second}}
	var wg sync.WaitGroup
	app.OpenBrowser = func(u string) error {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.post(u, "choose", url.Values{"method": {"totp"}})
			m := totpKeyRE.FindStringSubmatch(b.get(u))
			if m == nil {
				t.Error("chave do app ausente")
				return
			}
			code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
			b.post(u, "totp", url.Values{"code": {code}})
			b.post(u, "vault", url.Values{"cofre": {"novo"}, "novo_url": {remote}})
			if r := refs(); r != "" {
				t.Errorf("enviou antes de concluir: %q", r)
			}
			// The repository goes away before the end: the sending fails.
			_ = os.RemoveAll(remote)
			b.post(u, "recovery", url.Values{"action": {"guardar"}, "lugar": {keySystem().Downloads()}})
			b.post(u, "recovery", url.Values{"action": {"finish"}})
		}()
		return nil
	}
	mustRun(t, app, 0, "setup")
	wg.Wait()
	dev := mustDevice(t, app)
	if dev.Config.VaultRemote != remote || dev.Config.RecoveryRecipient == "" {
		t.Fatalf("dispositivo: remote=%q recovery=%q", dev.Config.VaultRemote, dev.Config.RecoveryRecipient)
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if hasType(events, "requested") || hasType(events, "approved") {
		t.Fatal("pediu aprovação para o primeiro endereço")
	}
	// Configured anyway, with the sending pending (the home shows Tentar de
	// novo).
	if st := app.vaultState(app.vaultRepo(dev)); st.Pending == 0 || st.Remote != remote {
		t.Fatalf("sem envio pendente: %+v (%s)", st, out.String())
	}

	// With the repository back, the home, when it opens, sends the vault.
	gitT(t, "", "init", "-q", "--bare", remote)
	hv := &homeVault{a: app}
	app.send = newGitQueue(app)
	hv.startSync()
	deadline := time.Now().Add(15 * time.Second)
	for !strings.Contains(refs(), "refs/heads/main") {
		if time.Now().After(deadline) {
			t.Fatal("a home não enviou o cofre")
		}
		time.Sleep(100 * time.Millisecond)
	}
	app.send.close(10 * time.Second)
	app.send = nil
}

// T164 (doc 06 §30.2): o Desinstalar tira do ~/.bashrc e do ~/.zshrc só a
// linha do PATH com a marca desta instalação, e só quando não sobra outro
// executável do EnvGuard na pasta; a linha da outra instalação e as do
// usuário ficam.
func TestT164UninstallRemovesOwnPathLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh")
	}
	// HOME first, in a temporary folder: the test writes .bashrc and .zshrc.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	app, _ := vaultProject(t, "", "SECRET=EGCAN-30un00aa11bb22cc\n")
	approveAll(app)
	if h, _ := os.UserHomeDir(); h != home {
		t.Fatalf("HOME fora da pasta temporária: %s", h)
	}
	dir := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(dir, 0o755)
	bin := filepath.Join(dir, "envguard")
	rc := filepath.Join(dir, "envguard-rc")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	_ = os.WriteFile(rc, []byte("binario"), 0o755)
	own := `export PATH="` + dir + `:$PATH" # EnvGuard`
	other := `export PATH="` + dir + `:$PATH" # EnvGuard RC`
	mine := "alias ll='ls -l'\n"
	bashrc := filepath.Join(home, ".bashrc")
	zshrc := filepath.Join(home, ".zshrc")
	_ = os.WriteFile(bashrc, []byte(mine+"\n"+own+"\n"+"\n"+other+"\n"), 0o644)
	_ = os.WriteFile(zshrc, []byte(mine+"\n"+own+"\n"), 0o600)

	uninstall := func() {
		u := newHomeUninstall(app)
		u.exe = func() (string, error) { return bin, nil }
		u.runWith(app, false, false, false)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }

	// envguard-rc is still in the folder: nothing changes.
	uninstall()
	if fileExists(bin) || !strings.Contains(read(bashrc), own) || !strings.Contains(read(zshrc), own) {
		t.Fatalf("com outro executável na pasta, mexeu no PATH: %q", read(bashrc))
	}

	// Without it, only this installation's line goes.
	_ = os.Remove(rc)
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	uninstall()
	if got := read(bashrc); got != mine+"\n"+other+"\n" {
		t.Fatalf(".bashrc: %q", got)
	}
	if got := read(zshrc); got != mine {
		t.Fatalf(".zshrc: %q", got)
	}
	if info, _ := os.Stat(zshrc); info.Mode().Perm() != 0o600 {
		t.Fatalf("permissão do .zshrc mudou: %v", info.Mode())
	}
	// T217 (issue #30): a copy of each file as it was stays next to it,
	// with the same permission, and no temporary file is left.
	if got := read(bashrc + ".envguard-antes"); got != mine+"\n"+own+"\n"+"\n"+other+"\n" {
		t.Fatalf("cópia do .bashrc: %q", got)
	}
	if info, err := os.Stat(zshrc + ".envguard-antes"); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cópia do .zshrc: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "..*.envguard-*")); len(left) != 0 {
		t.Fatalf("arquivo temporário ficou: %v", left)
	}
}

// T217 (issue #30): the shell file is never left cut. When the new content
// cannot be written (a read-only folder), the file stays as it was; the
// first copy is never overwritten by a later change.
func TestT217ReplaceShellFileSafely(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, ".bashrc")
	orig := []byte("export NVM_DIR=\"$HOME/.nvm\"\nalias ll='ls -l'\n")
	_ = os.WriteFile(rc, orig, 0o644)
	if err := replaceFileSafely(rc, orig, []byte("alias ll='ls -l'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replaceFileSafely(rc, []byte("alias ll='ls -l'\n"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(rc + rcBackupSuffix); string(got) != string(orig) {
		t.Fatalf("a primeira cópia foi trocada: %q", got)
	}
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return // read-only folders do not stop root, nor Windows
	}
	_ = os.WriteFile(rc, orig, 0o644)
	_ = os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	if err := replaceFileSafely(rc, orig, []byte("x"), 0o644); err == nil {
		t.Fatal("gravou numa pasta só de leitura")
	}
	if got, _ := os.ReadFile(rc); string(got) != string(orig) {
		t.Fatalf("o arquivo ficou cortado: %q", got)
	}
}

// T167 (doc 06 §30.5): sem janela de aplicativo, com a home já aberta, o
// terminal diz que ela abriu de novo no navegador, não "na janela do
// EnvGuard", que não existe.
func TestT167ReopenSaysBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Windows, pelo envguardw.exe (teste manual)")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	port := freeHomePort(t)
	app.HomePort = port
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Skip(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/abrir" || r.Header.Get("X-EnvGuard") != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, "envguard-home\n"+install.Current().ID)
	})}
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()
	oldFind, oldSpawn := findAppWindow, spawnHome
	t.Cleanup(func() { findAppWindow, spawnHome = oldFind, oldSpawn })
	spawnHome = func(string, []string) error { t.Error("abriu outra home"); return nil }
	findAppWindow = func() (appwindow.Browser, bool) { return appwindow.Browser{}, false }
	out.Reset()
	if code := app.startDetachedHome(nil, ""); code != 0 {
		t.Fatalf("código %d", code)
	}
	if s := out.String(); !strings.Contains(s, "o EnvGuard já estava aberto; abri de novo no navegador.") {
		t.Fatalf("sem janela: %q", s)
	}
	findAppWindow = func() (appwindow.Browser, bool) { return appwindow.Browser{Path: "/usr/bin/navegador"}, true }
	out.Reset()
	_ = app.startDetachedHome(nil, "")
	if s := out.String(); !strings.Contains(s, "abri de novo na janela do EnvGuard.") {
		t.Fatalf("com janela: %q", s)
	}
}
