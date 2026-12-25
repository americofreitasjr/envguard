package release

import (
	"context"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/formkey"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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
	// lost adds …/perdi, which ends this page with errLostPhone.
	lost bool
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
	// secret is a field of the approve form read as bytes, never as a string
	// (the recovery key, doc 06 §45); verify takes it with pastedKey.
	secret string
	// remote, if set, decides in the background while the page waits (the
	// phone, doc 06 §39.5): a grant approves, (nil, nil) denies, an error
	// leaves the decision to the page. The page asks …/estado and follows
	// the decision.
	remote func(ctx context.Context) (*Grant, error)
	// remoteNow starts remote with the page; otherwise it starts when the
	// page shows its method (?metodo=celular), so the phone is not called
	// for a request the person approves on the computer.
	remoteNow bool
	// quiet > 0, with remoteNow: no page and no notice on the computer until
	// quiet passes or the remote fails; phones is who was asked.
	quiet  time.Duration
	phones string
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
	// byRemote: the decision came from the phone; the outcome waits until
	// the page took it from …/estado (or 3 s), so the server is still up
	// when the page asks.
	// With no page open (doc 06 §43), there is nobody to wait for.
	byRemote := false
	var opened atomic.Bool
	opened.Store(o.quiet <= 0)
	delivered := make(chan struct{})
	var deliverOnce sync.Once
	finish := func(oc releaseOutcome) {
		decided = true
		if !byRemote || !opened.Load() {
			outcomeCh <- oc
			return
		}
		go func() {
			t := time.NewTimer(3 * time.Second)
			defer t.Stop()
			select {
			case <-delivered:
			case <-t.C:
			}
			outcomeCh <- oc
		}()
	}
	// final is the decision taken away from the page (by the phone), for
	// …/estado to hand to it.
	var final *decision
	// remoteNote says, on the page, why the phone cannot answer (doc 06 §49.3).
	remoteNote := ""
	var startRemote func()

	render := func(w http.ResponseWriter, data approveData, errMsg string) {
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
	page := func(w http.ResponseWriter, errMsg, want string) {
		data := pageData(req, pathID, csrf)
		data.Want = want
		render(w, data, errMsg)
	}
	// pageResent is the phone's view after Mandar de novo, saying so.
	pageResent := func(w http.ResponseWriter, want string, resent bool) {
		data := pageData(req, pathID, csrf)
		data.Want = want
		data.Resent = resent
		render(w, data, remoteNote) // mu is held
	}
	checkPost := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return false
		}
		if o.secret != "" {
			pasted, err := formkey.Read(r, o.secret)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return false
			}
			*r = *r.WithContext(context.WithValue(r.Context(), pastedCtx{}, pasted))
		} else if err := r.ParseForm(); err != nil {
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
		opened.Store(true)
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
		if want == methodPhone {
			startRemote()
		}
		resent := want == methodPhone && r.URL.Query().Get("reenviado") == "1"
		if want == methodList && r.URL.Query().Get("motivo") == "passkey" {
			want = methodListNoPasskey
		}
		pageResent(w, want, resent)
	})
	mux.HandleFunc(pathBase+notifyStatusSuffix, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		mu.Lock()
		waiting, d, note := !decided, final, remoteNote
		mu.Unlock()
		writeStatus(w, r, waiting, d, note)
		if d != nil {
			deliverOnce.Do(func() { close(delivered) })
		}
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
	// pass hands the request to another flow, that opens its own page: in the
	// home's window (doc 06 §27.3), the page goes back to the home, which takes
	// the next page in the same window.
	pass := func(to error, title, elsewhere, here string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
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
			finish(releaseOutcome{err: to})
			msg := elsewhere
			if back() != "" {
				msg = here
			}
			writeDecision(w, r, http.StatusOK, decision{Result: "login", Title: title, Message: msg, Back: back()})
		}
	}
	if o.login {
		mux.HandleFunc(pathBase+"/login", pass(errUseLogin, "Entrar com o Google", "O login abre em outra janela.", "O login abre nesta janela."))
	}
	if o.lost {
		mux.HandleFunc(pathBase+"/perdi", pass(errLostPhone, "Perdi o celular", "O QR para o celular abre em outra janela.", "O QR para o celular abre nesta janela."))
	}
	// accept ends the request with grant (with mu held): the operation
	// continues on the page, or the request is approved.
	accept := func(grant *Grant) (int, decision) {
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
				return http.StatusInternalServerError, decision{Result: "erro", Title: "Erro", Message: "Erro ao continuar a operação: " + err.Error(), Back: back()}
			}
			finish(releaseOutcome{grant: grant, done: done})
			return http.StatusOK, decision{Result: "continuar", Next: path}
		}
		finish(releaseOutcome{grant: grant})
		return http.StatusOK, decision{Result: "autorizado", Title: "Autorizado", Message: approvedMsg, Back: back()}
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
		status, d := accept(grant)
		writeDecision(w, r, status, d)
	})
	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	// Mandar de novo (doc 06 §40.3): the phone's notice goes once more.
	again := make(chan struct{}, 1)
	rctx = context.WithValue(rctx, resendKey{}, (<-chan struct{})(again))
	if o.remote != nil {
		mux.HandleFunc(pathBase+"/reenviar", func(w http.ResponseWriter, r *http.Request) {
			setHeaders(w)
			if !checkPost(w, r) {
				return
			}
			mu.Lock()
			isDecided := decided
			mu.Unlock()
			if isDecided {
				writeAnswered(w, r, back())
				return
			}
			startRemote()
			select {
			case again <- struct{}{}:
			default:
			}
			http.Redirect(w, r, pathBase+"?metodo="+methodPhone+"&reenviado=1", http.StatusSeeOther)
		})
	}
	var remoteOnce sync.Once
	remoteFailed := make(chan struct{})
	var failOnce sync.Once
	failRemote := func() { failOnce.Do(func() { close(remoteFailed) }) }
	rctx = context.WithValue(rctx, noNoticeKey{}, failRemote)
	rctx = context.WithValue(rctx, relayDownKey{}, func(err error) {
		mu.Lock()
		remoteNote = err.Error() + " Use outro método, se tiver, ou troque o retransmissor na Configuração."
		mu.Unlock()
		failRemote()
	})
	startRemote = func() {
		if o.remote == nil {
			return
		}
		remoteOnce.Do(func() {
			go func() {
				g, err := o.remote(rctx)
				if err != nil {
					failRemote()
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if decided {
					return
				}
				byRemote = true
				if g == nil {
					de := &DenyError{Reason: ReasonPhone}
					finish(releaseOutcome{err: de})
					final = &decision{Result: "negado", Title: "Negado", Message: denyText(de, req.Op), Back: back()}
					return
				}
				_, d := accept(g)
				final = &d
			}()
		})
	}
	if o.remoteNow {
		startRemote()
	}

	server := &http.Server{Handler: instance.Mark(mux)}
	go func() { _ = server.Serve(l) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}()

	openBrowser := o.OpenBrowser
	if openBrowser == nil {
		openBrowser = DefaultOpenBrowser
	}
	show := func() {
		opened.Store(true)
		if err := openBrowser(approvalURL); err != nil {
			fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
		}
	}
	if o.quiet > 0 {
		// Only the phone (doc 06 §43): the page is served, and opens by
		// itself when something leaves the happy path.
		fmt.Fprintf(out, "EnvGuard: aprove no celular (%s). Para ver no computador: %s\n", o.phones, approvalURL)
		qctx, qcancel := context.WithCancel(ctx)
		shown := make(chan struct{})
		defer func() { qcancel(); <-shown }()
		go func() {
			defer close(shown)
			t := time.NewTimer(o.quiet)
			defer t.Stop()
			select {
			case <-qctx.Done():
				return
			case <-remoteFailed:
				mu.Lock()
				note := remoteNote
				mu.Unlock()
				if note == "" {
					note = "o aviso não chegou ao celular"
				}
				fmt.Fprintf(out, "EnvGuard: %s; abrindo no computador.\n", strings.TrimSuffix(note, "."))
			case <-t.C:
				fmt.Fprintln(out, "EnvGuard: ainda sem resposta do celular; abrindo também no computador.")
			}
			if qctx.Err() == nil {
				show()
			}
		}()
		return waitOutcome(ctx, outcomeCh, time.Duration(timeoutSec)*time.Second)
	}
	fmt.Fprintf(out, "EnvGuard: aprove ou negue no navegador: %s\n", approvalURL)
	stopNotice := startNotice(ctx, o.Notify, approvalURL)
	defer stopNotice()
	show()
	return waitOutcome(ctx, outcomeCh, time.Duration(timeoutSec)*time.Second)
}

// wantAfter is the method the page shows again after a wrong answer: the
// code field, when a code was typed (doc 06 §39.4).
func wantAfter(r *http.Request) string {
	if r.PostFormValue("code") != "" {
		return methodCode
	}
	if len(pastedKey(r)) > 0 && r.PostFormValue("passkey") == "" {
		return methodRecovery
	}
	return ""
}

// pastedCtx carries the secret field of the form.
type pastedCtx struct{}

func pastedKey(r *http.Request) []byte {
	b, _ := r.Context().Value(pastedCtx{}).([]byte)
	return b
}

func wipeKey(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
