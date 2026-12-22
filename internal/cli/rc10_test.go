package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Achados do autor nos testes da rc.10 e da rc.11: abrir o editor pelo EnvGuard
// demorava, primeiro porque cada pergunta ao git do pedido esperava uma
// rodada da fila, depois porque o pedido inteiro ainda esperava uma rodada
// (com o projeto numa pasta do WSL, lenta no Windows). Agora, na home, o
// pedido usa o que a fila já perguntou ao git e nunca espera por ela.

// homeQueue puts app in the home, with a git queue that counts the waits of
// request.Around; it returns the queue and the count.
func homeQueue(t *testing.T, app *App) (*gitQueue, func() int) {
	t.Helper()
	app.send = newGitQueue(app)
	app.send.interval = time.Hour
	t.Cleanup(func() { app.send.close(30 * time.Second) })
	q := app.send
	var mu sync.Mutex
	waits := 0
	t.Cleanup(request.SetAround(func(run func()) {
		if q.inJob.Load() {
			run()
			return
		}
		mu.Lock()
		waits++
		mu.Unlock()
		<-q.job(run)
	}))
	return q, func() int { mu.Lock(); defer mu.Unlock(); return waits }
}

// stopQueue holds the worker and the local lane, so that anything that
// waits for them hangs; it returns the function that lets them go.
func stopQueue(q *gitQueue) (release func()) {
	q.hold.Lock()
	lane := make(chan struct{})
	busy := make(chan struct{})
	go func() {
		q.localCh <- func() { close(busy); <-lane }
	}()
	<-busy
	return func() { close(lane); q.hold.Unlock() }
}

// waitFilled waits for the cache to have an answer about dir.
func waitFilled(t *testing.T, q *gitQueue, dir string) {
	t.Helper()
	key := gitinfo.Repo(dir)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !q.reqs.stale(key, time.Hour) {
			return
		}
	}
	t.Fatalf("a fila não guardou a resposta sobre %s", dir)
}

// newRequestIn makes the request in a goroutine and fails when it does not
// end in a few seconds: then it waited for the git queue.
func newRequestIn(t *testing.T, app *App, target encTarget) *request.Request {
	t.Helper()
	type res struct {
		req *request.Request
		err error
	}
	ch := make(chan res, 1)
	go func() {
		r, err := app.newRequest("edit", target, nil)
		ch <- res{r, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil || r.req == nil {
			t.Fatalf("pedido: %v", r.err)
		}
		return r.req
	case <-time.After(5 * time.Second):
		t.Fatal("o pedido esperou a fila do git")
	}
	return nil
}

func headOf(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// T206: na home, com a fila parada, montar o pedido de edição não espera a
// fila nem roda git fora dela, e traz os detalhes do git que a fila guardou
// (os mesmos que o terminal pergunta na hora).
func TestHomeRequestNeverWaitsForGit(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-rc10aa11bb22cc33\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	gitT(t, tmp, "commit", "-q", "--allow-empty", "-m", "inicial")
	target, err := app.resolveEnc(filepath.Join(tmp, ".env.enc"))
	if err != nil || !target.InVault {
		t.Fatalf("alvo: %+v, %v", target, err)
	}
	// In the terminal, git is asked now.
	if app.reqGit() != request.LiveGit {
		t.Fatal("fora do EnvGuard, o pedido não pergunta ao git na hora")
	}
	cli, err := app.newRequest("edit", target, nil)
	if err != nil || cli.GitRemote != "git@github.com:voce/loja.git" || cli.GitHead == "" {
		t.Fatalf("pedido no terminal: %+v, %v", cli, err)
	}

	q, waits := homeQueue(t, app)
	q.touch(false) // the home's first page asks for a round
	if !q.wait(10 * time.Second) {
		t.Fatal("a fila não ficou livre")
	}
	waitFilled(t, q, tmp)
	waitFilled(t, q, app.VaultPath)

	release := stopQueue(q)
	req := newRequestIn(t, app, target)
	release()
	if w := waits(); w != 0 {
		t.Errorf("o pedido esperou a fila %d vezes, quero 0", w)
	}
	if req.GitRemote != cli.GitRemote || req.GitHead != headOf(t, tmp) || req.GitDirty != cli.GitDirty || req.ProjectRoot != cli.ProjectRoot {
		t.Errorf("detalhes do git: home %q %q %v %q, terminal %q %q %v %q", req.GitRemote, req.GitHead, req.GitDirty, req.ProjectRoot, cli.GitRemote, cli.GitHead, cli.GitDirty, cli.ProjectRoot)
	}
	if req.EncUncommitted != cli.EncUncommitted || req.EncUncommitted {
		t.Errorf("arquivo do cofre fora do último commit: home %v, terminal %v", req.EncUncommitted, cli.EncUncommitted)
	}
}

// T207: sem nada guardado sobre a pasta, o pedido vai sem os detalhes do
// git, sem esperar, e pede à fila que pergunte: o próximo pedido os traz.
func TestHomeRequestWithoutCacheAsksForNextTime(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-rc11aa11bb22cc33\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	target, err := app.resolveEnc(filepath.Join(tmp, ".env.enc"))
	if err != nil {
		t.Fatal(err)
	}
	q, waits := homeQueue(t, app)
	release := stopQueue(q) // before the first round: nothing is known
	req := newRequestIn(t, app, target)
	if req.GitRemote != "" || req.GitHead != "" || req.EncUncommitted {
		t.Errorf("sem resposta guardada, o pedido trouxe detalhes do git: %+v", req)
	}
	// The same folder, whatever its spelling (/private/var on macOS, short
	// names on Windows: release da rc.12).
	same := func(a, b string) bool {
		ra, err1 := filepath.EvalSymlinks(a)
		rb, err2 := filepath.EvalSymlinks(b)
		return a == b || (err1 == nil && err2 == nil && strings.EqualFold(ra, rb))
	}
	if !same(req.ProjectRoot, tmp) {
		t.Errorf("pasta do projeto: %q, quero %q", req.ProjectRoot, tmp)
	}
	q.reqs.mu.Lock()
	_, wanted := q.reqs.want[gitinfo.Repo(tmp)]
	q.reqs.mu.Unlock()
	if !wanted || !q.reqs.vaultWanted.Load() {
		t.Errorf("o pedido não pediu à fila que perguntasse (projeto %v, cofre %v)", wanted, q.reqs.vaultWanted.Load())
	}
	release()
	if w := waits(); w != 0 {
		t.Errorf("o pedido esperou a fila %d vezes", w)
	}
	waitFilled(t, q, tmp)
	waitFilled(t, q, app.VaultPath)
	if req := newRequestIn(t, app, target); req.GitRemote != "git@github.com:voce/loja.git" {
		t.Errorf("o pedido seguinte não trouxe o remoto: %q", req.GitRemote)
	}
}

// T208: na home, editar não sincroniza o cofre antes (a fila sincroniza ao
// abrir, em Sincronizar e depois de cada gravação); no terminal, sincroniza.
func TestHomeEditDoesNotSyncFirst(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-rc11dd44ee55ff66\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	dev := app.loadDevice()
	dev.Config.VaultRemote = filepath.Join(t.TempDir(), "nao-existe.git")

	var errs strings.Builder
	app.Stderr = &errs
	if !app.pullBeforeEdit(dev) || !strings.Contains(errs.String(), "antes de editar") {
		t.Fatalf("no terminal, editar não tentou sincronizar: %q", errs.String())
	}

	q, _ := homeQueue(t, app)
	if !q.wait(10 * time.Second) {
		t.Fatal("a fila não ficou livre")
	}
	q.mu.Lock()
	syncs := q.syncs
	q.mu.Unlock()
	errs.Reset()
	release := stopQueue(q)
	done := make(chan bool, 1)
	go func() { done <- app.pullBeforeEdit(dev) }()
	select {
	case ok := <-done:
		if !ok {
			t.Error("pullBeforeEdit falhou na home")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("editar pelo EnvGuard esperou a sincronização")
	}
	release()
	if strings.Contains(errs.String(), "sincronizar") {
		t.Errorf("editar pelo EnvGuard tentou sincronizar: %q", errs.String())
	}
	if !q.wait(10 * time.Second) {
		t.Fatal("a fila não terminou")
	}
	q.mu.Lock()
	again := q.syncs
	q.mu.Unlock()
	if again != syncs {
		t.Error("editar pelo EnvGuard sincronizou antes")
	}
}

// The content of the .enc files of the last commit, asked in two git calls,
// is what git show gives for each one (the comparison of the approval).
func TestHeadEncFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	files := map[string]string{
		"a/.env.enc":       "# envguard:v1\nA=envguard:v1:x\n",
		"b/c/prod.env.enc": "# envguard:v1\nB=envguard:v1:y\n",
		"mesmo.enc":        "# envguard:v1\nA=envguard:v1:x\n",
		"vazio.enc":        "",
		"leia.txt":         "nada",
	}
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-q", "-m", "i")
	got, err := headEncFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("arquivos: %d, quero 4", len(got))
	}
	for name, data := range files {
		if !strings.HasSuffix(name, ".enc") {
			continue
		}
		if string(got[name]) != data {
			t.Errorf("%s: %q, quero %q", name, got[name], data)
		}
	}
}
