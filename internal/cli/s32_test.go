//go:build !windows

package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Doc 06 §32 (Cofre e repositório, issue #23).

// With the push of the vault stuck, "Adicionar pasta" with a folder never
// seen (a second clone of a project) and "Usar como padrão" in it answer, both
// in less than 2 s: its git questions go by the local
// lane, not by the round that waits for the network (doc 06 §32.6, decisão
// 72). T188.
func TestHomeLocalQuestionsDoNotWaitForPush(t *testing.T) {
	h := openTestHome(t, 2, true, "push")
	h.settle(t)
	outros, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	novo := filepath.Join(outros, "segundo-clone")
	if err := os.MkdirAll(novo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitT(t, novo, "init", "-q")
	gitT(t, novo, "remote", "add", "origin", "git@github.com:acme/p1.git")

	h.arm() // from now on, the push does not answer
	mark := h.count()
	if _, err := h.app.renameProject(h.ids[0], "Primeiro"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(h.calls()[min(mark, h.count()):], "\n"), " push ") {
		if time.Now().After(deadline) {
			t.Fatalf("o envio não começou: %v", h.calls())
		}
		time.Sleep(20 * time.Millisecond)
	}
	start := time.Now()
	enc := filepath.Join(h.app.vaultDir(), "github.com", "acme", "p1", ".env.enc")
	if code, _ := post(t, h.client, h.url+"/projeto/pasta", url.Values{"csrf": {h.csrf}, "projeto": {h.ids[1]}, "pasta": {novo}}); code != http.StatusOK {
		t.Fatalf("adicionar pasta: %d", code)
	}
	value := novo + "\n" + enc
	code, body := post(t, h.client, h.url+"/padrao", url.Values{"csrf": {h.csrf}, "padrao": {value}})
	took := time.Since(start)
	t.Logf("Adicionar pasta nunca vista e Usar como padrão com o envio parado: %v", took)
	if code != http.StatusOK {
		i := strings.Index(body, `class="err-msg`)
		t.Fatalf("usar como padrão: %d %s", code, body[max(i, 0):min(len(body), max(i, 0)+400)])
	}
	if took > 2*time.Second {
		t.Errorf("usar como padrão esperou o envio: %v", took)
	}
	h.release()
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
}

// The local lane never runs git in the vault's folder and never turns on
// inJob; a question about the vault's folder goes to the git queue; closing
// the queue ends both lanes (doc 06 §32.6). T189.
func TestGitQueueLocalLaneNeverTouchesVault(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-32la00aa11bb22cc\n")
	app.send = newGitQueue(app)
	q := app.send
	other := filepath.Join(t.TempDir(), "outra")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	gitT(t, other, "init", "-q")
	_ = tmp

	// A project folder: the local lane, without inJob, even with the round
	// held.
	q.hold.Lock()
	var inJob bool
	done := make(chan struct{})
	go func() {
		app.localAsk(other, func() { inJob = q.inJob.Load() })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a pergunta local esperou a rodada")
	}
	if inJob {
		t.Fatal("a faixa local ligou o inJob")
	}
	// An action's question (sure) about a project folder goes by the local
	// lane too.
	third := filepath.Join(t.TempDir(), "terceira")
	if err := os.MkdirAll(third, 0o700); err != nil {
		t.Fatal(err)
	}
	gitT(t, third, "init", "-q")
	gitT(t, third, "remote", "add", "origin", "git@github.com:voce/terceira.git")
	got := make(chan string, 1)
	go func() { got <- app.sure().gitSource().Origin(third) }()
	select {
	case o := <-got:
		if o != "git@github.com:voce/terceira.git" {
			t.Fatalf("a ação recebeu %q", o)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a pergunta da ação esperou a rodada")
	}
	q.hold.Unlock()

	// The vault's folder (and one inside it): the git queue, as a job.
	for _, dir := range []string{app.vaultDir(), filepath.Join(app.vaultDir(), "github.com")} {
		if !withinDir(dir, app.vaultDir()) {
			t.Fatalf("%s não foi visto dentro do cofre", dir)
		}
		inJob = false
		app.localAsk(dir, func() { inJob = q.inJob.Load() })
		if !inJob {
			t.Fatalf("a pergunta sobre %s não passou pela fila do git", dir)
		}
	}
	if withinDir(other, app.vaultDir()) || withinDir(app.vaultDir()+"-outro", app.vaultDir()) {
		t.Fatal("pasta de fora vista dentro do cofre")
	}

	// Closing the queue ends the local lane too.
	if !q.close(30 * time.Second) {
		t.Fatal("a fila não fechou")
	}
	select {
	case <-q.localStopped:
	case <-time.After(5 * time.Second):
		t.Fatal("a faixa local continuou depois de fechar a fila")
	}
	// After it, a question is answered in place, never stuck.
	ran := false
	app.localAsk(other, func() { ran = true })
	if !ran {
		t.Fatal("a pergunta depois de fechar não foi respondida")
	}
}

// A page that asks about a project folder the book has no answer for has it
// from the local lane, with the round held (doc 06 §32.6): the folder shows
// on the next page without waiting for the sending. T188.
func TestHomeBookAnswersProjectFolderWithRoundHeld(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-32lb00aa11bb22cc\n")
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	other := filepath.Join(t.TempDir(), "outra")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	gitT(t, other, "init", "-q")
	gitT(t, other, "remote", "add", "origin", "git@github.com:voce/outra.git")
	app.send.hold.Lock()
	defer app.send.hold.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for app.gitSource().Origin(other) != "git@github.com:voce/outra.git" {
		if time.Now().After(deadline) {
			t.Fatal("a pergunta da página sobre a pasta do projeto esperou a rodada")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// With the push in progress, the Cofre says "enviando" and has no "Tentar de
// novo"; after the push, "em dia" (doc 06 §32.2). T184.
func TestHomeVaultShowsSending(t *testing.T) {
	h := openTestHome(t, 1, true, "push")
	h.settle(t)
	h.arm() // from now on, the push does not answer
	mark := h.count()
	if _, err := h.app.renameProject(h.ids[0], "Primeiro"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(h.calls()[min(mark, h.count()):], "\n"), " push ") {
		if time.Now().After(deadline) {
			t.Fatalf("o envio não começou: %v", h.calls())
		}
		time.Sleep(20 * time.Millisecond)
	}
	page := fetchPage(t, h.client, h.url+"/cofre")
	for _, want := range []string{"Enviando ao repositório…", `<span class="tag neutral">enviando</span>`, `data-eg="acompanhar"`} {
		if !strings.Contains(page, want) {
			t.Errorf("com o envio em andamento, o Cofre não mostra %q", want)
		}
	}
	for _, not := range []string{"Tentar de novo", "ainda não enviada", "envio pendente"} {
		if strings.Contains(page, not) {
			t.Errorf("com o envio em andamento, o Cofre mostra %q", not)
		}
	}
	h.release()
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	page = fetchPage(t, h.client, h.url+"/cofre")
	if !strings.Contains(page, `<span class="tag ok">em dia</span>`) || strings.Contains(page, "Enviando ao repositório") {
		t.Error("depois do envio, o Cofre não diz em dia")
	}
}

// A commit made outside the home shows as "conferindo" right after a round,
// then as pending; with a commit waiting in the queue, "enviando" (doc 06
// §32.2). T184.
func TestHomeVaultCheckingAndQueuedCommit(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-32ck00aa11bb22cc\n")
	mustRun(t, app, 0, "init", "--yes")
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, t.TempDir(), "init", "-q", "--bare", bare)
	dev := mustDevice(t, app)
	dev.Config.VaultRemote = bare
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	hv := app.homeVault()
	// A commit made in a terminal: pending in the vault.
	if err := os.WriteFile(filepath.Join(app.vaultDir(), "LEIA-ME.txt"), []byte("fora do EnvGuard\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitT(t, app.vaultDir(), "add", "-A")
	gitT(t, app.vaultDir(), "commit", "-q", "-m", "fora do EnvGuard")
	app.send.add(gitEvent{kind: evRefresh})
	if !app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	v := hv.view(nil, nil)
	if v.Pending == 0 || !v.Checking || v.Sending {
		t.Fatalf("logo depois da rodada: pendentes %d, conferindo %v, enviando %v", v.Pending, v.Checking, v.Sending)
	}
	// Some seconds later, without a new round: pending, not "conferindo".
	s := *app.send.snap.Load()
	s.at = time.Now().Add(-2 * checkingFor)
	app.send.snap.Store(&s)
	if v := hv.view(nil, nil); v.Checking || v.Sending || v.Pending == 0 {
		t.Fatalf("depois: pendentes %d, conferindo %v, enviando %v", v.Pending, v.Checking, v.Sending)
	}
	// A commit waiting in the queue: "enviando".
	app.send.hold.Lock()
	app.send.commit("teste", "LEIA-ME.txt")
	sending := hv.view(nil, nil).Sending
	app.send.hold.Unlock()
	if !sending {
		t.Fatal("com um commit na fila, o Cofre não diz enviando")
	}
}

// After a sending that failed, the commits not sent are pending, never
// "conferindo" (which says they were made outside the home): only commits
// that appeared in a round that did not send are "conferindo" (doc 06
// §32.2). T184.
func TestHomeVaultNotCheckingAfterFailedSend(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-32nf00aa11bb22cc\n")
	mustRun(t, app, 0, "init", "--yes")
	dev := mustDevice(t, app)
	dev.Config.VaultRemote = filepath.Join(t.TempDir(), "nao-existe.git")
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	if err := os.WriteFile(filepath.Join(app.vaultDir(), "LEIA-ME.txt"), []byte("pelo EnvGuard\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.send.commit("teste", "LEIA-ME.txt")
	if !app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	v := app.homeVault().view(nil, nil)
	if v.Pending == 0 || v.Checking || v.Sending {
		t.Fatalf("depois do envio que falhou: pendentes %d, conferindo %v, enviando %v", v.Pending, v.Checking, v.Sending)
	}
	// A refresh right after, with nothing new: still not "conferindo".
	app.send.add(gitEvent{kind: evRefresh})
	if !app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	if v := app.homeVault().view(nil, nil); v.Checking {
		t.Fatal("conferindo sem alteração nova feita fora do EnvGuard")
	}
}

// vaultRemoteApp is a configured computer with a vault holding one project
// (origin git@github.com:acme/loja.git), whose approvals are counted.
func vaultRemoteApp(t *testing.T) (*App, *bytes.Buffer, *int) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	gitT(t, tmp, "init", "-q")
	gitT(t, tmp, "remote", "add", "origin", "git@github.com:acme/loja.git")
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	if err := os.WriteFile(".env", []byte("SECRET=EGCAN-32rm00aa11bb22cc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--yes")
	asked := 0
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(context.Context, *request.Request) (*release.Grant, error) { asked++; return testGrant, nil }}
	}
	return app, out, &asked
}

// bareWith is a bare repository with one branch holding files (name ->
// content), in commits, one per map.
func bareWith(t *testing.T, branch string, commits ...map[string]string) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "repo.git")
	gitT(t, t.TempDir(), "init", "-q", "--bare", bare)
	if len(commits) == 0 {
		return bare
	}
	work := t.TempDir()
	gitT(t, work, "init", "-q", "-b", branch)
	gitT(t, work, "config", "user.email", "t@example.com")
	gitT(t, work, "config", "user.name", "t")
	for i, files := range commits {
		for name, content := range files {
			p := filepath.Join(work, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		gitT(t, work, "add", "-A")
		gitT(t, work, "commit", "-q", "-m", fmt.Sprintf("c%d", i))
	}
	gitT(t, work, "push", "-q", bare, branch)
	return bare
}

// Trocar o repositório refuses, before the approval and without sending
// anything: the address of a project (SSH or HTTPS), a repository with refs
// but no main, a main that is not a vault's (without downloading the
// project's history). The new address is saved only after the sync with it
// works; if it fails, the previous one stays (doc 06 §32.4, R21). T186.
func TestVaultRemoteRefusesWhatIsNotThisVault(t *testing.T) {
	app, out, asked := vaultRemoteApp(t)
	first := bareWith(t, "main")
	mustRun(t, app, 0, "vault", "remote", first)
	if got := mustDevice(t, app).Config.VaultRemote; got != first {
		t.Fatalf("primeiro endereço: %q", got)
	}
	*asked = 0

	project := bareWith(t, "main", map[string]string{"README.md": "projeto\n"}, map[string]string{"src/app.go": "package app\n"})
	projectFirst := strings.Fields(gitT(t, project, "rev-list", "--max-parents=0", "main"))[0]
	other := bareWith(t, "dev", map[string]string{"README.md": "outro\n"})
	foreignVault := bareWith(t, "main", map[string]string{"projetos.json": "{}\n", "github.com/x/y/.env.enc": "cifrado\n"})
	for _, c := range []struct {
		url, want string
	}{
		{"https://github.com/acme/loja.git", "repositório do projeto loja"},
		{"git@github.com:acme/loja", "repositório do projeto loja"},
		{"https://GitHub.com/acme/loja", "repositório do projeto loja"},
		{other, "já tem conteúdo e não é este cofre"},
		{project, "já tem conteúdo e não é este cofre"},
	} {
		out.Reset()
		before := ""
		if filepath.IsAbs(c.url) {
			before = gitT(t, c.url, "for-each-ref")
		}
		if code := app.Main([]string{"vault", "remote", c.url}); code == 0 {
			t.Errorf("%s aceito", c.url)
		}
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: saída sem %q: %s", c.url, c.want, out.String())
		}
		if *asked != 0 {
			t.Fatalf("%s pediu aprovação antes de recusar", c.url)
		}
		if got := mustDevice(t, app).Config.VaultRemote; got != first {
			t.Fatalf("%s: endereço gravado %q", c.url, got)
		}
		if before != "" && gitT(t, c.url, "for-each-ref") != before {
			t.Errorf("%s recebeu algo", c.url)
		}
	}
	// In the home, the page refuses the project's address before the
	// approval, too.
	if err := app.homeVault().test("https://github.com/acme/loja.git"); err == nil || !strings.Contains(err.Error(), "repositório do projeto loja") {
		t.Fatalf("a home aceitou o endereço do projeto: %v", err)
	}
	// The project's history was never brought into the vault.
	if _, err := gitRun(app.vaultDir(), "cat-file", "-e", projectFirst+"^{commit}"); err == nil {
		t.Fatal("o histórico do projeto veio para o cofre")
	}

	// A vault that is not this one passes the check, but the sync with it
	// fails: the address is not saved, the previous one stays.
	out.Reset()
	if code := app.Main([]string{"vault", "remote", foreignVault}); code == 0 {
		t.Fatal("cofre de outra história conectado")
	}
	if *asked != 1 {
		t.Fatalf("aprovações: %d", *asked)
	}
	if got := mustDevice(t, app).Config.VaultRemote; got != first {
		t.Fatalf("endereço gravado depois da falha: %q", got)
	}
	if !strings.Contains(out.String(), "continua com o repositório anterior") {
		t.Errorf("saída: %s", out.String())
	}

	// A repository with this vault's history (a copy of the first) and an
	// empty one are accepted, and saved after the sync.
	copyOf := filepath.Join(t.TempDir(), "copia.git")
	gitT(t, t.TempDir(), "clone", "-q", "--bare", first, copyOf)
	for _, u := range []string{copyOf, bareWith(t, "main")} {
		out.Reset()
		if code := app.Main([]string{"vault", "remote", u}); code != 0 {
			t.Fatalf("%s recusado: %s", u, out.String())
		}
		if got := mustDevice(t, app).Config.VaultRemote; got != u {
			t.Fatalf("endereço não gravado: %q", got)
		}
		if !strings.Contains(out.String(), "O repositório antigo continua com as versões cifradas que já recebeu.") {
			t.Errorf("sem o aviso do repositório antigo: %s", out.String())
		}
	}
}

// In the home, the address of a project in a folder searched with
// "Procurar projetos em…" is refused before the approval, even when no page
// asked git about that folder yet: its remote is asked through the local
// lane (doc 06 §32.4, §32.6). T186.
func TestHomeRefusesSearchedProjectRemote(t *testing.T) {
	app, _, asked := vaultRemoteApp(t)
	src := t.TempDir()
	proj := filepath.Join(src, "outro")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	gitT(t, proj, "init", "-q")
	gitT(t, proj, "remote", "add", "origin", "git@exemplo.invalid:acme/outro.git")
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	hv := app.homeVault()
	hv.srv = &homepage.Server{Scan: []string{src}}
	err := hv.test("https://exemplo.invalid/acme/outro.git")
	if err == nil || !strings.Contains(err.Error(), "repositório do projeto outro") {
		t.Fatalf("a home aceitou o endereço do projeto de uma pasta procurada: %v", err)
	}
	if *asked != 0 {
		t.Fatal("pediu aprovação")
	}
}

func gitRun(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return string(out), err
}

// fakeGh puts a fake gh in a folder and points ghProgram to it. It logs its
// arguments; "auth status" fails when logged is false; a name with "existe"
// already exists; one with "publico" comes back public. It never sees a
// token: there is none.
func fakeGh(t *testing.T, logged bool) func() []string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "gh.log")
	auth := "exit 0"
	if !logged {
		auth = "echo 'You are not logged into any GitHub hosts.' >&2; exit 1"
	}
	script := `#!/bin/sh
echo "$*" >> '` + log + `'
case "$1 $2" in
"auth status") ` + auth + ` ;;
"repo create")
  for n; do name="$n"; done
  case "$name" in *existe*) echo 'GraphQL: Name already exists on this account (createRepository)' >&2; exit 1 ;; esac
  echo "https://github.com/ana/$name" ;;
"repo view")
  for n; do name="$n"; done
  vis=PRIVATE
  case "$name" in *publico*) vis=PUBLIC ;; esac
  printf '{"sshUrl":"git@github.com:ana/%s.git","url":"https://github.com/ana/%s","visibility":"%s"}\n' "$name" "$name" "$vis" ;;
"config get") echo ssh ;;
*) exit 2 ;;
esac
`
	prog := filepath.Join(dir, "gh")
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := ghProgram
	ghProgram = prog
	t.Cleanup(func() { ghProgram = old })
	return func() []string {
		data, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
}

// Criar repositório privado com o gh: with a gh logged in, it is offered;
// creating runs "gh repo create --private -- <nome>", checks that it came
// back private, fills only the address (SSH, as gh is set) and saves nothing;
// a name starting with "-" is refused without running gh; without gh, or
// with gh not logged in, nothing is offered (doc 06 §32.5, R37). T187.
func TestGhCreatesPrivateRepository(t *testing.T) {
	if ghDetect() {
		t.Fatal("o gh de teste respondeu sem existir")
	}
	calls := fakeGh(t, true)
	if !ghDetect() {
		t.Fatal("gh logado não detectado")
	}
	app, _, asked := vaultRemoteApp(t)
	before := mustDevice(t, app).Config.VaultRemote
	addr, err := ghCreateRepo("envguard-cofre")
	if err != nil {
		t.Fatal(err)
	}
	if addr != "git@github.com:ana/envguard-cofre.git" {
		t.Fatalf("endereço: %q", addr)
	}
	if !containsStr(calls(), "repo create --private -- envguard-cofre") {
		t.Fatalf("chamadas: %v", calls())
	}
	if got := mustDevice(t, app).Config.VaultRemote; got != before || *asked != 0 {
		t.Fatal("criar gravou o endereço ou pediu aprovação")
	}
	n := len(calls())
	for _, bad := range []string{"-x", "--private", "a b", "nome;rm", strings.Repeat("a", 101), "..", ""} {
		if _, err := ghCreateRepo(bad); err == nil {
			t.Errorf("nome %q aceito", bad)
		}
	}
	if len(calls()) != n {
		t.Fatalf("um nome inválido chamou o gh: %v", calls()[n:])
	}
	if _, err := ghCreateRepo("cofre-publico"); err == nil || !strings.Contains(err.Error(), "não está privado") {
		t.Fatalf("repositório público aceito: %v", err)
	}
	if _, err := ghCreateRepo("ja-existe"); err == nil || !strings.Contains(err.Error(), "já existe um repositório com esse nome na sua conta") {
		t.Fatalf("erro em português: %v", err)
	}
	// Not logged in: not offered.
	fakeGh(t, false)
	if ghDetect() {
		t.Fatal("gh sem login detectado como pronto")
	}
}

// In the home, the detection runs once, by the git queue, and the page
// learns it on a next visit (doc 06 §32.5). T187.
func TestHomeGhDetectedOnceByGitQueue(t *testing.T) {
	calls := fakeGh(t, true)
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-32gh00aa11bb22cc\n")
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	app.send.hold.Lock()
	if app.ghReady() {
		t.Fatal("a página recebeu a resposta antes da fila")
	}
	if len(calls()) != 1 || calls()[0] != "" {
		t.Fatalf("a página rodou o gh: %v", calls())
	}
	app.send.hold.Unlock()
	if !app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	for i := 0; i < 3; i++ {
		if !app.ghReady() {
			t.Fatal("gh logado não detectado")
		}
	}
	if got := calls(); len(got) != 1 || got[0] != "auth status" {
		t.Fatalf("detecção: %v", got)
	}
}

// gh is a console program: from envguardw.exe (Windows, no console) every
// call hides its window, as git's do (doc 06 §27.6, §32.5). Only the Windows
// build can see the flag, so the source is checked. T187.
func TestGhHidesConsole(t *testing.T) {
	src, err := os.ReadFile("gh.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	if strings.Count(text, "exec.Command") != strings.Count(text, "winmode.HideConsole(cmd)") {
		t.Fatal("gh.go roda o gh sem esconder a janela do console no Windows")
	}
}

// Mover para o cofre, Escolher a pasta, Procurar e Remover do cofre left the
// Cofre for Projetos (doc 06 §32.1): no message of the CLI sends the person to
// the Cofre for them. T183.
func TestNoMessageSendsToCofreForProjects(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, old := range []string{"Cofre → Mover", "Cofre → Escolher", "Cofre → Procurar", "Cofre → Remover"} {
			if strings.Contains(string(src), old) {
				t.Errorf("%s ainda diz %q", f, old)
			}
		}
	}
}
