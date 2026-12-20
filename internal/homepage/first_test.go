package homepage

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// T161 (doc 06 §29.7): after the setup, the home of the same process answers
// on the fixed port the setup held (the same listener), opens no window of
// its own and gives its address only to the process (Ready). In "Perdi meu
// computador", its one-time address starts the opening of the vault as a
// click: the same window goes to the approval and back to Cofre with the
// result; loading it again only shows Cofre.
func TestHomeAfterSetupSameWindow(t *testing.T) {
	s, _, _ := setup(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	fixed := instance.ServeFixed(l, "windows")
	defer fixed.Close()
	if _, err := OpenExisting(port, "", "windows"); err != instance.ErrFinishing {
		t.Fatalf("antes da home: %v", err)
	}
	var waiting atomic.Bool
	waiting.Store(true)
	page, closeApproval := fakeApproval(t, &waiting)
	defer closeApproval()
	var runs atomic.Int32
	decided := make(chan struct{})
	reopened := make(chan string, 1)
	s.Out, s.Install, s.Fixed, s.SinglePort, s.NoOpen = io.Discard, "windows", fixed, port, true
	s.OpenBrowser = func(u string) error { reopened <- u; return nil }
	s.First = &FirstAction{Page: "/cofre", What: "abrir o cofre com a chave de recuperação", Run: func(w *Window) (string, error) {
		runs.Add(1)
		w.Open(page)
		<-decided
		return "Seus segredos voltaram. Agora tire o acesso do computador perdido.", nil
	}}
	type ready struct{ url, first string }
	readyc := make(chan ready, 1)
	s.Ready = func(u, first string) { readyc <- ready{u, first} }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	var r ready
	select {
	case r = <-readyc:
	case <-time.After(5 * time.Second):
		t.Fatal("a home não ficou pronta")
	}
	if !strings.HasPrefix(r.first, "/comecar/") || len(r.first) < len("/comecar/")+32 {
		t.Fatalf("endereço de uso único: %q", r.first)
	}
	select {
	case u := <-reopened:
		t.Fatalf("a home abriu uma janela própria: %s", u)
	default:
	}
	// The fixed port is the home's now, on the same listener; while the
	// one-time address was not used (the setup's window closed before it),
	// opening the home again goes there, so the recovery is never lost.
	if ok, err := OpenExisting(port, "/cofre", "windows"); !ok || err != nil {
		t.Fatalf("a porta fixa não é da home: %v %v", ok, err)
	}
	if u := <-reopened; u != r.url+r.first {
		t.Fatalf("reabriu %q", u)
	}

	c := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) (int, string, string) {
		t.Helper()
		resp, err := c.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header.Get("Location")
	}
	code, body, _ := get(r.url + r.first)
	if code != http.StatusOK || !strings.Contains(body, page) {
		t.Fatalf("o endereço de uso único não levou à aprovação (%d): %s", code, body)
	}
	// Loading it again (or a second tab) does not start it again.
	if code, _, loc := get(r.url + r.first); code != http.StatusSeeOther || !strings.HasSuffix(loc, "/cofre") {
		t.Fatalf("recarregar: %d %q", code, loc)
	}
	_, body, _ = get(r.url + "/cofre")
	if !strings.Contains(body, "abrir o cofre com a chave de recuperação") {
		t.Fatal("o Cofre não mostra a operação aberta")
	}
	waiting.Store(false)
	close(decided)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		code, _, loc := get(r.url + "/volta")
		if code != http.StatusSeeOther || !strings.Contains(loc, "/cofre") {
			t.Fatalf("volta: %d %q", code, loc)
		}
		if _, body, _ = get(r.url + "/cofre"); strings.Contains(body, "Agora tire o acesso do computador perdido") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("o Cofre não mostra o resultado")
		}
	}
	if code, _, _ := get(r.url + r.first); code != http.StatusSeeOther || runs.Load() != 1 {
		t.Fatalf("começou de novo: %d, %d vezes", code, runs.Load())
	}
	if ok, _ := OpenExisting(port, "/cofre", "windows"); !ok {
		t.Fatal("a porta fixa não respondeu")
	}
	if u := <-reopened; u != r.url+"/cofre" {
		t.Fatalf("depois de usado, reabriu %q", u)
	}
	// Another address under /comecar/ is not found.
	if code, _, _ := get(r.url + "/comecar/" + strings.Repeat("0", 32)); code != http.StatusNotFound {
		t.Fatalf("outro endereço: %d", code)
	}
}
