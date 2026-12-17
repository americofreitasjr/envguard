package release

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/request"
)

// localApproval serves the approval page on 127.0.0.1 and decides the request
// there, without an external provider: the authenticator app code (TOTP) or,
// inside the reauthentication window, the click alone (Confirm).
type localApproval struct {
	TimeoutSec  int
	OpenBrowser func(url string) error
	Out         io.Writer
	Now         func() time.Time
	Continue    Continuation
	// Notify shows the approval notice (doc 06 §19); see OIDC.Notify.
	Notify func(ctx context.Context, approvalURL string)
	// decorate fills the mode-specific fields of the page.
	decorate func(d *approveData)
	// verify checks the approve form. ok=false counts as a failed attempt.
	verify func(r *http.Request, now time.Time) (g *Grant, ok bool)
	// maxAttempts > 0 denies the request after that many failed attempts.
	maxAttempts int
	retryMsg    string
	denyReason  string
}

func (o *localApproval) run(ctx context.Context, req *request.Request) (*Grant, error) {
	out := o.Out
	if out == nil {
		out = os.Stderr
	}
	nowFunc := o.Now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	timeoutSec := o.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	pathID, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	pathBase := "/a/" + pathID
	approvalURL := fmt.Sprintf("http://127.0.0.1:%d%s", port, pathBase)
	csp := buildCSP("")

	mux := http.NewServeMux()
	setHeaders := func(w http.ResponseWriter) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", csp)
	}

	var mu sync.Mutex
	decided := false
	attempts := 0
	outcomeCh := make(chan releaseOutcome, 1)
	finish := func(oc releaseOutcome) { decided = true; outcomeCh <- oc }

	page := func(w http.ResponseWriter, errMsg string) {
		data := pageData(req, pathID, csrf)
		if o.decorate != nil {
			o.decorate(&data)
		}
		data.Error = errMsg
		data.AttemptsLeft = o.maxAttempts - attempts
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = approveTmpl.Execute(w, data)
	}
	checkPost := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return false
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return false
		}
		if !constantTimeEqual(r.PostFormValue("csrf"), csrf) {
			w.WriteHeader(http.StatusForbidden)
			return false
		}
		return true
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc(pathBase, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		page(w, "")
	})
	mux.HandleFunc(pathBase+notifyStatusSuffix, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		mu.Lock()
		waiting := !decided
		mu.Unlock()
		writeStatus(w, r, waiting)
	})
	mux.HandleFunc(pathBase+"/deny", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if !checkPost(w, r) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if decided {
			w.WriteHeader(http.StatusConflict)
			return
		}
		de := &DenyError{Reason: "negado pelo usuário"}
		finish(releaseOutcome{err: de})
		writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: deniedTitle(r), Message: denyText(de)})
	})
	mux.HandleFunc(pathBase+"/approve", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if !checkPost(w, r) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if decided {
			w.WriteHeader(http.StatusConflict)
			return
		}
		grant, ok := o.verify(r, nowFunc())
		if !ok {
			attempts++
			if o.maxAttempts > 0 && attempts >= o.maxAttempts {
				de := &DenyError{Reason: o.denyReason}
				finish(releaseOutcome{err: de})
				writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: deniedTitle(r), Message: denyText(de)})
				return
			}
			if wantsJSON(r) {
				writeJSON(w, http.StatusOK, decision{Result: "tentar", Message: o.retryMsg, AttemptsLeft: o.maxAttempts - attempts})
				return
			}
			page(w, o.retryMsg)
			return
		}
		grant.Nonce = req.Hash()
		if o.Continue != nil {
			base := "/e/" + pathID
			mount := func(pattern string, h http.HandlerFunc) {
				mux.HandleFunc(base+pattern, func(w http.ResponseWriter, r *http.Request) {
					setHeaders(w)
					h(w, r)
				})
			}
			path, done, err := o.Continue(ctx, grant, mount, base)
			if err != nil {
				finish(releaseOutcome{err: err})
				writeDecision(w, r, http.StatusInternalServerError, decision{Result: "erro", Title: "Erro", Message: "Erro ao continuar a operação: " + err.Error()})
				return
			}
			finish(releaseOutcome{grant: grant, done: done})
			writeDecision(w, r, http.StatusOK, decision{Result: "continuar", Next: path})
			return
		}
		finish(releaseOutcome{grant: grant})
		writeDecision(w, r, http.StatusOK, decision{Result: "autorizado", Title: "Autorizado", Message: approvedMsg})
	})

	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(l) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}()

	fmt.Fprintf(out, "EnvGuard: aprove ou negue no navegador: %s\n", approvalURL)
	stopNotice := startNotice(ctx, o.Notify, approvalURL)
	defer stopNotice()
	openBrowser := o.OpenBrowser
	if openBrowser == nil {
		openBrowser = DefaultOpenBrowser
	}
	if err := openBrowser(approvalURL); err != nil {
		fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
	}
	return waitOutcome(ctx, outcomeCh, time.Duration(timeoutSec)*time.Second)
}
