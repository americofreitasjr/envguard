//go:build !windows

package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// gitSpy puts a "git" first in PATH that writes one line per call to a log
// and runs the real git. count is the number of calls so far; calls lists
// them. Once arm is called, a call whose arguments contain one of block
// waits, before running, until release is called (a network that does not
// answer).
func gitSpy(t *testing.T, block ...string) (count func() int, calls func() []string, arm, release func()) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git não instalado")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	gate := filepath.Join(bin, "liberado")
	armed := filepath.Join(bin, "armado")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n"
	for _, b := range block {
		script += "case \" $* \" in *' " + b + " '*) while [ -f '" + armed + "' ] && [ ! -f '" + gate + "' ]; do sleep 0.02; done ;; esac\n"
	}
	script += "exec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	read := func() []string {
		data, err := os.ReadFile(log)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	arm = func() {
		_ = os.Remove(gate)
		_ = os.WriteFile(armed, nil, 0o600)
	}
	release = func() { _ = os.WriteFile(gate, nil, 0o600) }
	t.Cleanup(release)
	return func() int { return len(read()) }, read, arm, release
}

// fetchPage gets a page of the home; status 200 is required.
func fetchPage(t *testing.T, client *http.Client, u string) string {
	t.Helper()
	resp, err := client.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	_, _ = io.Copy(&b, resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", u, resp.StatusCode)
	}
	return b.String()
}

// testHome is a home opened over a vault with n projects, each its own git
// repository with a remote.
type testHome struct {
	app      *App
	url      string
	client   *http.Client
	work     string   // folder of the projects
	dirs     []string // the projects
	ids      []string // their ids in the registry
	bare     string   // the vault's repository, when asked
	count    func() int
	calls    func() []string
	arm      func()
	release  func()
	csrf     string
	closeErr func()
}

func openTestHome(t *testing.T, n int, remote bool, block ...string) *testHome {
	t.Helper()
	return openTestHomeWith(t, n, remote, false, block...)
}

// openTestHomeWith is openTestHome; with local, one more project keeps its
// protected file in its own folder (envguard init --no-cofre): the index
// asks git about it (Remote, Uncommitted, Ignored).
func openTestHomeWith(t *testing.T, n int, remote, local bool, block ...string) *testHome {
	t.Helper()
	// The real folder: the page's forms name folders as the index does.
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app, out, _ := newTestApp(t, tmp)
	approveAll(app)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	// With a recovery key, Configuração also looks at the index.
	rec, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, app)
	dev.Config.RecoveryRecipient = rec.Recipient().String()
	dev.Config.RecoveryTrusted = dev.Config.RecoveryRecipient
	if err := keystore.Update(app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	h := &testHome{app: app, client: &http.Client{}}
	if remote {
		h.bare = filepath.Join(t.TempDir(), "cofre.git")
		gitT(t, tmp, "init", "-q", "--bare", h.bare)
		mustRun(t, app, 0, "vault", "remote", h.bare)
	}
	h.work = filepath.Join(tmp, "projetos")
	for i := 0; i < n; i++ {
		dir := filepath.Join(h.work, fmt.Sprintf("p%d", i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "init", "-q")
		gitT(t, dir, "remote", "add", "origin", fmt.Sprintf("git@github.com:acme/p%d.git", i))
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("A=EGCAN-gitcalls0000000\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		chdirTemp(t, dir)
		mustRun(t, app, 0, "init", "--yes")
		h.dirs = append(h.dirs, dir)
		h.ids = append(h.ids, app.regFind(dir).ID)
	}
	if local {
		dir := filepath.Join(h.work, "local")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "init", "-q")
		gitT(t, dir, "remote", "add", "origin", "git@github.com:acme/local.git")
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("L=EGCAN-gitcallsL000000\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		chdirTemp(t, dir)
		mustRun(t, app, 0, "init", "--yes", "--no-cofre")
	}
	chdirTemp(t, tmp)

	h.count, h.calls, h.arm, h.release = gitSpy(t, block...)
	app.HomePort = freeHomePort(t)
	homes := make(chan string, 4)
	app.OpenBrowser = func(u string) error { homes <- u; return nil }
	t.Setenv("ENVGUARD_BROWSER_PROFILE", t.TempDir())
	done := make(chan int, 1)
	go func() { done <- app.Main([]string{"app", "--scan", h.work}) }()
	select {
	case h.url = <-homes:
	case <-time.After(10 * time.Second):
		t.Fatalf("a home não abriu: %s", out.String())
	}
	t.Cleanup(func() {
		h.release()
		closer, _, _ := newTestApp(t, tmp)
		closer.HomePort = app.HomePort
		_ = closer.Main([]string{"app", "--fechar"})
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("a home não fechou")
		}
	})
	_, h.csrf = getPage(t, h.client, h.url)
	return h
}

// homePageList is every page the home serves, with the modals that ask
// something about a folder or a file.
func (h *testHome) pages() []string {
	enc := filepath.Join(h.app.vaultDir(), "github.com", "acme", "p0", ".env.enc")
	plain := filepath.Join(h.work, "novo")
	var extra []string
	if local := filepath.Join(h.work, "local", ".env.enc"); fileExists(local) {
		extra = append(extra, "/projetos?excluir="+url.QueryEscape(local))
	}
	return append(extra, "", "/projetos", "/cofre", "/auditoria", "/configuracao", "/desinstalar",
		"/projetos?proteger="+url.QueryEscape(plain),
		"/projetos?excluir="+url.QueryEscape(enc),
		"/projetos?projeto="+h.ids[0]+"&renomear=1",
		"/projetos?entrada=local/x#ligar",
		"/projetos?escolher=projeto&projeto="+h.ids[0]+"&em="+url.QueryEscape(h.work),
	)
}

// settle visits every page and waits for the git queue to answer what they
// asked, twice: after it, the pages have every answer.
func (h *testHome) settle(t *testing.T) {
	t.Helper()
	for i := 0; i < 2; i++ {
		for _, p := range h.pages() {
			fetchPage(t, h.client, h.url+p)
		}
		if !h.app.send.wait(30 * time.Second) {
			t.Fatal("a fila do git não terminou")
		}
	}
}

// The pages of the home and its actions run no git (doc 06 §25.8, revisão
// de 20/12/2026): with the git queue paused, no page and no action calls git.
// T142.
func TestHomePagesAndActionsRunNoGit(t *testing.T) {
	h := openTestHomeWith(t, 3, false, true)
	plain := filepath.Join(h.work, "novo")
	if err := os.MkdirAll(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, ".env"), []byte("B=EGCAN-gitcalls1111111\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	old := homeJobWait
	homeJobWait = 300 * time.Millisecond
	defer func() { homeJobWait = old }()

	h.app.send.hold.Lock() // the queue stops before its next round
	paused := true
	defer func() {
		if paused {
			h.app.send.hold.Unlock()
		}
	}()
	before := h.count()
	for _, p := range h.pages() {
		fetchPage(t, h.client, h.url+p)
		if n := h.count() - before; n != 0 {
			t.Errorf("página %q chamou o git %d vez(es): %v", p, n, h.calls()[before:])
			before = h.count()
		}
	}
	enc := filepath.Join(h.app.vaultDir(), "github.com", "acme", "p1", ".env.enc")
	actions := []struct {
		path string
		form url.Values
	}{
		{"/projeto/renomear", url.Values{"projeto": {h.ids[0]}, "nome": {"Loja nova"}}},
		{"/padrao", url.Values{"padrao": {h.dirs[1] + "\n" + filepath.Join(h.app.vaultDir(), "github.com", "acme", "p1", ".env.enc")}}},
		{"/tag", url.Values{"arquivo": {enc}, "tag": {"hml"}}},
		{"/projeto/remover-pasta", url.Values{"pasta": {h.dirs[2]}}},
		{"/projeto/pasta", url.Values{"projeto": {h.ids[2]}, "pasta": {h.dirs[2]}}},
		{"/cofre/criar", url.Values{}},
		{"/cofre/sincronizar", url.Values{}},
		{"/proteger", url.Values{"pasta": {plain}}},
		{"/desinstalar/hook", url.Values{"pasta": {filepath.Join(h.work, "local")}}},
		// T199: Remover todos os hooks does not call git either.
		{"/desinstalar/hooks", url.Values{}},
		{"/cofre/mover", url.Values{"arquivo": {filepath.Join(h.work, "local", ".env.enc")}}},
	}
	for _, ac := range actions {
		ac.form.Set("csrf", h.csrf)
		start := time.Now()
		code, body := post(t, h.client, h.url+ac.path, ac.form)
		if code != http.StatusOK {
			i := strings.Index(body, `class="err-msg`)
			t.Errorf("%s: %d %s", ac.path, code, body[max(i, 0):min(len(body), max(i, 0)+300)])
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s esperou a fila do git: %v", ac.path, took)
		}
		if n := h.count() - before; n != 0 {
			t.Errorf("ação %s chamou o git %d vez(es): %v", ac.path, n, h.calls()[before:])
			before = h.count()
		}
	}
	paused = false
	h.app.send.hold.Unlock()
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	// What the actions wrote went in the queue's rounds.
	if log := gitT(t, h.app.vaultDir(), "log", "--format=%s"); !strings.Contains(log, "projetos: renomear") {
		t.Fatalf("commits do cofre: %s", log)
	}
	if st := gitT(t, h.app.vaultDir(), "status", "--porcelain"); strings.TrimSpace(st) != "" {
		t.Fatalf("o cofre ficou com alterações sem commit: %s", st)
	}
	if _, err := os.Stat(filepath.Join(h.work, "local", ".env.enc")); err == nil {
		t.Fatal("Levar para o cofre não rodou depois que a fila voltou")
	}
	if _, err := os.Stat(filepath.Join(plain, ".env")); err == nil {
		t.Fatal("Proteger não rodou depois que a fila voltou")
	}
}

// homeGitCalls opens the home over a vault with n projects and returns the
// git calls of each page, with the git queue paused after a first visit of
// every page.
func homeGitCalls(t *testing.T, n int) map[string]int {
	h := openTestHomeWith(t, n, false, true)
	h.settle(t)
	page := fetchPage(t, h.client, h.url+"/projetos")
	if !strings.Contains(page, fmt.Sprintf("p%d", n-1)) {
		t.Fatalf("a página de projetos não lista p%d", n-1)
	}
	h.app.send.hold.Lock()
	defer h.app.send.hold.Unlock()
	got := map[string]int{}
	for _, p := range []string{"", "/projetos", "/cofre", "/configuracao", "/auditoria", "/desinstalar"} {
		before := h.count()
		fetchPage(t, h.client, h.url+p)
		got[p] = h.count() - before
	}
	return got
}

// The git calls of a page of the home do not grow with the number of
// projects: there are none (doc 06 §25.8). On Windows each one costs tens of
// milliseconds, and the home took seconds with a few projects.
func TestHomeGitCallsDoNotGrowWithProjects(t *testing.T) {
	three := homeGitCalls(t, 3)
	six := homeGitCalls(t, 6)
	t.Logf("chamadas ao git por página: 3 projetos %v; 6 projetos %v", three, six)
	for p, n := range six {
		if n != 0 || three[p] != 0 {
			t.Errorf("página %q: %d chamadas ao git com 3 projetos, %d com 6", p, three[p], n)
		}
	}
}

// A page action never waits for the network: with the push of the vault
// stuck, renaming and Usar como padrão answer at once (doc 06 §25.8). T143.
func TestHomeWriteDoesNotWaitForPush(t *testing.T) {
	h := openTestHome(t, 2, true, "push")
	h.settle(t)
	h.arm() // from now on, the push does not answer
	mark := h.count()
	if _, err := h.app.renameProject(h.ids[0], "Primeiro"); err != nil {
		t.Fatal(err)
	}
	// The round now stops in the push.
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(h.calls()[min(mark, h.count()):], "\n"), " push ") {
		if time.Now().After(deadline) {
			t.Fatalf("o envio não começou: %v", h.calls())
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, ac := range []struct {
		path string
		form url.Values
	}{
		{"/projeto/renomear", url.Values{"projeto": {h.ids[0]}, "nome": {"Segundo"}}},
		{"/padrao", url.Values{"padrao": {h.dirs[1] + "\n" + filepath.Join(h.app.vaultDir(), "github.com", "acme", "p1", ".env.enc")}}},
	} {
		ac.form.Set("csrf", h.csrf)
		start := time.Now()
		code, body := post(t, h.client, h.url+ac.path, ac.form)
		took := time.Since(start)
		t.Logf("%s com o envio parado: %v", ac.path, took)
		if code != http.StatusOK {
			i := strings.Index(body, `class="err-msg`)
			t.Fatalf("%s: %d %s", ac.path, code, body[max(i, 0):min(len(body), max(i, 0)+400)])
		}
		if took > 2*time.Second {
			t.Errorf("%s esperou o envio: %v", ac.path, took)
		}
	}
	if reg, _, _ := h.app.loadRegistry(); reg.Projects[h.ids[0]].Name != "Segundo" {
		t.Fatalf("nome gravado: %q", reg.Projects[h.ids[0]].Name)
	}
	h.release()
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	if names := gitT(t, h.bare, "show", vault.Branch+":projetos.json"); !strings.Contains(names, "Segundo") {
		t.Fatal("a segunda gravação não chegou ao repositório")
	}
}

// The fetch does not hold the pages' writes either: with the fetch of the
// vault stuck, renaming answers at once and is sent when the network comes
// back (doc 06 §25.8). T150.
func TestHomeWriteDoesNotWaitForFetch(t *testing.T) {
	h := openTestHome(t, 1, true, "fetch")
	h.settle(t)
	h.arm() // from now on, the fetch does not answer
	mark := h.count()
	if _, err := h.app.renameProject(h.ids[0], "Primeiro"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(h.calls()[min(mark, h.count()):], "\n"), " fetch ") {
		if time.Now().After(deadline) {
			t.Fatalf("a sincronização não começou: %v", h.calls())
		}
		time.Sleep(20 * time.Millisecond)
	}
	start := time.Now()
	code, _ := post(t, h.client, h.url+"/projeto/renomear", url.Values{"csrf": {h.csrf}, "projeto": {h.ids[0]}, "nome": {"Segundo"}})
	took := time.Since(start)
	if code != http.StatusOK {
		t.Fatalf("renomear: %d", code)
	}
	if took > 2*time.Second {
		t.Errorf("renomear esperou o fetch: %v", took)
	}
	h.release()
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	if names := gitT(t, h.bare, "show", vault.Branch+":projetos.json"); !strings.Contains(names, "Segundo") {
		t.Fatal("a gravação não chegou ao repositório")
	}
}

// One round takes the whole queue: what arrives while a round is in the
// network goes, all of it, in one commit and one sync of the next round; the
// interval is kept between rounds (doc 06 §25.8). T144.
func TestGitQueueRoundDrainsQueue(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25dr00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID
	_, calls, arm, release := gitSpy(t, "push")
	arm()

	app.send = newGitQueue(app)
	app.send.interval = 400 * time.Millisecond
	defer app.send.close(30 * time.Second)
	var starts []time.Time
	app.send.onRound = func(start time.Time, _, _ int) { starts = append(starts, start) }

	if _, err := app.renameProject(id, "Um"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(calls(), "\n"), "push") {
		if time.Now().After(deadline) {
			t.Fatal("o envio não começou")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The first round is stuck in the push: these wait for the next one.
	const n = 4
	for i := 0; i < n; i++ {
		if _, err := app.renameProject(id, fmt.Sprintf("Nome %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	mark := len(calls())
	release()
	if !app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	var commits, fetches int
	for _, c := range calls()[mark:] {
		f := strings.Fields(c)
		for _, w := range f {
			if w == "commit" {
				commits++
				break
			}
			if w == "fetch" {
				fetches++
				break
			}
		}
	}
	if commits != 1 || fetches != 1 {
		t.Fatalf("%d gravações na fila: %d commits e %d sincronizações, quer 1 e 1:\n%s", n, commits, fetches, strings.Join(calls()[mark:], "\n"))
	}
	if len(starts) != 2 {
		t.Fatalf("%d rodadas, quer 2", len(starts))
	}
	if gap := starts[1].Sub(starts[0]); gap < app.send.interval {
		t.Fatalf("intervalo entre rodadas %v, menor que %v", gap, app.send.interval)
	}
	if got := gitT(t, bare, "log", "-1", "--format=%s", vault.Branch); strings.Count(got, "projetos: renomear") != 1 {
		t.Fatalf("mensagem do commit: %q", got)
	}
	if reg, _, _ := app.loadRegistry(); reg.Projects[id].Name != fmt.Sprintf("Nome %d", n-1) {
		t.Fatalf("nome: %q", reg.Projects[id].Name)
	}
}

// What changes outside the home (envguard run or edit in a terminal, a
// commit in the vault) shows on its pages after a round asked by a page,
// without the page running git (doc 06 §25.8). T145.
func TestHomeSnapshotSeesOutsideChanges(t *testing.T) {
	h := openTestHome(t, 1, false)
	h.settle(t)
	// A file of the vault changed by another process.
	enc := filepath.Join(h.app.vaultDir(), "github.com", "acme", "p0", ".env.enc")
	f, err := os.OpenFile(enc, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\n")
	_ = f.Close()
	time.Sleep(h.app.send.interval) // the snapshot is now old
	page := fetchPage(t, h.client, h.url+"/cofre")
	if strings.Contains(page, "alterado fora do EnvGuard") {
		t.Fatal("a página já mostrava a mudança: ela perguntou ao git?")
	}
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	h.app.send.hold.Lock()
	before := h.count()
	page = fetchPage(t, h.client, h.url+"/cofre")
	h.app.send.hold.Unlock()
	if n := h.count() - before; n != 0 {
		t.Fatalf("a página chamou o git %d vez(es)", n)
	}
	if !strings.Contains(page, "alterado fora do EnvGuard") {
		t.Fatal("a mudança feita fora do EnvGuard não apareceu depois de uma rodada")
	}
}

// Decision 45 with the git queue: a registry change that loses to another
// computer's is discarded, and the alert shows once on the next page of the
// home (doc 06 §25.2, §25.8). T146.
func TestHomeRegistryConflictAlertOnNextPage(t *testing.T) {
	h := openTestHome(t, 1, true)
	h.settle(t)
	id := h.ids[0]

	tmpB := t.TempDir()
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", h.bare)
	if _, err := appB.renameProject(id, "Nome de B"); err != nil { // B sends first
		t.Fatal(err)
	}

	code, _ := post(t, h.client, h.url+"/projeto/renomear", url.Values{"csrf": {h.csrf}, "projeto": {id}, "nome": {"Nome de A"}})
	if code != http.StatusOK {
		t.Fatalf("renomear: %d", code)
	}
	if !h.app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	if page := fetchPage(t, h.client, h.url+"/projetos"); !strings.Contains(page, "faça de novo") {
		t.Fatal("o alerta do conflito não apareceu na próxima página")
	}
	if page := fetchPage(t, h.client, h.url+"/projetos"); strings.Contains(page, "faça de novo") {
		t.Fatal("o alerta aparece uma vez só")
	}
	if reg, _, _ := h.app.loadRegistry(); reg.Projects[id].Name != "Nome de B" {
		t.Fatalf("ficou %q, quer a versão do repositório", reg.Projects[id].Name)
	}
}

// Closing the home waits for the round in progress (stuck in the network)
// and runs a final round for what is still in the queue (doc 06 §25.2,
// §25.8). T147.
func TestGitQueueCloseRunsPending(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25cl00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID
	_, calls, arm, release := gitSpy(t, "push")
	arm()

	app.send = newGitQueue(app)
	if _, err := app.renameProject(id, "Na rodada"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(calls(), "\n"), "push") {
		if time.Now().After(deadline) {
			t.Fatal("o envio não começou")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := app.renameProject(id, "Na fila"); err != nil {
		t.Fatal(err)
	}
	closed := make(chan bool, 1)
	go func() { closed <- app.send.close(30 * time.Second) }()
	select {
	case <-closed:
		t.Fatal("fechou sem esperar a rodada em andamento")
	case <-time.After(300 * time.Millisecond):
	}
	release()
	if ok := <-closed; !ok {
		t.Fatal("fechar não terminou")
	}
	if names := gitT(t, bare, "show", vault.Branch+":projetos.json"); !strings.Contains(names, "Na fila") {
		t.Fatal("o que estava na fila não foi enviado ao fechar")
	}
}

// What an action run by the git queue commits (Proteger, Levar para o
// cofre, Conectar) is sent in the same round, even when nothing else was
// waiting: the round that ran it also syncs (doc 06 §25.8). T148.
func TestGitQueueJobCommitIsSent(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25jb00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID

	app.send = newGitQueue(app)
	// No second round within the test: the round that ran the action sends.
	app.send.interval = time.Hour
	defer app.send.close(30 * time.Second)
	app.inGit(func(b *App) {
		if _, err := b.renameProject(id, "Pela fila"); err != nil {
			t.Error(err)
		}
	})
	if !app.send.wait(10 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	if names := gitT(t, bare, "show", vault.Branch+":projetos.json"); !strings.Contains(names, "Pela fila") {
		t.Fatal("o commit feito pela ação da fila não foi enviado ao repositório")
	}
}

// Closing waits for the question running in a project folder: a git left
// there would write in it (the index) after the home ended. T149.
func TestGitQueueCloseWaitsLocalLane(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25jc00aa11bb22cc\n")
	q := newGitQueue(app)
	var ended atomic.Bool
	running := make(chan struct{})
	q.localCh <- func() {
		close(running)
		time.Sleep(300 * time.Millisecond)
		ended.Store(true)
	}
	<-running
	if !q.close(30*time.Second) || !ended.Load() {
		t.Fatal("fechou com uma consulta a uma pasta de projeto ainda rodando")
	}
}

// A file written after the git queue ended (an action that finished while
// the home closed) is still committed in the vault: it would stay there as
// a change made outside EnvGuard (doc 06 §25.8). T149.
func TestGitQueueCommitAfterCloseIsKept(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25ac00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID

	app.send = newGitQueue(app)
	if !app.send.close(30 * time.Second) {
		t.Fatal("fechar não terminou")
	}
	if _, err := app.renameProject(id, "Depois de fechar"); err != nil {
		t.Fatal(err)
	}
	if st := gitT(t, app.vaultDir(), "status", "--porcelain"); strings.TrimSpace(st) != "" {
		t.Fatalf("o cofre ficou com alterações sem commit: %s", st)
	}
	if log := gitT(t, app.vaultDir(), "log", "-1", "--format=%s"); !strings.Contains(log, "projetos: renomear") {
		t.Fatalf("último commit: %q", log)
	}
}
