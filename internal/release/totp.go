package release

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// MaxCodeAttempts is how many wrong codes a single request tolerates before it is denied.
const MaxCodeAttempts = 3

// TOTP approves a request with a code from an authenticator app, typed on the local
// page. A browser-automation agent cannot read the phone, which closes residual X5.
type TOTP struct {
	Config      keystore.Config
	OpenBrowser func(url string) error
	Out         io.Writer
	Now         func() time.Time
	// LastStep returns the last time step already used to approve (read from the
	// audit log), so each code works once. Nil means none used.
	LastStep func() int64
	Continue Continuation
}

func (o *TOTP) Release(ctx context.Context, req *request.Request) (*Grant, error) {
	out := o.Out
	if out == nil {
		out = os.Stderr
	}
	nowFunc := o.Now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	timeoutSec := o.Config.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if o.Config.TOTPSecret == "" {
		return nil, fmt.Errorf("app autenticador não configurado; execute envguard setup")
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
		data.TOTP = true
		data.Error = errMsg
		data.AttemptsLeft = MaxCodeAttempts - attempts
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
		writeResultPage(w, http.StatusOK, "Pedido negado", de.Error())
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
		code := strings.ReplaceAll(strings.TrimSpace(r.PostFormValue("code")), " ", "")
		var last int64
		if o.LastStep != nil {
			last = o.LastStep()
		}
		step, ok := totp.Verify(o.Config.TOTPSecret, code, nowFunc(), last)
		if !ok {
			attempts++
			if attempts >= MaxCodeAttempts {
				de := &DenyError{Reason: "código do app autenticador incorreto (3 tentativas)"}
				finish(releaseOutcome{err: de})
				writeResultPage(w, http.StatusOK, "Pedido negado", de.Error())
				return
			}
			page(w, "Código incorreto ou já usado. Confira o app e tente de novo.")
			return
		}
		grant := &Grant{Method: keystore.MethodTOTP, Nonce: req.Hash(), TOTPStep: step, AuthTime: nowFunc()}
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
				writeResultPage(w, http.StatusInternalServerError, "Erro", "Erro ao continuar a operação: "+err.Error())
				return
			}
			finish(releaseOutcome{grant: grant, done: done})
			http.Redirect(w, r, path, http.StatusSeeOther)
			return
		}
		finish(releaseOutcome{grant: grant})
		writeResultPage(w, http.StatusOK, "Autorizado", "Autorizado. Pode fechar esta aba.")
	})

	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(l) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}()

	fmt.Fprintf(out, "EnvGuard: aprove ou negue no navegador: %s\n", approvalURL)
	openBrowser := o.OpenBrowser
	if openBrowser == nil {
		openBrowser = DefaultOpenBrowser
	}
	if err := openBrowser(approvalURL); err != nil {
		fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
	}
	return waitOutcome(ctx, outcomeCh, time.Duration(timeoutSec)*time.Second)
}
