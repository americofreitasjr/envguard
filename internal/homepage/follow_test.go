package homepage

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func followFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return p
}

func portFree(port int) bool {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// T205 and T300 (doc 06 §29.2 and §50, the old home): Atualizar asks for no
// approval; while it goes on, every page says so and does not offer
// Cancelar; the fixed port can be let go and taken again; once the new
// version serves (Follow), /volta goes there by a 303 and every page of the
// old secret address goes there by itself, without script.
func TestT205UpdateThenFollow(t *testing.T) {
	s, _, _ := setup(t)
	port := followFreePort(t)
	s.SinglePort = port
	oldWait := updateWait
	updateWait = 20 * time.Millisecond
	t.Cleanup(func() { updateWait = oldWait })
	next := "http://127.0.0.1:" + strconv.Itoa(port) + "/seguir/" + strings.Repeat("ab", 32)
	decided := make(chan struct{})
	s.Update = func() UpdateView { return UpdateView{Current: "0.4.0", Latest: "0.5.0", CanInstall: true} }
	s.UpdateInstall = func() (string, error) {
		<-decided
		s.Follow("https://evil.example/seguir/x", "x") // not local: ignored
		if n, _ := s.nextURL(); n != "" {
			t.Error("aceitou um endereço que não é deste computador")
		}
		s.Follow(next, "Atualizado para v0.5.0")
		return "Atualizado para v0.5.0.", nil
	}
	var mu sync.Mutex
	var opened []string
	u, stop := serve(t, s)
	defer stop()
	s.OpenBrowser = func(u string) error { mu.Lock(); opened = append(opened, u); mu.Unlock(); return nil }
	if s.FixedPort() != port {
		t.Fatalf("porta fixa = %d", s.FixedPort())
	}
	// Run takes the fixed port in its own goroutine: wait for it before
	// letting it go (on macOS and Windows the test got there first).
	for deadline := time.Now().Add(5 * time.Second); ; {
		s.follow.mu.Lock()
		held := s.follow.stop != nil
		s.follow.mu.Unlock()
		if held {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a home não pegou a porta fixa")
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.LetGoFixed()
	if !portFree(port) {
		t.Fatal("a porta fixa não ficou livre")
	}
	if err := s.TakeFixedAgain(); err != nil || portFree(port) {
		t.Fatalf("a porta fixa não voltou: %v", err)
	}

	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := noRedirect.PostForm(u+"/atualizacao/instalar", url.Values{"csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode >= 400 || strings.Contains(string(b), "Abrindo a aprovação") {
		t.Fatalf("Atualizar pediu aprovação (%d): %s", resp.StatusCode, b)
	}
	const underWay = "Em andamento: atualizar o EnvGuard."
	if body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK); !strings.Contains(body, underWay) || strings.Contains(body, "Cancelar essa operação") || strings.Contains(body, "Operação aberta") {
		t.Fatal("a página não disse que a atualização está em andamento")
	}
	if resp, err = noRedirect.PostForm(u+"/operacao/cancelar", url.Values{"csrf": {csrf}}); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK); !strings.Contains(body, underWay) {
		t.Fatal("a atualização foi cancelada no meio")
	}
	close(decided)
	r, err := noRedirect.Get(u + "/volta")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != next {
		t.Fatalf("volta = %d %q, esperado %q", r.StatusCode, r.Header.Get("Location"), next)
	}
	select {
	case <-s.Followed():
	case <-time.After(time.Second):
		t.Fatal("Followed não fechou")
	}
	for _, p := range []string{"/configuracao", "", "/projetos?q=x"} {
		pb, h := do(t, http.MethodGet, u+p, http.StatusOK)
		if !strings.Contains(pb, `<meta http-equiv="refresh" content="0;url=`+next+`">`) || !strings.Contains(pb, "Atualizado para v0.5.0") || strings.Contains(pb, "<script") {
			t.Fatalf("GET %q na home antiga: %s", p, pb)
		}
		if !strings.Contains(h.Get("Cache-Control"), "no-store") {
			t.Errorf("GET %q sem no-store", p)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(opened) != 0 {
		t.Fatalf("a home antiga abriu janela nova: %v", opened)
	}
}

func followServer(t *testing.T, port int) (*Server, chan string, *[]string, *sync.Mutex) {
	t.Helper()
	s, _, _ := setup(t)
	s.SinglePort = port
	s.FollowToken = strings.Repeat("0f", 32)
	s.FollowNotice = "Atualizado para v0.5.0."
	s.NoOpen = true
	s.Out = io.Discard
	ready := make(chan string, 1)
	s.Ready = func(u, _ string) { ready <- u }
	var mu sync.Mutex
	var opened []string
	s.OpenBrowser = func(u string) error { mu.Lock(); opened = append(opened, u); mu.Unlock(); return nil }
	return s, ready, &opened, &mu
}

func runFollow(t *testing.T, s *Server, ready chan string) (string, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Run(ctx); close(done) }()
	select {
	case u := <-ready:
		return u, func() { cancel(); <-done }
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("a home nova não serviu")
		return "", nil
	}
}

// T205 (doc 06 §29.2, the new home): it opens no window; /seguir/<token> on
// the fixed port works once, only by GET and with the right Host, and goes
// to Configuração of its secret address with "Atualizado para"; a wrong or
// reused token is 404.
func TestT205FollowTokenOnce(t *testing.T) {
	port := followFreePort(t)
	s, ready, opened, mu := followServer(t, port)
	home, stop := runFollow(t, s, ready)
	defer stop()
	fixed := "http://127.0.0.1:" + strconv.Itoa(port)
	get := func(path, host string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, fixed+path, nil)
		if host != "" {
			req.Host = host
		}
		r, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r
	}
	if r := get("/seguir/"+strings.Repeat("0e", 32), ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("token errado = %d", r.StatusCode)
	}
	if r := get("/seguir/"+s.FollowToken, "localhost:"+strconv.Itoa(port)); r.StatusCode != http.StatusForbidden {
		t.Fatalf("Host errado = %d", r.StatusCode)
	}
	if r, err := noRedirect.Post(fixed+"/seguir/"+s.FollowToken, "text/plain", nil); err != nil || r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %v %v", r, err)
	}
	r := get("/seguir/"+s.FollowToken, "")
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != home+"/configuracao" {
		t.Fatalf("seguir = %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	if r := get("/seguir/"+s.FollowToken, ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("token reusado = %d", r.StatusCode)
	}
	if b, _ := do(t, http.MethodGet, home+"/configuracao", http.StatusOK); !strings.Contains(b, "Atualizado para v0.5.0.") {
		t.Fatal("a home nova não disse que atualizou")
	}
	if b, _ := do(t, http.MethodGet, home+"/configuracao", http.StatusOK); strings.Contains(b, "Atualizado para v0.5.0.") {
		t.Fatal("o aviso aparece mais de uma vez")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*opened) != 0 {
		t.Fatalf("a home nova abriu janela: %v", *opened)
	}
}

// T205: nobody following within followWait, the new home opens its window
// by itself (never without a home), and the token stops working.
func TestT205FollowTimeoutOpensWindow(t *testing.T) {
	defer func(d time.Duration) { followWait = d }(followWait)
	followWait = 50 * time.Millisecond
	port := followFreePort(t)
	s, ready, opened, mu := followServer(t, port)
	home, stop := runFollow(t, s, ready)
	defer stop()
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(*opened) == 1 })
	mu.Lock()
	got := (*opened)[0]
	mu.Unlock()
	if got != home+"/configuracao" {
		t.Fatalf("abriu %q", got)
	}
	r, err := noRedirect.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/seguir/" + s.FollowToken)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("token depois do prazo = %d", r.StatusCode)
	}
}

// T205: the new version needs the fixed port; with it taken, it does not
// serve (and never asks the home there to open a window): the old home goes
// on.
func TestT205FollowNeedsFixedPort(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked := make(chan struct{}, 1)
	go func() {
		c, err := l.Accept()
		if err == nil {
			asked <- struct{}{}
			c.Close()
		}
	}()
	s, ready, _, _ := followServer(t, l.Addr().(*net.TCPAddr).Port)
	err = s.Run(context.Background())
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v", err)
	}
	select {
	case <-ready:
		t.Fatal("disse pronto sem a porta fixa")
	case <-asked:
		t.Fatal("pediu à home da porta fixa para abrir")
	default:
	}
}
