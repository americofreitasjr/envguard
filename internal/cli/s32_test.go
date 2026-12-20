//go:build !windows

package cli

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
