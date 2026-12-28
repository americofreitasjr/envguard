//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/request"
)

// The git calls of an approval started on the home (the details of the
// request: the project's root and its committed version) also go through
// the git queue: with the queue paused, building the request runs no git and
// waits for it (doc 06 §25.8). T151.
func TestHomeApprovalGitGoesThroughQueue(t *testing.T) {
	h := openTestHome(t, 1, false)
	h.settle(t)
	enc := filepath.Join(h.app.vaultDir(), "github.com", "acme", "p0", ".env.enc")
	h.app.send.hold.Lock()
	paused := true
	defer func() {
		if paused {
			h.app.send.hold.Unlock()
		}
	}()
	before := h.count()
	done := make(chan error, 1)
	go func() {
		_, err := request.New("edit", enc, []string{"envguard", "edit"})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("o pedido foi montado com a fila do git parada (err %v): chamou o git %d vez(es)", err, h.count()-before)
	case <-time.After(400 * time.Millisecond):
	}
	if n := h.count() - before; n != 0 {
		t.Fatalf("o pedido chamou o git %d vez(es) fora da fila: %v", n, h.calls()[before:])
	}
	paused = false
	h.app.send.hold.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("o pedido não terminou depois que a fila voltou")
	}
}

// Before git answered about a project file, Excluir still warns that the file
// does not come back: an unanswered question never counts as tracked (doc 06
// §25.8). After the answer, a tracked file has no warning. T152.
func TestHomeDeleteWarnsBeforeGitAnswers(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25dw00aa11bb22cc\n")
	file := filepath.Join(tmp, "x.enc")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitT(t, tmp, "add", "x.enc")
	gitT(t, tmp, "commit", "-q", "-m", "x")

	app.send = newGitQueue(app)
	app.send.interval = 20 * time.Millisecond
	defer app.send.close(30 * time.Second)
	app.send.hold.Lock() // git has answered nothing yet
	_, warn := app.deleteInfo(file)
	app.send.hold.Unlock()
	if warn == "" {
		t.Fatal("sem resposta do git, Excluir não avisou que o arquivo não volta")
	}
	if !app.send.wait(30 * time.Second) {
		t.Fatal("a fila do git não terminou")
	}
	if _, warn := app.deleteInfo(file); warn != "" {
		t.Fatalf("arquivo no git do projeto, depois da resposta: %q", warn)
	}
}

// A page action that writes from what git says asks the git queue for an
// answer it does not have yet (sure); a page only reads the answers kept
// (doc 06 §25.8). T153.
func TestHomeSureAsksWhatBookLacks(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25sa00aa11bb22cc\n")
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)
	other := filepath.Join(t.TempDir(), "outra")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	gitT(t, other, "init", "-q")
	gitT(t, other, "remote", "add", "origin", "git@github.com:voce/outra.git")
	if got := app.sure().gitSource().Origin(other); got != "git@github.com:voce/outra.git" {
		t.Fatalf("a ação perguntou à fila e recebeu %q", got)
	}
	app.send.hold.Lock()
	defer app.send.hold.Unlock()
	if got := app.gitSource().Origin(tmp); got != "" {
		t.Fatalf("a página, sem resposta guardada, recebeu %q (perguntou ao git?)", got)
	}
}

// A page's write of the vault's shared files (the registry) waits for the
// short local steps of the git queue (commit, join into the working tree),
// so the worker never joins over a file half written (doc 06 §25.8). T154.
func TestHomeRegistryWriteWaitsForLocalGitSteps(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-25lk00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	id := app.regFind(tmp).ID
	app.send = newGitQueue(app)
	defer app.send.close(30 * time.Second)

	app.send.local.Lock() // the worker joins into the working tree
	done := make(chan error, 1)
	go func() {
		_, err := app.renameProject(id, "Durante a junção")
		done <- err
	}()
	select {
	case <-done:
		app.send.local.Unlock()
		t.Fatal("a gravação do registro não esperou o passo local do git")
	case <-time.After(300 * time.Millisecond):
	}
	app.send.local.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a gravação não terminou")
	}
}

// An action that needs git answers now (the details of an approval, one git
// call at a time) does not wait for the interval between rounds: building
// the request for Editar or Excluir on the home takes as long as git takes,
// not 2 s per call (doc 06 §25.8). T155.
func TestHomeApprovalDoesNotWaitForInterval(t *testing.T) {
	h := openTestHome(t, 3, false)
	h.settle(t)
	var files []string
	for _, p := range []string{"p0", "p1", "p2"} {
		files = append(files, filepath.Join(h.app.vaultDir(), "github.com", "acme", p, ".env.enc"))
	}
	start := time.Now()
	if _, err := request.NewBatch("edit", files, []string{"envguard", "edit"}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > h.app.send.interval {
		t.Fatalf("o pedido de 3 arquivos levou %v: cada chamada ao git esperou o intervalo da fila", took)
	}
}

// The registry's cache exists before the worker runs: made by whoever came
// first, the window and the worker could each have its own (found by the
// race detector when the window opens right after the setup).
func TestQueueSharesRegistryCache(t *testing.T) {
	app, _, _ := newTestApp(t, t.TempDir())
	app.send = newGitQueue(app)
	if app.reg == nil {
		t.Fatal("a fila começou sem o cache do registro")
	}
}
