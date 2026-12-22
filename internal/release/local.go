package release

import (
	"context"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/request"
)

// localApproval serves the approval page on 127.0.0.1 and decides the request
// there, without an external provider: the authenticator app code (TOTP), a
// passkey (Passkey) or, inside the reauthentication window, the click alone
// (Confirm).
type localApproval struct {
	// host names the page: "127.0.0.1" (default) or "localhost", the only
	// name a passkey accepts (doc 06 §21.3). The server listens on 127.0.0.1
	// either way.
	host string
	// ready runs once the port is known, before the page is served.
	ready func(port int) error
	// login adds …/login: "Entrar com o Google" ends this page with
	// errUseLogin, and the caller hands the request to the login.
	login bool
	// retryFor, if set, says why an attempt failed, instead of retryMsg.
	retryFor    func(r *http.Request) string
	TimeoutSec  int
	OpenBrowser func(url string) error
	Out         io.Writer
	Now         func() time.Time
	Continue    Continuation
	// Notify shows the approval notice (doc 06 §19); see OIDC.Notify.
	Notify func(ctx context.Context, approvalURL string)
	// Back: see OIDC.Back.
	Back func(approvalURL string) string
	// decorate fills the mode-specific fields of the page.
	decorate func(d *approveData)
	// verify checks the approve form. No grant is a failed attempt, with
	// retryMsg, or with the retry's text; a retry marked free spends no
	// attempt (the code already used, doc 06 §29.6).
	verify func(r *http.Request, now time.Time) (*Grant, *retry)
	// maxAttempts > 0 denies the request after that many failed attempts.
	maxAttempts int
	retryMsg    string
	denyReason  string
}

// retry is a failed approve that says why: free spends no attempt; wait is
// how many seconds until the next code (the page counts them down).
type retry struct {
	msg  string
	wait int
	free bool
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
	if o.ready != nil {
		if err := o.ready(port); err != nil {
			l.Close()
			return nil, err
		}
	}
	host := o.host
	if host == "" {
		host = "127.0.0.1"
	}
	pathBase := "/a/" + pathID
	approvalURL := fmt.Sprintf("http://%s:%d%s", host, port, pathBase)
	csp := buildCSP("")
	back := func() string { return backTo(o.Back, approvalURL) }
	deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)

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

	page := func(w http.ResponseWriter, errMsg, want string) {
		data := pageData(req, pathID, csrf)
		data.Want = want
		if o.decorate != nil {
			o.decorate(&data)
		}
		setAuthWords(&data, req)
		data.Error = errMsg
		data.AttemptsLeft = o.maxAttempts - attempts
		data.Back = back()
		data.ExpiresSec = secondsLeft(deadline)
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
		writeNotFound(w)
	})
	mux.HandleFunc(pathBase, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		appwindow.NoteWindow(w, r)
		if decided {
			writeAnswered(w, r, back())
			return
		}
		want := r.URL.Query().Get("metodo")
		if want == methodList && r.URL.Query().Get("motivo") == "passkey" {
			want = methodListNoPasskey
		}
		page(w, "", want)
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
			writeAnswered(w, r, back())
			return
		}
		de := &DenyError{Reason: ReasonUser}
		finish(releaseOutcome{err: de})
		writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: deniedTitle(r), Message: denyText(de, req.Op), Back: back()})
	})
	if o.login {
		mux.HandleFunc(pathBase+"/login", func(w http.ResponseWriter, r *http.Request) {
			setHeaders(w)
			if !checkPost(w, r) {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if decided {
				writeAnswered(w, r, back())
				return
			}
			finish(releaseOutcome{err: errUseLogin})
			// In the home's window (doc 06 §27.3), the page goes back to the
			// home, which takes the login page in the same window.
			msg := "O login abre em outra janela."
			if back() != "" {
				msg = "O login abre nesta janela."
			}
			writeDecision(w, r, http.StatusOK, decision{Result: "login", Title: "Entrar com o Google", Message: msg, Back: back()})
		})
	}
	mux.HandleFunc(pathBase+"/approve", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if !checkPost(w, r) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if decided {
			writeAnswered(w, r, back())
			return
		}
		grant, again := o.verify(r, nowFunc())
		if again != nil && again.free {
			if wantsJSON(r) {
				writeJSON(w, http.StatusOK, decision{Result: "tentar", Message: again.msg, AttemptsLeft: o.maxAttempts - attempts, Wait: again.wait})
				return
			}
			page(w, again.msg, wantAfter(r))
			return
		}
		if grant == nil {
			attempts++
			if o.maxAttempts > 0 && attempts >= o.maxAttempts {
				de := &DenyError{Reason: o.denyReason}
				finish(releaseOutcome{err: de})
				writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: deniedTitle(r), Message: denyText(de, req.Op), Back: back()})
				return
			}
			msg := o.retryMsg
			if o.retryFor != nil {
				msg = o.retryFor(r)
			}
			if again != nil && again.msg != "" {
				msg = again.msg
			}
			if wantsJSON(r) {
				writeJSON(w, http.StatusOK, decision{Result: "tentar", Message: msg, AttemptsLeft: o.maxAttempts - attempts})
				return
			}
			page(w, msg, wantAfter(r))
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
				writeDecision(w, r, http.StatusInternalServerError, decision{Result: "erro", Title: "Erro", Message: "Erro ao continuar a operação: " + err.Error(), Back: back()})
				return
			}
			finish(releaseOutcome{grant: grant, done: done})
			writeDecision(w, r, http.StatusOK, decision{Result: "continuar", Next: path})
			return
		}
		finish(releaseOutcome{grant: grant})
		writeDecision(w, r, http.StatusOK, decision{Result: "autorizado", Title: "Autorizado", Message: approvedMsg, Back: back()})
	})

	server := &http.Server{Handler: instance.Mark(mux)}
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

// wantAfter is the method the page shows again after a wrong answer: the
// code field, when a code was typed (doc 06 §39.4).
func wantAfter(r *http.Request) string {
	if r.PostFormValue("code") != "" {
		return methodCode
	}
	return ""
}
