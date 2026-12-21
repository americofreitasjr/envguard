package homepage

import (
	"context"
	"crypto/subtle"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/webui"
)

// A versão nova abre na mesma janela (doc 06 §29.2, decisão 62 mudada em
// 20/12/2026). After Atualizar, the old home starts the new version apart
// from itself and hands it the window:
//
//   - the old home lets go of the fixed port (LetGoFixed) before starting the
//     new one, which takes it; the old one's secret address keeps serving;
//   - the new home learns a one-time token from the old process (never from
//     a page) and answers GET /seguir/<token> on the fixed port once, within
//     followWait, with a 303 to its own secret address: that address never
//     leaves the new process;
//   - the old home's way back (/volta) and every page of its secret address
//     then go to /seguir/<token> (Follow); once the window went there, the old
//     home closes (Followed).
//
// Nobody following within followWait, the new home opens its window by
// itself, so that there is always a home.

// followWait is how long the token of the new home is valid; past it, the
// new home opens its window by itself.
var followWait = 2 * time.Minute

type followState struct {
	mu   sync.Mutex
	ctx  context.Context // Run's: a fixed port taken again ends with it
	port int             // the fixed port of this home; 0 without one
	home string          // the home's secret address
	stop func()          // lets go of the fixed port held now; nil: none
	// next is where the window goes after an update (old home), and title
	// what its last page says.
	next, title  string
	followed     chan struct{}
	followedOnce sync.Once
	used         atomic.Bool // new home: the token was used or expired
}

func (f *followState) followedCh() chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.followed == nil {
		f.followed = make(chan struct{})
	}
	return f.followed
}

// holdSingle serves "open the page again" (and /seguir) on l until ctx ends
// or LetGoFixed.
func (s *Server) holdSingle(ctx context.Context, l net.Listener, home string) {
	c, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.serveSingle(c, l, home); close(done) }()
	var once sync.Once
	s.follow.mu.Lock()
	s.follow.stop = func() { once.Do(func() { cancel(); <-done }) }
	s.follow.mu.Unlock()
}

// LetGoFixed frees the fixed port of this home, so that the new version
// takes it; the secret address keeps serving. Returns once the port is free.
func (s *Server) LetGoFixed() {
	s.follow.mu.Lock()
	stop := s.follow.stop
	s.follow.stop = nil
	s.follow.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// TakeFixedAgain listens again on the fixed port after LetGoFixed, when the
// new version did not start: this home goes on as the home of the
// installation.
func (s *Server) TakeFixedAgain() error {
	f := &s.follow
	f.mu.Lock()
	port, home, ctx, held := f.port, f.home, f.ctx, f.stop != nil
	f.mu.Unlock()
	if port <= 0 || held || ctx == nil {
		return nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	s.holdSingle(ctx, l, home)
	return nil
}

// FixedPort is the fixed port of this home, 0 without one (or before Run).
func (s *Server) FixedPort() int {
	s.follow.mu.Lock()
	defer s.follow.mu.Unlock()
	return s.follow.port
}

// Follow makes the old home's window go to next, the new version's
// /seguir/<token>: /volta redirects there and every page of the secret
// address says title and goes there by itself. Only a local address.
func (s *Server) Follow(next, title string) {
	if !release.LocalPage(next) {
		return
	}
	s.follow.mu.Lock()
	s.follow.next, s.follow.title = next, title
	s.follow.mu.Unlock()
}

// Followed is closed once the window was sent to the address of Follow.
func (s *Server) Followed() <-chan struct{} { return s.follow.followedCh() }

func (s *Server) nextURL() (string, string) {
	s.follow.mu.Lock()
	defer s.follow.mu.Unlock()
	return s.follow.next, s.follow.title
}

func (s *Server) markFollowed() {
	ch := s.follow.followedCh()
	s.follow.followedOnce.Do(func() { close(ch) })
}

// followOr serves h until Follow; then every request of the secret address
// goes to the new version: /volta by a 303, the pages by a page that goes
// there by itself (meta refresh, no script).
func (s *Server) followOr(host, base string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next, title := s.nextURL()
		if next == "" || r.Host != host || (r.URL.Path != base && !strings.HasPrefix(r.URL.Path, base+"/")) {
			h.ServeHTTP(w, r)
			return
		}
		setHeaders(w)
		// A request of a script (X-EnvGuard) is not the window going there.
		if r.Method == http.MethodGet && r.Header.Get(singleHeader) == "" {
			s.markFollowed()
		}
		if r.Method == http.MethodGet && r.URL.Path == base+"/volta" {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = followTmpl.Execute(w, struct{ Title, Next string }{title, next})
	})
}

var followTmpl = template.Must(template.New("follow").Funcs(webui.Funcs()).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta http-equiv="refresh" content="0;url={{.Next}}"><title>EnvGuard · {{.Title}}</title>` + appwindow.HeadTags + `
<style>{{egStyle}}</style></head>
<body><main class="solo"><div class="card"><h1>{{.Title}}</h1><p class="hint">Abrindo a versão nova nesta janela…</p><p><a class="btn primary" href="{{.Next}}">Abrir a versão nova</a></p></div></main></body></html>`))

// seguir is GET /seguir/<token> on the fixed port of the new version: once,
// within followWait, with the token the old process gave, it goes to
// Configuração with FollowNotice. Any other token, a second use or another
// Host: 404 or 403, without saying why.
func (s *Server) seguir(host, home string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		got := strings.TrimPrefix(r.URL.Path, "/seguir/")
		want := s.FollowToken
		if want == "" || len(got) != len(want) || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 || !s.follow.used.CompareAndSwap(false, true) {
			http.NotFound(w, r)
			return
		}
		s.followNotice()
		http.Redirect(w, r, home+"/configuracao", http.StatusSeeOther)
	}
}

// followNotice shows FollowNotice once, on the next page.
func (s *Server) followNotice() {
	if s.FollowNotice == "" {
		return
	}
	s.mu.Lock()
	s.result = &actionResult{msg: s.FollowNotice}
	s.mu.Unlock()
}

// followTimeout opens the window of the new version by itself when the old
// home's window did not come within followWait.
func (s *Server) followTimeout(ctx context.Context, home string, wait time.Duration) {
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return
	case <-t.C:
	}
	if !s.follow.used.CompareAndSwap(false, true) {
		return
	}
	s.followNotice()
	if s.OpenBrowser != nil {
		if err := s.OpenBrowser(home + "/configuracao"); err != nil {
			fmt.Fprintf(s.out(), "Aviso: não foi possível abrir o navegador: %v\n", err)
		}
	}
}
