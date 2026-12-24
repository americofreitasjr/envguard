package release

import (
	"context"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/webui"
)

// errUseLogin ends a passkey page when the person picks "Entrar com o Google".
var errUseLogin = errors.New("aprovação passada para o login")

// passkeyButton is one button of the approval page: the passkeys of one kind.
type passkeyButton struct {
	Label   string
	Kind    string
	Options string // publicKey options for navigator.credentials.get (JSON)
}

// ComputerPasskeyName is how this computer confirms a passkey: Windows Hello
// (Windows and the WSL, whose browser is the Windows one), Touch ID (Mac).
func ComputerPasskeyName() string {
	switch {
	case runtime.GOOS == "darwin":
		return "Touch ID"
	case runtime.GOOS == "windows", install.Current().WSL:
		return "Windows Hello"
	}
	return "a passkey deste computador"
}

// PasskeyButtonLabel is the text of the button of a kind (doc 06 §21.3).
func PasskeyButtonLabel(kind string) string {
	switch kind {
	case keystore.PasskeyPhone:
		return "Aprovar com o celular"
	case keystore.PasskeyKey:
		return "Aprovar com a chave física"
	}
	return "Aprovar com " + ComputerPasskeyName()
}

// Passkey approves a request with a registered passkey (doc 06 §21.3) on a
// page at http://localhost:<port>. The challenge is the request hash, like
// the nonce of the login, and user verification is required. The method
// configured stays as the alternative: the authenticator app code on the same
// page, or the Google login (Login), in its own page.
type Passkey struct {
	Config      keystore.Config
	UserID      []byte
	OpenBrowser func(url string) error
	Out         io.Writer
	Now         func() time.Time
	// LastStep: see TOTP.LastStep (the code alternative).
	LastStep func() int64
	Continue Continuation
	// Notify shows the approval notice (doc 06 §19).
	Notify func(ctx context.Context, approvalURL string)
	// Login takes the request when the person picks "Entrar com o Google";
	// nil when the method configured is the authenticator app.
	Login Releaser
	// Back: see OIDC.Back.
	Back func(approvalURL string) string
	// Phone asks the paired phones (doc 06 §39.5); nil without phones.
	Phone PhoneAsker
	// Quiet > 0: a command of the terminal is asked on the phone alone, and
	// the page opens only after Quiet without an answer, or when the notice
	// was not sent (doc 06 §43).
	Quiet time.Duration
	// Recovery, if set, also accepts the recovery key: it checks the text
	// pasted, and its error is what the page says. Only for pairing a new
	// phone (doc 06 §45) and for Perdi o celular (§46), where it is the only
	// method and RecoveryNote a warning above the field.
	Recovery     func(pasted []byte) error
	RecoveryNote string
	// Lost, if set, puts Perdi o celular on the page that waits for the
	// phone: it takes the place of this request, and its error ends it.
	Lost func(ctx context.Context) error
}

// errLostPhone ends the page when the person goes on with Perdi o celular.
var errLostPhone = errors.New("aprovação passada para a troca do celular")

// lostView is the address (?metodo=…) of the explanation of Perdi o celular.
const lostView = "perdi"

// MethodRecovery marks an approval by the recovery key.
const MethodRecovery = "recuperacao"

// PhoneAsker sends the request to the paired phones and waits until ctx
// ends: a grant approves, (nil, nil) is "Não fui eu", an error leaves the
// request to the page.
type PhoneAsker func(ctx context.Context, req *request.Request, expires time.Time) (*Grant, error)

func (o *Passkey) Release(ctx context.Context, req *request.Request) (*Grant, error) {
	phones := o.Phone != nil && len(o.Config.Phones) > 0
	if len(o.Config.Passkeys) == 0 && !phones && o.Recovery == nil {
		return nil, errors.New("nenhuma passkey cadastrada")
	}
	challenge, err := hex.DecodeString(req.Hash())
	if err != nil {
		return nil, err
	}
	code := o.Config.Method == keystore.MethodTOTP && o.Config.TOTPSecret != ""
	var login *passkey.Login
	la := &localApproval{
		host:        "localhost",
		TimeoutSec:  o.Config.TimeoutSec,
		OpenBrowser: o.OpenBrowser,
		Out:         o.Out,
		Now:         o.Now,
		Continue:    o.Continue,
		Notify:      o.Notify,
		Back:        o.Back,
		login:       o.Login != nil,
		lost:        o.Lost != nil && phones,
		ready: func(port int) error {
			if len(o.Config.Passkeys) == 0 {
				return nil
			}
			var err error
			login, err = passkey.NewLogin(passkey.Origin(port), o.UserID, o.Config.Passkeys, challenge)
			return err
		},
		decorate: func(d *approveData) {
			if login != nil {
				d.Passkeys = passkeyButtons(o.Config, login)
			}
			if phones {
				d.Phones = phoneNames(o.Config.Phones)
			}
			d.PasskeyCode = code
			d.PasskeyLogin = o.Login != nil
			d.Recovery = o.Recovery != nil
			d.RecoveryNote = o.RecoveryNote
			d.Lost = o.Lost != nil && phones
			d.LostView = d.Lost && d.Want == lostView
			chooseMethod(d, o.Config)
		},
		verify: func(r *http.Request, now time.Time) (*Grant, *retry) {
			if answer := r.PostFormValue("passkey"); answer != "" && login != nil {
				p, err := login.Verify([]byte(answer))
				if err != nil {
					return nil, nil
				}
				return &Grant{Method: keystore.MethodPasskey, PasskeyKind: p.Kind, PasskeyName: p.Name, AuthTime: now}, nil
			}
			if pasted := pastedKey(r); len(pasted) > 0 {
				defer wipeKey(pasted)
				if o.Recovery == nil {
					return nil, nil
				}
				if err := o.Recovery(pasted); err != nil {
					return nil, &retry{msg: err.Error()}
				}
				return &Grant{Method: MethodRecovery, AuthTime: now}, nil
			}
			if !code {
				return nil, nil
			}
			// The code as the alternative to the passkey follows the same
			// control of use (doc 06 §29.6).
			return checkCode(o.Config.TOTPSecret, r.PostFormValue("code"), now, o.LastStep)
		},
		maxAttempts: MaxCodeAttempts,
		retryFor: func(r *http.Request) string {
			if r.PostFormValue("passkey") != "" {
				return "A passkey não foi aceita. Tente de novo."
			}
			if wantAfter(r) == methodRecovery {
				return "Cole a chave de recuperação."
			}
			return wrongCodeMsg
		},
		denyReason: "passkey ou código recusados (3 tentativas)",
	}
	if o.Recovery != nil {
		la.secret = "recuperacao"
		la.denyReason = "confirmação recusada (3 tentativas)"
	}
	if phones {
		la.remote = func(ctx context.Context) (*Grant, error) {
			return o.Phone(ctx, req, time.Now().Add(time.Duration(timeoutOr(o.Config.TimeoutSec))*time.Second))
		}
		la.remoteNow = o.Config.DefaultMethod == keystore.DefaultPhone || len(o.Config.Passkeys) == 0
		if la.remoteNow && o.Continue == nil && quiet(req) {
			la.quiet, la.phones = o.Quiet, phoneNames(o.Config.Phones)
		}
	}
	g, err := la.run(ctx, req)
	if errors.Is(err, errUseLogin) && o.Login != nil {
		return o.Login.Release(ctx, req)
	}
	if errors.Is(err, errLostPhone) && o.Lost != nil {
		return nil, o.Lost(ctx)
	}
	return g, err
}

// passkeyButtons: one button per kind, the preferred one's kind first.
func passkeyButtons(cfg keystore.Config, login *passkey.Login) []passkeyButton {
	first := ""
	if p, ok := cfg.Preferred(); ok {
		first = p.Kind
	}
	kinds := []string{first}
	for _, k := range passkey.Kinds {
		if k != first {
			kinds = append(kinds, k)
		}
	}
	var out []passkeyButton
	for _, k := range kinds {
		// Options fails for a kind without passkeys: no button.
		if opts, err := login.Options(k); err == nil {
			out = append(out, passkeyButton{Label: PasskeyButtonLabel(k), Kind: k, Options: opts})
		}
	}
	return out
}

// ---------------------------------------------------------------- registration

//go:embed passkey_register.html
var registerHTML string

var registerTmpl = template.Must(template.New("passkey").Funcs(webui.Funcs()).Parse(registerHTML))

type registerData struct {
	Back           string
	Action, Cancel string
	Csrf           string
	Options        string
	Kind, Name     string
	Label          string
	Computer       bool
	Error          string
}

// PasskeyRegistration is what the registration continuation needs.
type PasskeyRegistration struct {
	UserID   []byte
	Existing []keystore.Passkey
	Kind     string
	Name     string
	Now      func() time.Time
	// Save keeps the new passkey (in the file of this computer); an error
	// shows on the page and nothing is kept.
	Save func(keystore.Passkey) error
	// Timeout ends the registration page; default 5 minutes.
	Timeout time.Duration
	// Back, when set, gives the home's address once the approval is given,
	// when the registration came in the home's window (doc 06 §29.2): at the
	// end, the page goes there instead of closing. It comes from the process
	// that asked, never from the page; only a local page is accepted.
	Back func() string
}

// ErrPasskeyCanceled: the registration page was canceled.
var ErrPasskeyCanceled = errors.New("cadastro da passkey cancelado")

// RegisterPasskey is the continuation that registers a passkey after the
// method already configured approved it (doc 06 §21.2): the registration page
// exists only behind that approval, so a program that calls WebAuthn on an
// approval page has nowhere to send a passkey of its own. The page must be on
// localhost (TOTP.Localhost, OIDC.ContinueOnLocalhost).
func RegisterPasskey(pr PasskeyRegistration) Continuation {
	return func(ctx context.Context, _ *Grant, mount Mount, base string) (string, <-chan error, error) {
		csrf, err := randomHex(32)
		if err != nil {
			return "", nil, err
		}
		now := pr.Now
		if now == nil {
			now = time.Now
		}
		timeout := pr.Timeout
		if timeout <= 0 {
			timeout = 5 * time.Minute
		}
		done := make(chan error, 1)
		back := ""
		if pr.Back != nil && LocalPage(pr.Back()) {
			back = pr.Back()
		}
		var mu sync.Mutex
		var reg *passkey.Registration
		var regPort int
		finished := false
		attempts := 0
		finish := func(err error) {
			if !finished {
				finished = true
				done <- err
			}
		}
		timer := time.AfterFunc(timeout, func() {
			mu.Lock()
			defer mu.Unlock()
			finish(ErrExpired)
		})
		go func() {
			<-ctx.Done()
			mu.Lock()
			defer mu.Unlock()
			finish(ctx.Err())
		}()
		// localPort is the port the connection came in on, from the server
		// itself (not from the Host header).
		localPort := func(r *http.Request) int {
			if a, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
				return a.Port
			}
			return 0
		}
		page := func(w http.ResponseWriter, errMsg string) {
			d := registerData{
				Back:   back,
				Action: base + "/cadastrar", Cancel: base + "/cancelar", Csrf: csrf,
				Options: reg.Options(), Kind: pr.Kind, Name: pr.Name,
				Label:    kindLabel(pr.Kind),
				Computer: pr.Kind == keystore.PasskeyComputer,
				Error:    errMsg,
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = registerTmpl.Execute(w, d)
		}
		mount("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if finished {
				writeResultPageBack(w, http.StatusConflict, "Cadastro encerrado", "Este cadastro já terminou. Veja no EnvGuard.", back)
				return
			}
			port := localPort(r)
			if reg == nil || port != regPort {
				r, err := passkey.NewRegistration(passkey.Origin(port), pr.UserID, pr.Existing, pr.Kind, pr.Name)
				if err != nil {
					finish(err)
					writeResultPage(w, http.StatusInternalServerError, "Erro", "Não foi possível preparar a passkey.")
					return
				}
				reg, regPort = r, port
			}
			page(w, "")
		})
		post := func(w http.ResponseWriter, r *http.Request) bool {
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
		mount("/cancelar", func(w http.ResponseWriter, r *http.Request) {
			if !post(w, r) {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if finished {
				w.WriteHeader(http.StatusConflict)
				return
			}
			timer.Stop()
			finish(ErrPasskeyCanceled)
			writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: "Cadastro cancelado", Message: "Nenhuma passkey foi cadastrada.", Back: back})
		})
		mount("/cadastrar", func(w http.ResponseWriter, r *http.Request) {
			if !post(w, r) {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if finished || reg == nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			p, err := reg.Finish([]byte(r.PostFormValue("passkey")), now())
			if err == nil {
				err = pr.Save(p)
				if err != nil {
					timer.Stop()
					finish(err)
					writeDecision(w, r, http.StatusOK, decision{Result: "erro", Title: "Erro", Message: "A passkey não foi guardada: " + err.Error(), Back: back})
					return
				}
				timer.Stop()
				finish(nil)
				writeDecision(w, r, http.StatusOK, decision{Result: "autorizado", Title: "Passkey cadastrada", Message: "A próxima aprovação já pode usar a passkey. Pode fechar esta janela.", Back: back})
				return
			}
			attempts++
			if attempts >= MaxCodeAttempts {
				timer.Stop()
				finish(fmt.Errorf("a passkey não foi aceita (%d tentativas)", attempts))
				writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: "Cadastro encerrado", Message: "A passkey não foi aceita. Nada foi cadastrado.", Back: back})
				return
			}
			writeDecision(w, r, http.StatusOK, decision{Result: "tentar", Message: "A passkey não foi aceita. Tente de novo.", AttemptsLeft: MaxCodeAttempts - attempts})
		})
		return base + "/", done, nil
	}
}

// kindLabel names a kind for people.
func kindLabel(kind string) string {
	switch kind {
	case keystore.PasskeyPhone:
		return "Celular"
	case keystore.PasskeyKey:
		return "Chave física"
	}
	return "Este computador (" + ComputerPasskeyName() + ")"
}

// PasskeyKindLabel is kindLabel for the other packages.
func PasskeyKindLabel(kind string) string { return kindLabel(kind) }

// phoneNames: "iPhone da Ana" or "iPhone da Ana e Pixel".
func phoneNames(list []keystore.Phone) string {
	var names []string
	for _, p := range list {
		names = append(names, p.Name)
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
}

// timeoutOr is the time a request waits: sec, or 120 s.
func timeoutOr(sec int) int {
	if sec <= 0 {
		return 120
	}
	return sec
}
