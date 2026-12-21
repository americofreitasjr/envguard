package cli

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/request"
)

// Achado do autor no teste da rc.10: abrir o editor pela home demorava,
// porque cada pergunta ao git do pedido (as do cofre e as da pasta do
// projeto) esperava uma rodada da fila. Agora o pedido inteiro vai numa
// rodada só, e uma sincronização do último minuto dispensa sincronizar de
// novo antes de editar.
func TestHomeRequestInOneGitRound(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-rc10aa11bb22cc33\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	target, err := app.resolveEnc(filepath.Join(tmp, ".env.enc"))
	if err != nil || !target.InVault {
		t.Fatalf("alvo: %+v, %v", target, err)
	}

	app.send = newGitQueue(app)
	app.send.interval = time.Hour
	defer app.send.close(30 * time.Second)
	var mu sync.Mutex
	rounds := 0
	app.send.onRound = func(time.Time, int, int) { mu.Lock(); rounds++; mu.Unlock() }
	q := app.send
	waits := 0
	defer request.SetAround(func(run func()) {
		if q.inJob.Load() {
			run()
			return
		}
		mu.Lock()
		waits++
		mu.Unlock()
		<-q.job(run)
	})()
	if !q.wait(10 * time.Second) {
		t.Fatal("a fila não ficou livre")
	}
	mu.Lock()
	rounds = 0
	mu.Unlock()

	req, err := app.newRequest("edit", target, nil)
	if err != nil || req == nil {
		t.Fatalf("pedido: %v", err)
	}
	if req.ProjectRoot == "" {
		t.Error("o pedido perdeu a pasta do projeto")
	}
	if !q.wait(10 * time.Second) {
		t.Fatal("a fila não terminou")
	}
	mu.Lock()
	n := rounds
	mu.Unlock()
	mu.Lock()
	w := waits
	mu.Unlock()
	if n != 1 || w != 0 {
		t.Errorf("o pedido usou %d rodadas e %d esperas por pergunta ao git, quero 1 e 0", n, w)
	}

	// A sync of the last minute: editing does not sync again.
	q.mu.Lock()
	q.lastSync = time.Now()
	syncs := q.syncs
	q.mu.Unlock()
	if !app.pullBeforeEdit(app.loadDevice()) {
		t.Fatal("pullBeforeEdit falhou")
	}
	q.mu.Lock()
	again := q.syncs
	q.mu.Unlock()
	if again != syncs {
		t.Error("sincronizou de novo logo depois de uma sincronização")
	}
}
