package instance

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A porta fixa passa do setup para a home (doc 06 §29.7). The setup and the
// home of an installation answer "open the page again" on its fixed port
// (§20.5). When the setup goes on to the home in the same process, the port
// must never be free, not even for an instant: another program that took it
// would get the home's secret address from the next `envguard` (the attack of
// R30). So the process listens once and keeps the listener and its server to
// the end; only the handler changes: the setup's, then "finishing", then the
// home's.

// FinishingReply is the answer of the fixed port between the end of the setup
// and the home: a code of its own, apart from the home's ("envguard-home"),
// so that a second `envguard` neither opens a second setup nor a second home.
const FinishingReply = "envguard-terminando"

// ErrFinishing is what a second `envguard` says while the setup is ending.
var ErrFinishing = errors.New("a configuração está terminando; tente em alguns segundos")

// Fixed is the fixed port held by one process from the setup to the end of
// the home.
type Fixed struct {
	l   net.Listener
	srv *http.Server
	mu  sync.RWMutex
	h   http.Handler
}

// ListenFixed listens on the fixed port (127.0.0.1 only). Until a handler is
// set, it answers as Finishing(install).
func ListenFixed(port int, install string) (*Fixed, error) {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	return ServeFixed(l, install), nil
}

// ServeFixed is ListenFixed on a listener already open (tests).
func ServeFixed(l net.Listener, install string) *Fixed {
	f := &Fixed{l: l}
	f.h = Finishing(l.Addr().String(), install)
	f.srv = &http.Server{Handler: http.HandlerFunc(f.serve), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = f.srv.Serve(l) }()
	return f
}

func (f *Fixed) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.RLock()
	h := f.h
	f.mu.RUnlock()
	h.ServeHTTP(w, r)
}

// Handle makes h answer the fixed port from now on, without closing it.
func (f *Fixed) Handle(h http.Handler) {
	f.mu.Lock()
	f.h = h
	f.mu.Unlock()
}

// Addr is the port's address ("127.0.0.1:47613"), the Host the handlers check.
func (f *Fixed) Addr() string { return f.l.Addr().String() }

// Close frees the port, at the end of the process's home.
func (f *Fixed) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = f.srv.Shutdown(ctx)
	_ = f.l.Close()
}

// Finishing answers /abrir while the setup ends and the home starts: 503 with
// FinishingReply for this installation, 409 for another (which opens its
// own), as the setup and the home do. host is the port's address.
func Finishing(host, install string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/abrir" || r.Method != http.MethodPost || r.Host != host || r.Header.Get("X-EnvGuard") != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.PostFormValue("i") != install {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, "envguard-home\n"+install)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, FinishingReply+"\n"+install)
	})
}

// IsFinishing tells whether an answer of /abrir says the setup of install is
// ending (Finishing).
func IsFinishing(status int, body []byte, install string) bool {
	return status == http.StatusServiceUnavailable && strings.TrimSpace(string(body)) == FinishingReply+"\n"+install
}
