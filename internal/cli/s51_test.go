package cli

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/update"
)

// T306 (doc 06 §51): the home looks for a new version when it opens and every
// 6 hours, only with the option on; an error keeps the version already found;
// closing the home ends the search.
func TestT306SearchAgain(t *testing.T) {
	if updateEvery != 6*time.Hour {
		t.Fatalf("intervalo = %s", updateEvery)
	}
	oldLatest, oldEvery, oldVersion := latestRelease, updateEvery, Version
	t.Cleanup(func() { latestRelease, updateEvery, Version = oldLatest, oldEvery, oldVersion })
	updateEvery, Version = 5*time.Millisecond, "0.4.2"
	var mu sync.Mutex
	calls := 0
	latestRelease = func(context.Context, *http.Client, string) (*update.Release, error) {
		mu.Lock()
		defer mu.Unlock()
		if calls++; calls > 1 {
			return nil, errors.New("sem conexão")
		}
		return &update.Release{Version: "0.5.0", Tag: "v0.5.0"}, nil
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return calls }
	until := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 1000; i++ {
			if ok() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal(what)
	}
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_nova_versao_3f1b")
	u := newHomeUpdate(app)
	stop := make(chan struct{})
	ended := make(chan struct{})
	go func() { u.watch(stop); close(ended) }()
	until("não procurou de novo", func() bool { return count() >= 3 })
	until("sem o erro da última busca", func() bool { return u.view().Error != "" })
	if v := u.view(); v.Latest != "0.5.0" {
		t.Fatalf("um erro apagou a versão já encontrada: %+v", v)
	}
	if err := u.setCheckOnOpen(false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond) // a search already started may end
	n := count()
	time.Sleep(60 * time.Millisecond)
	if count() != n {
		t.Fatal("procurou com a opção desligada")
	}
	if err := u.setCheckOnOpen(true); err != nil {
		t.Fatal(err)
	}
	until("ligar de novo não voltou a procurar", func() bool { return count() > n })
	close(stop)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("a busca não terminou com o EnvGuard")
	}
}
