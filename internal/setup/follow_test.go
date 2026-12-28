package setup

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// T161 (doc 06 §29.7): the last page goes by itself (meta refresh, no
// script) to …/seguir, which waits for the home of the process and takes the
// same window there; before the end it only goes back to the setup. The
// fixed port, held by the process, answers "open again" during the setup and
// "finishing" after it, never free; a second setup is told so.
func TestDoneFollowsToHome(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	fixed := instance.ServeFixed(l, "wsl:Ubuntu")
	defer fixed.Close()
	const home = "http://127.0.0.1:9/h/0123/comecar/abcd"
	asked := make(chan struct{}, 1)
	srv := &Server{Now: func() time.Time { return now }, HomeNext: true, Fixed: fixed, Install: "wsl:Ubuntu",
		Next: func(ctx context.Context) string { asked <- struct{}{}; return home }}
	noFollow := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	seguir := func(page string) (int, string) {
		resp, err := noFollow.Get(page + "/seguir")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Location")
	}
	var started atomic.Bool
	reopened := make(chan struct{}, 1)
	res, err := run(t, srv, func(h *harness) {
		if !started.CompareAndSwap(false, true) {
			reopened <- struct{}{} // the fixed port opened the page again
			return
		}
		if code, loc := seguir(h.page); code != http.StatusSeeOther || strings.Contains(loc, "/h/") {
			t.Errorf("antes do fim, /seguir: %d %q", code, loc)
		}
		if ok, err := askOpen(port, "wsl:Ubuntu"); !ok || err != nil {
			t.Errorf("durante o setup, a porta fixa não reabriu a página: %v %v", ok, err)
		}
		<-reopened
		enrollTOTP(t, h, now)
		_, p := h.post("recovery", url.Values{"action": {"finish"}})
		if !strings.Contains(p, `<meta http-equiv="refresh" content="1;url=`) || !strings.Contains(p, "/seguir") || !strings.Contains(p, "O EnvGuard abre nesta janela em seguida") || strings.Contains(p, home) {
			t.Errorf("página final sem o redirecionamento para a home: %s", p)
		}
		if code, loc := seguir(h.page); code != http.StatusSeeOther || loc != home {
			t.Errorf("/seguir: %d %q", code, loc)
		}
	})
	if err != nil || !res.Follows {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	select {
	case <-asked:
	default:
		t.Fatal("a rota de seguir não perguntou pelo EnvGuard")
	}
	// Between the setup and the home: neither a second setup nor a home.
	if ok, err := askOpen(port, "wsl:Ubuntu"); ok || !errors.Is(err, instance.ErrFinishing) {
		t.Fatalf("depois do setup: %v %v", ok, err)
	}
	var out strings.Builder
	second := &Server{SinglePort: port, Install: "wsl:Ubuntu", Out: &out,
		Save:           func(keystore.Config) (string, error) { return "", errors.New("não deveria salvar") },
		CreateRecovery: func(string) (string, bool, error) { return "", false, nil },
		OpenBrowser:    func(string) error { t.Error("o segundo setup abriu uma página"); return nil },
	}
	if res, err := second.Run(context.Background()); res != nil || !errors.Is(err, ErrAlreadyOpen) || !strings.Contains(out.String(), "a configuração está terminando; tente em alguns segundos") {
		t.Fatalf("segundo setup: res=%+v err=%v saída=%q", res, err, out.String())
	}
}
