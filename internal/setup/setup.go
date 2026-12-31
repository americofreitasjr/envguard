// Package setup runs `envguard setup` as a short-lived page on 127.0.0.1: the user
// picks how approvals are confirmed (Google login or an authenticator app), the
// device file is created, and the recovery key is offered. Same protections as the
// approval page: random path, CSRF on every POST, strict CSP, no JavaScript.
package setup

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/webui"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"rsc.io/qr"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/formkey"
	"github.com/americofreitasjr/envguard/internal/keyplace"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/totp"
	"github.com/americofreitasjr/envguard/internal/vault"
)

//go:embed setup.html
var pageHTML string

var pageTmpl = template.Must(template.New("setup").Funcs(template.FuncMap{"egScript": webui.Script, "egStyle": webui.Style}).Parse(pageHTML))

const GoogleIssuer = "https://accounts.google.com"

// Result is what was configured. It carries no secret but RecoverKey, the
// recovery key pasted in "Perdi meu computador" (doc 06 §33.6), which the
// caller wipes when the opening of the vault ends.
type Holder struct {
	Name, Key string
	Recovery  bool // it says it is a recovery key
}

type Result struct {
	Method       string
	Emails       []string
	PublicKey    string
	RecoveryPath string
	// ReauthWindowSec is the chosen reauthentication window (0: every request).
	ReauthWindowSec int
	// VaultRemote is the remote of an existing vault ("Já tenho um cofre").
	VaultRemote string
	// VaultFiles counts the files cloned from it; VaultError says why the clone
	// failed (the device is saved anyway).
	VaultFiles int
	VaultError string
	// Name is this computer's name in the list of computers with access.
	Name string
	// RecoverWith is the recovery key chosen in "Perdi meu computador"; the CLI
	// opens the vault with it after the setup (with approval). Rotate replaces
	// the recovery key in the same step.
	RecoverWith string
	// RecoverKey is the recovery key pasted instead of a path (doc 06
	// §33.6, R38): only in memory, in this process; never shown, logged or
	// written. The caller wipes it.
	RecoverKey []byte
	// Recovering: "Perdi meu computador", with the key from a file or pasted
	// (the pages say the next step the same way for both).
	Recovering bool
	// SharedRecovery: "Já uso o EnvGuard em outro computador"; the recovery
	// key is the vault's, created on the first computer.
	SharedRecovery bool
	Rotate         bool
	// Others are the keys that open the vault, in "Perdi meu computador";
	// Keep, the ones the person said are still theirs (doc 06 §58.6).
	Others []Holder
	Keep   []string
	// RecoveryDeleted: "Já guardei: apagar daqui" removed the key file from
	// this computer (doc 06 §30.9).
	RecoveryDeleted bool
	// RecoveryRemovable: RecoveryPath is in a pendrive (doc 06 §56).
	RecoveryRemovable bool
	// ConnectTo is the empty repository of "Primeiro computador" (doc 06
	// §30.4), saved as the vault's remote; the home sends the vault there.
	ConnectTo string
	// SameVault: "Usar o mesmo cofre do Windows deste computador" (doc 06
	// §20.3). AccessError says why the other side's home did not open.
	SameVault   bool
	AccessError string
	// Follows: the last page was shown and goes by itself to the home of
	// this process (Server.Next, doc 06 §29.7); the home opens no window.
	Follows bool
}

// SameVault is the other side of this computer (Windows or WSL), already
// configured (doc 06 §20.3). It carries only public data.
type SameVault struct {
	// Side is "Windows" or "WSL"; Where, the other side's name
	// ("DEV-2024 · Windows").
	Side, Where string
	// Remote is the private repository of its vault; empty disables the
	// option, with the reason.
	Remote string
	// RequestAccess asks the other side's home to open "Dar acesso a outro
	// computador" filled with this computer's public key and name.
	RequestAccess func(pub, name string) error
}

// ReauthChoice is one option of the "reautenticar depois de" field.
type ReauthChoice struct {
	Sec   int
	Label string
}

// ReauthChoices are the windows offered on the page; 0 is the default.
var ReauthChoices = []ReauthChoice{
	{0, "A cada solicitação (0)"},
	{5 * 60, "5 minutos"},
	{15 * 60, "15 minutos"},
	{30 * 60, "30 minutos"},
	{60 * 60, "1 hora"},
	{4 * 60 * 60, "4 horas"},
	{8 * 60 * 60, "8 horas"},
}

func reauthLabel(sec int) string {
	for _, c := range ReauthChoices {
		if c.Sec == sec {
			return c.Label
		}
	}
	return ""
}

type Server struct {
	// Google client of the official binaries; empty disables the Google option.
	ClientID     string
	ClientSecret string
	Issuer       string // defaults to GoogleIssuer
	HTTPClient   *http.Client
	OpenBrowser  func(url string) error
	Out          io.Writer
	Now          func() time.Time
	Timeout      time.Duration // since the last action on the page; default 20 minutes
	// Ended, with Next, is closed when the home of the process ends: until
	// then this server keeps answering, because the window watches the port it
	// first opened (T265).
	Ended <-chan struct{}
	// Account is the label shown in the authenticator app: the
	// installation's name, "DEV-2024 · WSL (Ubuntu)" (doc 06 §30.3).
	Account string
	// AppIssuer is the issuer shown in the app; "" means "EnvGuard".
	AppIssuer string
	// Save creates the device file from cfg and returns its public key.
	Save func(cfg keystore.Config) (string, error)
	// CreateRecovery writes the recovery key file in dir (Downloads, when
	// empty), reads it back and returns its path, and whether it leaves with a
	// pendrive. Called again, it keeps another copy of the same key in dir.
	CreateRecovery func(dir string) (path string, removable bool, err error)
	// Places are the places offered in step 3, Browse lists the folders of
	// "Outra pasta…" and CheckFolder checks the one chosen (doc 06 §56).
	// Without Places, the key goes to Downloads when the setup is saved.
	Places      func() []keyplace.Place
	Browse      func(dir string) any
	CheckFolder func(dir string) (string, error)
	// TestVault checks the remote of an existing vault before anything is
	// saved; PrepareVault creates the vault after the device is saved: a clone
	// when remote is set, a new vault otherwise, returning how many files it
	// holds (doc 05 §7). Nil TestVault hides the vault choice.
	TestVault    func(remote string) error
	PrepareVault func(remote string) (int, error)
	// OtherKeys are the other computers that open the vault prepared.
	OtherKeys func() []Holder
	// TestNewVault checks the optional repository of "Primeiro computador"
	// (doc 06 §30.4): nil when it is empty (no ref at all), ErrRepoHasVault
	// or ErrRepoHasContent otherwise. Nothing is sent before the setup ends;
	// the home sends the new vault there when it opens. Nil hides the field.
	TestNewVault func(remote string) error
	// CheckRecovery validates the recovery key file of "Perdi meu computador".
	CheckRecovery func(path string) error
	// OpenFolder opens the folder of the recovery key in the file manager;
	// DeleteRecovery removes the recovery key file the setup created (doc 06
	// §30.9): the path is always Result.RecoveryPath, never the form's. Nil
	// hides the buttons.
	OpenFolder     func(dir string) error
	DeleteRecovery func(path string) error
	// Hostname prefills the computer's name.
	Hostname string
	// SameVault, when set, offers the vault of the other side of this
	// computer first (doc 06 §20.3).
	SameVault *SameVault
	// SinglePort, when > 0, keeps one setup per installation: the setup also
	// listens on this port (the home's fixed port) and a second setup of the
	// same Install asks the first to open its page again and returns
	// ErrAlreadyOpen. Same protocol as the home's (homepage/single.go).
	SinglePort int
	Install    string
	// Fixed, when set, is the fixed port already held by this process (doc 06
	// §29.7): the setup answers on it instead of listening, and at the end
	// leaves it answering "finishing" (instance.Finishing), never closed, for
	// the home of the same process to take. SinglePort is not used then.
	Fixed *instance.Fixed
	// HomeNext says the CLI opens the home right after the setup: the last
	// page says so instead of asking to run envguard in a terminal.
	HomeNext bool
	// Next, when set, waits for the address of the home of this process
	// (with the page to open) after the setup ends: the last page goes to the
	// setup's …/seguir, which takes the same window there (doc 06 §29.7). ""
	// when the home did not start. The page's server stays up for that, a
	// little after Run returns.
	Next func(ctx context.Context) string
	// Uninstall, when set, offers Desinstalar on the first page.
	Uninstall *Uninstall
	// Phone, when set, offers the phone as the method, first and
	// recommended (doc 06 §40.3).
	Phone *PhoneSetup
}

// Uninstall is Desinstalar before the setup (doc 06 §48.2): only the program,
// with one click; View lists what goes and what stays.
type Uninstall struct {
	View func() (program, kept []string)
	Run  func() (left []string, err error)
}

// uninstallClose is how long its last page stays.
var uninstallClose = 10 * time.Second

// PhoneSetup is what the setup needs to pair the phone (doc 06 §40.3).
type PhoneSetup struct {
	HTTP *http.Client
	// Page is the published page of the phone, compared with the one in
	// this program before pairing (R40); "" is phone.PageURL, "-" skips it
	// (tests).
	Page string
	// Relay prefills the relay field.
	Relay    string
	Computer string
	Poll     time.Duration // 2 seconds by default
	Renew    time.Duration // a new QR this long after the last
}

// enrollURI is the link of the enrollment QR code (doc 06 §30.3).
func (s *Server) enrollURI(secret string) string {
	return totp.URI(secret, s.appIssuer(), s.Account)
}

func (s *Server) appIssuer() string {
	if s.AppIssuer == "" {
		return "EnvGuard"
	}
	return s.AppIssuer
}

// followWait is how long …/seguir waits for the home, and how long the
// setup's page stays served after Run for it.
var followWait = 60 * time.Second

type state string

const (
	stChoose   state = "choose"
	stAccounts state = "accounts"
	stTOTP     state = "totp"
	stVault    state = "vault"
	stPhone    state = "celular"
	stPhoneQR  state = "celular-qr"
	stRecovery state = "recovery"
	stDone     state = "done"
	// Desinstalar before the setup (doc 06 §48.2).
	stRemove  state = "desinstalar"
	stRemoved state = "desinstalado"
)

type pageData struct {
	Base, Csrf    string
	State         state
	GoogleOK      bool
	GoogleReason  string
	Emails        []string
	Error, Notice string
	// WindowNotice says the page opened in the default browser (doc 06 §18.1).
	WindowNotice string
	QR           template.HTML
	TOTPKey      string
	AppAccount   string
	AppIssuer    string
	RecoveryPath string
	Result       Result
	MethodLabel  string
	// PhoneOK offers the phone; Relay, RelayGuide and the QR's Code are the
	// phone steps (doc 06 §40.3).
	PhoneOK    bool
	Relay      string
	RelayGuide string
	Code       string
	// Common: this version has the relay of the project; OnCommon: the QR
	// is of a pairing through it (doc 06 §49.1).
	Common, OnCommon bool
	// Follow: the done page goes by itself to …/seguir, then to the home.
	Follow      bool
	VaultChoice bool
	VaultURL    string
	VaultMode   string
	Same        *SameVault
	RecoverPath string
	Rotate      bool
	Name        string
	HomeNext    bool
	// RecoveryButtons shows Abrir a pasta and Já guardei: apagar daqui.
	RecoveryButtons bool
	// Choosing: where to keep the key, among Places or in Folders, the
	// listing of "Outra pasta…" (doc 06 §56).
	Choosing, KeyFailed, CanChoose bool
	Places                         []keyplace.Place
	Folders                        any
	// NewRepo shows the optional repository of "Primeiro computador";
	// NewURL is what was typed in it.
	NewRepo bool
	NewURL  string
	// Desinstalar: what goes, what stays, what was left.
	CanRemove           bool
	Program, Kept, Left []string
	InWindow            bool
	CloseIn             int
}

type session struct {
	// choosing: step 3 asks where to keep the key; keyFailed, a place failed.
	choosing, keyFailed bool
	left                []string // what Desinstalar could not remove
	mu                  sync.Mutex
	touched             time.Time // last action on the page: the time limit counts from it
	state               state
	emails              []string
	secret              string
	errMsg              string
	notice              string
	result              Result
	reauth              int    // chosen reauthentication window, seconds
	vaultURL            string // remote of an existing vault, if chosen
	// connectURL is the empty repository given in "Primeiro computador"
	// (doc 06 §30.4): saved as the vault's remote, without approval, as the
	// first address.
	connectURL string
	pending    *keystore.Config
	// totpOK keeps the app's code verified when going back from step 2 to
	// step 1 (doc 06 §30.10), while the setup is open; choosing Google
	// discards it.
	totpOK  *keystore.Config
	mode    string // novo, existente, perdi
	recover string
	// recoverKey is the key pasted in "Perdi meu computador" (doc 06
	// §33.6): never rendered; wiped when replaced or when the setup ends
	// without handing it over.
	recoverKey []byte
	rotate     bool
	// phone is the pairing in progress (state celular-qr).
	phone    *phonePairing
	relayIn  string
	loginKey string // nonce + state of the login in progress
	verifier string
	finished bool
}

func (s *Server) Run(ctx context.Context) (*Result, error) {
	out := s.Out
	if out == nil {
		out = os.Stderr
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Minute
	}
	client := s.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	issuer := s.Issuer
	if issuer == "" {
		issuer = GoogleIssuer
	}
	if s.Save == nil || s.CreateRecovery == nil {
		return nil, errors.New("setup: callbacks ausentes")
	}
	if s.OpenBrowser == nil {
		return nil, errors.New("setup: navegador não configurado")
	}
	var single net.Listener
	var err error
	if s.SinglePort > 0 && s.Fixed == nil {
		if single, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.SinglePort)); err != nil {
			single = nil
			switch ok, err := askOpen(s.SinglePort, s.Install); {
			case err != nil:
				fmt.Fprintln(out, "EnvGuard: "+err.Error()+".")
				return nil, ErrAlreadyOpen
			case ok:
				fmt.Fprintln(out, "EnvGuard: a configuração já está aberta em outra janela; abri de novo no navegador.")
				return nil, ErrAlreadyOpen
			}
		}
	}
	if single != nil {
		defer single.Close()
	}

	secret, err := totp.NewSecret()
	if err != nil {
		return nil, err
	}
	pathID, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomHex(32)
	if err != nil {
		return nil, err
	}

	// Google is offered only with the official client and a reachable provider.
	var provider *oidc.Provider
	googleReason := ""
	if s.ClientID == "" || s.ClientSecret == "" {
		googleReason = "Disponível nos binários oficiais do EnvGuard."
	} else {
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		provider, err = oidc.NewProvider(oidc.ClientContext(dctx, client), issuer)
		cancel()
		if err != nil {
			provider = nil
			googleReason = "Não foi possível contatar o Google agora."
		}
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	base := "/s/" + pathID
	cbPath := "/cb/" + pathID
	pageURL := fmt.Sprintf("http://127.0.0.1:%d%s", port, base)

	var oauthCfg oauth2.Config
	formAction := "'self'"
	if provider != nil {
		oauthCfg = oauth2.Config{
			ClientID:     s.ClientID,
			ClientSecret: s.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  fmt.Sprintf("http://127.0.0.1:%d%s", port, cbPath),
			Scopes:       []string{oidc.ScopeOpenID, "email"},
		}
		if u, err := url.Parse(provider.Endpoint().AuthURL); err == nil {
			formAction += " " + (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
		}
	}
	csp := "default-src 'none'; script-src " + webui.Source() + "; connect-src 'self'; style-src 'unsafe-inline'; img-src data:; form-action " + formAction + "; frame-ancestors 'none'; base-uri 'none'"

	sess := &session{state: stChoose, secret: secret, touched: time.Now()}
	doneCh := make(chan error, 1)
	finish := func(err error) {
		if !sess.finished {
			sess.finished = true
			doneCh <- err
		}
	}

	headers := func(w http.ResponseWriter) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", csp)
	}
	render := func(w http.ResponseWriter, r *http.Request) {
		d := pageData{
			Base: base, Csrf: csrf, State: sess.state,
			GoogleOK: provider != nil, GoogleReason: googleReason,
			Emails: append([]string(nil), sess.emails...),
			Error:  sess.errMsg, Notice: sess.notice,
			WindowNotice: windowNotice(),
			RecoveryPath: sess.result.RecoveryPath, Result: sess.result,
			CanChoose:       s.Places != nil,
			RecoveryButtons: s.OpenFolder != nil && s.DeleteRecovery != nil,
			NewRepo:         s.TestNewVault != nil, NewURL: sess.connectURL,
			VaultChoice: s.TestVault != nil, VaultURL: sess.vaultURL, VaultMode: sess.mode,
			RecoverPath: sess.recover, Rotate: sess.rotate || sess.mode != "perdi",
			Name: sess.result.Name, Same: s.SameVault, HomeNext: s.HomeNext,
			Follow: sess.state == stDone && s.Next != nil,
		}
		if d.VaultMode == "" {
			d.VaultMode = "novo"
			if s.SameVault != nil && s.SameVault.Remote != "" {
				d.VaultMode = "mesmo"
			}
		}
		if d.Name == "" {
			d.Name = s.Hostname
		}
		if d.CanRemove = s.Uninstall != nil; d.CanRemove {
			d.Left, d.CloseIn = sess.left, int(uninstallClose/time.Second)
			d.InWindow = appwindow.InWindow(r)
			if sess.state == stRemove || sess.state == stRemoved {
				d.Program, d.Kept = s.Uninstall.View()
			}
		}
		if d.Choosing = sess.state == stRecovery && sess.choosing; d.Choosing {
			d.Places, d.KeyFailed = s.Places(), sess.keyFailed
			if q := r.URL.Query(); q.Has("pasta") && s.Browse != nil {
				d.Folders = s.Browse(q.Get("pasta"))
			}
		}
		sess.errMsg, sess.notice = "", ""
		switch sess.result.Method {
		case keystore.MethodTOTP:
			d.MethodLabel = "App autenticador"
		case keystore.MethodPhone:
			d.MethodLabel = "Celular"
		default:
			d.MethodLabel = "Google do EnvGuard"
		}
		d.PhoneOK = s.Phone != nil
		if s.Phone != nil {
			d.Relay = sess.relayIn
			if d.Relay == "" {
				d.Relay = phone.ShortRelay(s.Phone.Relay)
			}
			d.RelayGuide, d.Common = phone.RelayGuideURL, phone.CommonRelay != ""
		}
		if sess.state == stPhoneQR && sess.phone != nil {
			st := sess.phone.snapshot()
			d.QR, d.Code, d.Relay = st.QR.SVG(), st.Code, phone.ShortRelay(sess.phone.relay)
			d.OnCommon = phone.IsCommon(sess.phone.relay)
		}
		if sess.state == stTOTP {
			d.QR = qrSVG(s.enrollURI(secret))
			d.AppAccount, d.AppIssuer = s.Account, s.appIssuer()
			d.TOTPKey = totp.Group(secret)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pageTmpl.Execute(w, d)
	}
	back := func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, base, http.StatusSeeOther) }

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_ = pageTmpl.Execute(w, pageData{State: "simple", Error: "Página não encontrada", Notice: notFoundMsg})
	})
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		appwindow.NoteWindow(w, r)
		sess.mu.Lock()
		defer sess.mu.Unlock()
		sess.touched = time.Now()
		render(w, r)
		if sess.state == stDone {
			finish(nil)
		}
	})
	// handlePostKeeping is handlePost whose field secret is read from the
	// body as bytes, never as a string of the form (doc 06 §33.6); fn gets
	// it and the bytes are wiped when fn returns.
	handlePostKeeping := func(action, secret string, fn func(w http.ResponseWriter, r *http.Request, sec []byte)) {
		mux.HandleFunc(base+"/"+action, func(w http.ResponseWriter, r *http.Request) {
			headers(w)
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var sec []byte
			if secret == "" {
				if err := r.ParseForm(); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			} else {
				var err error
				if sec, err = formkey.Read(r, secret); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				defer wipe(sec)
			}
			if !constantTimeEqual(r.PostFormValue("csrf"), csrf) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.finished {
				w.WriteHeader(http.StatusConflict)
				return
			}
			sess.touched = time.Now()
			fn(w, r, sec)
		})
	}
	handlePost := func(action string, fn func(w http.ResponseWriter, r *http.Request)) {
		handlePostKeeping(action, "", func(w http.ResponseWriter, r *http.Request, _ []byte) { fn(w, r) })
	}
	if s.Uninstall != nil {
		handlePost("desinstalar", func(w http.ResponseWriter, r *http.Request) {
			if sess.state == stChoose {
				sess.state = stRemove
			}
			back(w, r)
		})
		handlePost("desinstalar/voltar", func(w http.ResponseWriter, r *http.Request) {
			if sess.state == stRemove {
				sess.state = stChoose
			}
			back(w, r)
		})
		handlePost("desinstalar/remover", func(w http.ResponseWriter, r *http.Request) {
			if sess.state != stRemove {
				back(w, r)
				return
			}
			left, err := s.Uninstall.Run()
			if err != nil {
				sess.errMsg = err.Error()
				back(w, r)
				return
			}
			sess.state, sess.left = stRemoved, left
			if len(left) == 0 {
				time.AfterFunc(uninstallClose, func() {
					sess.mu.Lock()
					defer sess.mu.Unlock()
					finish(ErrUninstalled)
				})
			}
			back(w, r)
		})
		handlePost("desinstalar/fechar", func(w http.ResponseWriter, r *http.Request) {
			if sess.state != stRemoved {
				back(w, r)
				return
			}
			writeSimple(w, "EnvGuard fechado", "Pode fechar esta janela.")
			finish(ErrUninstalled)
		})
	}

	var commit func(cfg keystore.Config) bool
	// pairPhone tests the relay of sess.relayIn and starts the QR that renews
	// itself until the phone pairs (doc 06 §40.3); the device is made with the
	// phone as the method. Pairing needs no approval here: this is the first
	// configuration, as the code of the app is.
	pairPhone := func() {
		relay, err := phone.NormalizeRelay(sess.relayIn)
		if err != nil {
			sess.errMsg = "Confira o retransmissor: use o endereço https dele, ou só o subdomínio da sua conta da Cloudflare."
			return
		}
		pp, err := startPhone(ctx, s.Phone, relay, timeout, now, func(ph keystore.Phone, userID []byte) error {
			sess.mu.Lock()
			defer sess.mu.Unlock()
			if sess.state != stPhoneQR {
				return errors.New("a configuração mudou")
			}
			sess.touched = time.Now()
			cfg := keystore.Config{Method: keystore.MethodPhone, Phones: []keystore.Phone{ph}, PhoneRelay: relay,
				PasskeyUser: userID, DefaultMethod: keystore.DefaultPhone, ReauthWindowSec: sess.reauth}
			sess.phone = nil
			if s.TestVault != nil {
				sess.pending, sess.state = &cfg, stVault
				sess.notice = "Celular pareado: " + ph.Name + "."
				return nil
			}
			if !commit(cfg) {
				finish(ErrConfiguredElsewhere)
				sess.state = stChoose
				return errors.New("este computador já está configurado")
			}
			return nil
		})
		if err != nil {
			sess.errMsg = err.Error()
			return
		}
		sess.phone, sess.state = pp, stPhoneQR
	}
	handlePost("choose", func(w http.ResponseWriter, r *http.Request) {
		if sess.state != stChoose {
			back(w, r)
			return
		}
		switch r.PostFormValue("method") {
		case "totp":
			if sess.totpOK != nil && s.TestVault != nil {
				cfg := *sess.totpOK
				sess.pending, sess.state = &cfg, stVault
				sess.notice = "Código do app já verificado."
				back(w, r)
				return
			}
			sess.state = stTOTP
			back(w, r)
		case "celular":
			if s.Phone == nil {
				sess.errMsg = "Escolha uma das opções."
			} else {
				sess.state = stPhone
				if phone.CommonRelay != "" && s.Phone.Relay == "" {
					sess.relayIn = ""
					pairPhone() // straight to the QR (doc 06 §49.1)
				}
			}
			back(w, r)
		case "google":
			sess.totpOK = nil
			if provider == nil {
				sess.errMsg = googleReason
				back(w, r)
				return
			}
			startLogin(w, r, sess, &oauthCfg, back)
		default:
			sess.errMsg = "Escolha uma das opções."
			back(w, r)
		}
	})
	handlePost("google", func(w http.ResponseWriter, r *http.Request) { // add another account
		if sess.state != stAccounts || provider == nil {
			back(w, r)
			return
		}
		startLogin(w, r, sess, &oauthCfg, back)
	})
	handlePost("remove", func(w http.ResponseWriter, r *http.Request) {
		if sess.state == stAccounts && len(sess.emails) > 1 {
			rm := r.PostFormValue("email")
			kept := sess.emails[:0]
			for _, e := range sess.emails {
				if e != rm {
					kept = append(kept, e)
				}
			}
			sess.emails = kept
		}
		back(w, r)
	})
	handlePost("back", func(w http.ResponseWriter, r *http.Request) {
		if sess.state == stVault && sess.pending != nil && sess.pending.Method == keystore.MethodTOTP {
			sess.totpOK = sess.pending
		}
		if sess.state == stPhoneQR && sess.phone != nil {
			common := phone.IsCommon(sess.phone.relay)
			sess.phone.stop()
			sess.phone = nil
			sess.state = stPhone
			if common { // the QR came right after the choice
				sess.state = stChoose
			}
			back(w, r)
			return
		}
		if sess.state == stAccounts || sess.state == stTOTP || sess.state == stVault || sess.state == stPhone {
			sess.state, sess.emails, sess.pending = stChoose, nil, nil
		}
		back(w, r)
	})
	handlePost("cancel", func(w http.ResponseWriter, r *http.Request) {
		if sess.state == stChoose || sess.state == stAccounts || sess.state == stTOTP || sess.state == stVault || sess.state == stPhone || sess.state == stPhoneQR {
			if sess.phone != nil {
				sess.phone.stop()
			}
			finish(errCanceled)
			writeSimple(w, "Configuração cancelada", "Nada foi salvo. Pode fechar esta janela.")
			return
		}
		back(w, r)
	})
	createRecovery := func(dir string) bool {
		p, removable, err := s.CreateRecovery(dir)
		if err != nil {
			sess.errMsg = "Não foi possível guardar a chave de recuperação: " + err.Error()
			sess.keyFailed = true
			return false
		}
		sess.result.RecoveryPath, sess.result.RecoveryRemovable, sess.result.RecoveryDeleted = p, removable, false
		return true
	}
	// commit saves the device; false when this computer was configured in
	// another window meanwhile (the page then says so and the setup ends).
	commit = func(cfg keystore.Config) bool {
		cfg.VaultRemote = sess.vaultURL
		if sess.connectURL != "" {
			cfg.VaultRemote = sess.connectURL
		}
		pub, err := s.Save(cfg)
		if errors.Is(err, fs.ErrExist) {
			sess.pending = nil
			return false
		}
		if err != nil {
			fmt.Fprintf(out, "EnvGuard: a configuração não foi salva: %v\n", err)
			sess.errMsg = "Não foi possível salvar a configuração deste computador. Tente de novo; se repetir, cancele e rode envguard outra vez."
			return true
		}
		sess.pending = nil
		sess.result = Result{Method: cfg.Method, Emails: append([]string(nil), cfg.AllowedEmails...), PublicKey: pub, ReauthWindowSec: cfg.ReauthWindowSec, VaultRemote: sess.vaultURL, ConnectTo: sess.connectURL}
		if s.PrepareVault != nil {
			n, err := s.PrepareVault(sess.vaultURL)
			sess.result.VaultFiles = n
			if err != nil {
				sess.result.VaultError = err.Error()
			}
		}
		if sess.mode == "perdi" {
			sess.result.RecoverWith, sess.result.Rotate = sess.recover, sess.rotate
			sess.result.Recovering = true
			if s.OtherKeys != nil && sess.result.VaultError == "" {
				sess.result.Others = s.OtherKeys()
			}
			// Handed over to the CLI, which wipes it (doc 06 §33.6).
			sess.result.RecoverKey, sess.recoverKey = sess.recoverKey, nil
		} else if (sess.mode == "existente" || sess.mode == "mesmo") && sess.result.VaultError == "" {
			// The vault already has a recovery key; this computer uses it once
			// it has access (a key made here would open nothing).
			sess.result.SharedRecovery = true
		} else if s.Places != nil {
			sess.choosing = true
		} else {
			createRecovery("")
		}
		if sess.mode == "mesmo" && sess.result.VaultError == "" {
			// The request to the other side goes at the end of step 3, with
			// the name chosen there (doc 06 §35.1).
			sess.result.SameVault = true
		}
		sess.state = stRecovery
		return true
	}
	configuredElsewhere := func(w http.ResponseWriter) {
		finish(ErrConfiguredElsewhere)
		writeSimple(w, "Este computador já está configurado", configuredElsewhereMsg)
	}
	// enrolled follows the approval method: step 2 (the secrets) when the vault
	// choice is offered; the device is saved only there.
	save := func(w http.ResponseWriter, r *http.Request, cfg keystore.Config) {
		if s.TestVault != nil {
			sess.pending, sess.state = &cfg, stVault
		} else if !commit(cfg) {
			configuredElsewhere(w)
			return
		}
		back(w, r)
	}
	handlePostKeeping("vault", "recuperacao", func(w http.ResponseWriter, r *http.Request, pasted []byte) {
		if sess.state != stVault || sess.pending == nil {
			back(w, r)
			return
		}
		mode := r.PostFormValue("cofre")
		wipe(sess.recoverKey)
		sess.recoverKey = nil
		sess.mode, sess.vaultURL, sess.recover, sess.connectURL = mode, "", "", ""
		sess.rotate = r.PostFormValue("trocar") == "1"
		switch mode {
		case "novo":
			// The optional repository (doc 06 §30.4) must be empty: any ref
			// (a vault, a project, other branches) is refused here.
			if u := strings.TrimSpace(r.PostFormValue("novo_url")); u != "" && s.TestNewVault != nil {
				sess.connectURL = u
				if err := s.TestNewVault(u); err != nil {
					sess.errMsg = vaultErrMsg(err)
					back(w, r)
					return
				}
			}
		case "mesmo":
			sv := s.SameVault
			if sv == nil || sv.Remote == "" || sv.RequestAccess == nil {
				sess.errMsg = "Escolha uma das opções."
				back(w, r)
				return
			}
			sess.vaultURL = sv.Remote
			if err := s.TestVault(sv.Remote); err != nil {
				sess.errMsg = vaultErrMsg(err)
				back(w, r)
				return
			}
		case "existente", "perdi":
			u := strings.TrimSpace(r.PostFormValue("cofre_url"))
			sess.vaultURL = u
			if u == "" {
				sess.errMsg = "Informe o endereço do repositório do seu cofre."
				back(w, r)
				return
			}
			if err := s.TestVault(u); err != nil {
				sess.errMsg = vaultErrMsg(err)
				back(w, r)
				return
			}
			if mode == "perdi" && LooksLikeKey(pasted) {
				// The key pasted (doc 06 §33.6): kept only in memory and
				// never shown again, not even in an error.
				key, err := ParseRecoveryKey(pasted)
				if err != nil {
					sess.errMsg = err.Error()
					back(w, r)
					return
				}
				sess.recoverKey = key
			} else if mode == "perdi" {
				sess.recover = strings.TrimSpace(string(pasted))
				if sess.recover == "" || s.CheckRecovery == nil {
					sess.errMsg = "Informe onde está a chave de recuperação (o caminho do arquivo, por exemplo no pendrive) ou cole a chave."
					back(w, r)
					return
				}
				if msg := recoveryErrMsg(sess.recover, s.CheckRecovery); msg != "" {
					sess.errMsg = msg
					back(w, r)
					return
				}
			}
		default:
			sess.errMsg = "Escolha uma das opções."
			back(w, r)
			return
		}
		if !commit(*sess.pending) {
			configuredElsewhere(w)
			return
		}
		back(w, r)
	})
	handlePost("accounts", func(w http.ResponseWriter, r *http.Request) {
		if sess.state == stAccounts && len(sess.emails) > 0 {
			save(w, r, keystore.Config{
				Method:               keystore.MethodOIDC,
				Issuer:               issuer,
				ClientID:             s.ClientID,
				ClientSecret:         s.ClientSecret,
				AllowedEmails:        append([]string(nil), sess.emails...),
				AllowMissingAuthTime: issuer == GoogleIssuer, // spike S7
				ReauthWindowSec:      sess.reauth,
			})
			return
		}
		back(w, r)
	})
	handlePost("celular", func(w http.ResponseWriter, r *http.Request) {
		if sess.state == stPhone && s.Phone != nil {
			sess.relayIn = strings.TrimSpace(r.PostFormValue("retransmissor"))
			pairPhone()
		}
		back(w, r)
	})
	handlePost("celular/meu", func(w http.ResponseWriter, r *http.Request) { // from the QR of the common relay
		if sess.state == stPhoneQR && sess.phone != nil {
			sess.phone.stop()
			sess.phone, sess.state = nil, stPhone
		}
		back(w, r)
	})
	mux.HandleFunc(base+"/celular/estado", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		if r.Method != http.MethodGet || r.Header.Get("X-EnvGuard") != "fetch" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		sess.mu.Lock()
		p, st := sess.phone, sess.state
		var out phoneState
		if p != nil {
			out = p.snapshot()
			if !out.Waiting && out.Error != "" {
				// Back to the relay step, saying why; the page reloads.
				sess.phone, sess.state, sess.errMsg = nil, stPhone, out.Error
			}
		}
		sess.mu.Unlock()
		switch {
		case p != nil:
		case st == stPhoneQR:
			out = phoneState{Waiting: true}
		default:
			out = phoneState{Name: "ok"} // paired (or left): the page reloads the setup
		}
		out.Back = base
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	handlePost("totp", func(w http.ResponseWriter, r *http.Request) {
		if sess.state != stTOTP {
			back(w, r)
			return
		}
		code := strings.ReplaceAll(strings.TrimSpace(r.PostFormValue("code")), " ", "")
		if _, ok := totp.Verify(secret, code, now(), 0); !ok {
			sess.errMsg = "Código incorreto. Confira se o relógio do celular está certo e digite o código atual."
			back(w, r)
			return
		}
		save(w, r, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: secret, ReauthWindowSec: sess.reauth})
	})
	handlePost("recovery", func(w http.ResponseWriter, r *http.Request) {
		if sess.state != stRecovery {
			back(w, r)
			return
		}
		// Abrir a pasta and Já guardei: apagar daqui (doc 06 §30.9) act only
		// on the file this setup created; the form carries no path.
		switch r.PostFormValue("action") {
		case "pasta":
			if sess.result.RecoveryPath != "" && !sess.result.RecoveryDeleted && s.OpenFolder != nil {
				if err := s.OpenFolder(filepath.Dir(sess.result.RecoveryPath)); err != nil {
					sess.errMsg = "Não foi possível abrir a pasta: " + err.Error() + ". Abra pelo caminho acima."
				}
			}
			back(w, r)
			return
		case "apagar":
			if sess.result.RecoveryPath != "" && !sess.result.RecoveryDeleted && s.DeleteRecovery != nil && r.PostFormValue("confirmo") == "1" {
				if err := s.DeleteRecovery(sess.result.RecoveryPath); err != nil {
					sess.errMsg = "A chave não foi apagada: " + err.Error() + "."
				} else {
					sess.result.RecoveryDeleted = true
					sess.notice = "Chave de recuperação apagada deste computador."
				}
			}
			back(w, r)
			return
		}
		own := !sess.result.Recovering && !sess.result.SharedRecovery
		switch act := r.PostFormValue("action"); {
		case act == "create" && own && s.Places == nil:
			if sess.result.RecoveryPath == "" {
				createRecovery("")
			}
			back(w, r)
			return
		case act == "outro" && own && s.Places != nil && sess.result.RecoveryPath != "" && !sess.result.RecoveryDeleted:
			sess.choosing = true
			back(w, r)
			return
		case act == "voltar" && sess.result.RecoveryPath != "":
			sess.choosing = false
			back(w, r)
			return
		case act == "guardar" && own && sess.choosing:
			dir := r.PostFormValue("lugar")
			if dir == "outra" {
				http.Redirect(w, r, base+"?pasta=", http.StatusSeeOther)
				return
			}
			if !slices.ContainsFunc(s.Places(), func(p keyplace.Place) bool { return p.Path == dir }) {
				d, err := s.CheckFolder(dir)
				if err != nil {
					sess.errMsg = "Escolha outra pasta: " + err.Error() + "."
					back(w, r)
					return
				}
				dir = d
			}
			if createRecovery(dir) {
				sess.choosing = false
			}
			back(w, r)
			return
		case sess.choosing && sess.result.RecoveryPath == "" && !sess.keyFailed:
			// The setup ends without a key only when it could not be written:
			// the Início then asks for one.
			sess.errMsg = "Escolha onde guardar a chave de recuperação."
			back(w, r)
			return
		}
		sess.result.Keep = nil
		for _, o := range sess.result.Others {
			if slices.Contains(r.PostForm["ficam"], o.Key) {
				sess.result.Keep = append(sess.result.Keep, o.Key)
			}
		}
		sess.result.Name = strings.TrimSpace(r.PostFormValue("nome"))
		if sess.result.Name == "" {
			// An empty name would leave this computer "Sem nome" in the list.
			sess.result.Name = strings.TrimSpace(s.Hostname)
		}
		// The access request leaves after the name (doc 06 §35.1, T201):
		// the other side receives the name chosen here, not the system's.
		if sess.result.SameVault && s.SameVault != nil && s.SameVault.RequestAccess != nil {
			if err := s.SameVault.RequestAccess(sess.result.PublicKey, sess.result.Name); err != nil {
				sess.result.AccessError = err.Error()
			}
		}
		sess.state = stDone
		back(w, r)
	})

	mux.HandleFunc(cbPath, func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		sess.mu.Lock()
		defer sess.mu.Unlock()
		if r.Method != http.MethodGet || provider == nil || sess.loginKey == "" || sess.finished {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		key, verifier := sess.loginKey, sess.verifier
		sess.loginKey, sess.verifier = "", ""
		email, err := finishLogin(ctx, r, client, provider, &oauthCfg, key, verifier, now)
		if err != nil {
			sess.errMsg = "Login não concluído: " + err.Error()
		} else if !containsFold(sess.emails, email) {
			sess.emails = append(sess.emails, email)
			sess.notice = "Login confirmado com o Google."
		}
		if len(sess.emails) > 0 {
			sess.state = stAccounts
		}
		back(w, r)
	})

	// …/seguir (doc 06 §29.7): the done page comes here by itself (meta
	// refresh, no script); it waits for the home of this process and takes
	// the same window there. Only after the setup ended well.
	followed := make(chan struct{}, 1)
	mux.HandleFunc(base+"/seguir", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		if r.Method != http.MethodGet || s.Next == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		sess.mu.Lock()
		done := sess.state == stDone
		sess.mu.Unlock()
		if !done {
			back(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), followWait)
		next := s.Next(ctx)
		cancel()
		if r.Context().Err() != nil {
			return // this request was replaced by another; that one goes on
		}
		defer func() {
			select {
			case followed <- struct{}{}:
			default:
			}
		}()
		if next == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = pageTmpl.Execute(w, pageData{State: "simple", Error: "O EnvGuard não abriu", Notice: "Este computador está configurado. Abra o EnvGuard pelo atalho EnvGuard ou, num terminal, com envguard."})
			return
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	})

	server := &http.Server{Handler: instance.Mark(mux)}
	go func() { _ = server.Serve(l) }()
	defer func() {
		stop := func() {
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = server.Shutdown(sctx)
			cancel()
		}
		sess.mu.Lock()
		follow := s.Next != nil && sess.state == stDone
		sess.mu.Unlock()
		if !follow {
			stop()
			return
		}
		// The page waits in …/seguir for the home: the server goes down
		// once it led the window there, or after followWait.
		go func() {
			select {
			case <-followed:
			case <-time.After(followWait):
			}
			if s.Ended != nil {
				<-s.Ended
			}
			stop()
		}()
	}()
	if s.Fixed != nil {
		// The port stays held: "finishing" until the home of this process
		// takes it (doc 06 §29.7).
		s.Fixed.Handle(singleMux(s.Fixed.Addr(), s.Install, func() { _ = s.OpenBrowser(pageURL) }))
		defer s.Fixed.Handle(instance.Finishing(s.Fixed.Addr(), s.Install))
	}
	if single != nil {
		ss := serveSingle(single, s.Install, func() { _ = s.OpenBrowser(pageURL) })
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = ss.Shutdown(sctx)
			cancel()
		}()
	}

	fmt.Fprintf(out, "EnvGuard: continue a configuração no navegador: %s\n", pageURL)
	if err := s.OpenBrowser(pageURL); err != nil {
		fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var runErr error
wait:
	for {
		select {
		case runErr = <-doneCh:
			break wait
		case <-ctx.Done():
			runErr = ctx.Err()
			break wait
		case <-timer.C:
			// The limit counts from the last action, not from the start: a
			// setup in progress never loses the phone just paired (T266).
			sess.mu.Lock()
			left := timeout - time.Since(sess.touched)
			sess.mu.Unlock()
			if left <= 0 {
				runErr = ErrExpired
				break wait
			}
			timer.Reset(left)
		}
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.finished = true
	// A key pasted but never handed over goes now (doc 06 §33.6).
	wipe(sess.recoverKey)
	sess.recoverKey = nil
	res := sess.result
	res.Follows = s.Next != nil && sess.state == stDone
	if res.Method != "" {
		// The device was saved; an early end only skips the remaining steps.
		return &res, nil
	}
	wipe(res.RecoverKey)
	return nil, runErr
}

var (
	errCanceled = errors.New("configuração cancelada")
	// ErrUninstalled: Desinstalar removed the program instead.
	ErrUninstalled = errors.New("o EnvGuard foi desinstalado")
	ErrExpired     = errors.New("a página de configuração expirou")
	// ErrAlreadyOpen: another setup of this installation is open; its page
	// was opened again and nothing was done here.
	ErrAlreadyOpen = errors.New("a configuração já está aberta em outra janela")
	// ErrConfiguredElsewhere: this computer was configured in another window
	// while this page was open; nothing was saved here.
	ErrConfiguredElsewhere = errors.New("este computador foi configurado em outra janela; nada foi salvo nesta")
	// ErrVaultEmpty is what TestVault returns for a repository without a
	// vault yet; the page suggests "Primeiro computador".
	ErrVaultEmpty = errors.New("o repositório do cofre está vazio")
	// ErrRepoHasVault and ErrRepoHasContent: the repository of "Primeiro
	// computador" is not empty (doc 06 §30.4).
	ErrRepoHasVault   = errors.New("o repositório já tem um cofre")
	ErrRepoHasContent = errors.New("o repositório já tem conteúdo")
)

const (
	notFoundMsg            = "Este endereço não é de uma configuração aberta. Para configurar este computador, abra o EnvGuard de novo."
	configuredElsewhereMsg = "A configuração foi concluída em outra janela do EnvGuard. Nada foi salvo nesta. Se você cadastrou o app autenticador nesta janela, apague essa conta EnvGuard do app: vale a da outra janela. Pode fechar esta janela."
)

// vaultErrMsg says, without technical detail, why the vault's repository
// could not be used.
func vaultErrMsg(err error) string {
	switch {
	case errors.Is(err, vault.ErrNoGit):
		return "Para trazer o cofre, instale o git (https://git-scm.com) e tente de novo."
	case errors.Is(err, ErrRepoHasVault):
		return "Esse repositório já tem um cofre: escolha Já uso o EnvGuard em outro computador."
	case errors.Is(err, ErrRepoHasContent):
		return "Esse repositório já tem conteúdo; use um repositório vazio só para o cofre."
	case errors.Is(err, ErrVaultEmpty) || strings.Contains(err.Error(), "está vazio"):
		return "Esse repositório ainda não tem um cofre. Se este é o seu primeiro computador, escolha Primeiro computador."
	default:
		return "Não foi possível acessar o repositório do cofre. Confira o endereço e se o git deste computador tem acesso a ele."
	}
}

// recoveryErrMsg checks the recovery key file of "Perdi meu computador";
// empty when it is good.
func recoveryErrMsg(path string, check func(string) error) string {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "Não achei a chave de recuperação em " + path + ". Confira o caminho (por exemplo, se o pendrive está conectado)."
	case err != nil:
		return "Não foi possível abrir " + path + ". Confira se este usuário pode ler o arquivo."
	case info.IsDir():
		return path + " é uma pasta. Informe o arquivo da chave de recuperação (por exemplo, recuperacao-envguard.txt)."
	}
	if err := check(path); err != nil {
		return "Este arquivo não é uma chave de recuperação do EnvGuard."
	}
	return ""
}

// IsCanceled reports whether the user canceled before anything was saved.
func IsCanceled(err error) bool { return errors.Is(err, errCanceled) }

// googleInBrowser is the notice when the login of a page in the window of
// the EnvGuard opens in the browser (doc 06 §39.2).
// openOutside is appwindow.OpenDefault; tests replace it.
var openOutside = appwindow.OpenDefault

const googleInBrowser = "O login do Google abriu no seu navegador. Termine lá: a configuração continua naquela página."

func startLogin(w http.ResponseWriter, r *http.Request, sess *session, cfg *oauth2.Config, back func(http.ResponseWriter, *http.Request)) {
	key, err := randomHex(32)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	sess.loginKey = key
	sess.verifier = oauth2.GenerateVerifier()
	loc := cfg.AuthCodeURL(key,
		oidc.Nonce(key),
		oauth2.S256ChallengeOption(sess.verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	)
	// The window of the EnvGuard opens only its own pages (doc 06 §39.2):
	// the Google login goes to the browser.
	if appwindow.InWindow(r) {
		if err := openOutside(loc); err == nil {
			sess.notice = googleInBrowser
			back(w, r)
			return
		}
	}
	http.Redirect(w, r, loc, http.StatusSeeOther)
}

func finishLogin(ctx context.Context, r *http.Request, client *http.Client, provider *oidc.Provider, cfg *oauth2.Config, key, verifier string, now func() time.Time) (string, error) {
	q := r.URL.Query()
	if !constantTimeEqual(q.Get("state"), key) {
		return "", errors.New("state inválido")
	}
	if e := q.Get("error"); e != "" {
		return "", errors.New("o provedor retornou " + e)
	}
	tok, err := cfg.Exchange(context.WithValue(ctx, oauth2.HTTPClient, client), q.Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		return "", errors.New("troca de código falhou")
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return "", errors.New("token de identidade ausente")
	}
	idt, err := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID, Now: now}).Verify(ctx, raw)
	if err != nil {
		return "", errors.New("token de identidade inválido")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified *bool  `json:"email_verified"`
		Nonce         string `json:"nonce"`
	}
	if err := idt.Claims(&claims); err != nil || !constantTimeEqual(claims.Nonce, key) {
		return "", errors.New("token de identidade inválido")
	}
	if claims.Email == "" || claims.EmailVerified == nil || !*claims.EmailVerified {
		return "", errors.New("e-mail não verificado")
	}
	return claims.Email, nil
}

// qrSVG draws the QR code as inline SVG (no image request, so the CSP stays strict).
func qrSVG(text string) template.HTML {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	var b strings.Builder
	n := code.Size + 8
	fmt.Fprintf(&b, `<svg class="qr" viewBox="0 0 %d %d" role="img" aria-label="QR code para o app autenticador" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#101828" d="`, n, n, n, n)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return template.HTML(b.String()) // built only from numbers above
}

func writeSimple(w http.ResponseWriter, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTmpl.Execute(w, pageData{State: "simple", Error: title, Notice: msg})
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func randomHex(chars int) (string, error) {
	b := make([]byte, chars/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func constantTimeEqual(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func windowNotice() string {
	if appwindow.FellBack() {
		return appwindow.FallbackNotice
	}
	return ""
}

// One setup per installation, with the home's protocol (homepage/single.go):
// a second setup (or home) asks the one listening on the fixed port to open
// its page again. The question and the answer carry the installation, so the
// WSL never answers for the Windows side, nor the reverse. The page's secret
// URL never leaves this process.
const (
	singleReply  = "envguard-home"
	singleHeader = "X-EnvGuard" // a web page cannot send it without a CORS preflight, which is never answered
)

// askOpen asks the setup (or home) of install listening on port to open its
// page again; it reports whether it answered and did, or instance.ErrFinishing
// while a setup of install is ending (doc 06 §29.7).
func askOpen(port int, install string) (bool, error) {
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/abrir", port), strings.NewReader(url.Values{"i": {install}}.Encode()))
	if err != nil {
		return false, nil
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(singleHeader, "1")
	resp, err := c.Do(req)
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if instance.IsFinishing(resp.StatusCode, b, install) {
		return false, instance.ErrFinishing
	}
	return resp.StatusCode == http.StatusOK && string(b) == singleReply+"\n"+install, nil
}

// serveSingle answers "open the page again" on l with reopen.
func serveSingle(l net.Listener, install string, reopen func()) *http.Server {
	srv := &http.Server{Handler: singleMux(l.Addr().String(), install, reopen), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	return srv
}

// singleMux answers "open the page again" on the fixed port at host.
func singleMux(host, install string, reopen func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/abrir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Host != host || r.Header.Get(singleHeader) != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.PostFormValue("i") != install {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, singleReply+"\n"+install)
			return
		}
		reopen()
		fmt.Fprint(w, singleReply+"\n"+install)
	})
	return mux
}
