package release

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/webui"
	"rsc.io/qr"
)

//go:embed phone_pair.html
var phonePairHTML string

var phonePairTmpl = template.Must(template.New("celular").Funcs(webui.Funcs()).Parse(phonePairHTML))

// PhonePairing is the page of Parear celular (doc 06 §45): the QR shows at
// once, and nothing here approves. What the phone answers goes to Save, which
// decides: a phone already paired signed with its passkey and only changes
// its address for notices; a new one still needs an approval.
type PhonePairing struct {
	Relay       string // https address of the relay
	UserID      []byte
	Phones      []keystore.Phone // already paired: any of them may link again
	Lost        bool             // step 1 of Perdi o celular (doc 06 §46.1)
	Computer    string
	Now         func() time.Time
	Out         io.Writer
	OpenBrowser func(url string) error
	Back        func(pageURL string) string // see OIDC.Back
	Save        func(*phone.Paired) error
	HTTP        *http.Client
	Timeout     time.Duration // how long the screen waits; PairingTime by default
	Poll        time.Duration // 2 seconds by default
	Renew       time.Duration // a new QR this long after the last (doc 06 §40.3)
}

// PairingTime is how long the QR page waits for the phone.
const PairingTime = 15 * time.Minute

// ErrPairingCanceled: Cancelar on the QR page.
var ErrPairingCanceled = errors.New("pareamento cancelado")

// Run serves the QR page until a phone answers, the person cancels, or the
// time ends.
func (pp PhonePairing) Run(ctx context.Context) error {
	timeout, poll := pp.Timeout, pp.Poll
	if timeout <= 0 {
		timeout = PairingTime
	}
	if poll <= 0 {
		poll = 2 * time.Second
	}
	pathID, err := randomHex(32)
	if err != nil {
		return err
	}
	csrf, err := randomHex(32)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	base := "/p/" + pathID
	pageURL := fmt.Sprintf("http://127.0.0.1:%d%s", l.Addr().(*net.TCPAddr).Port, base)
	back := func() string { return backTo(pp.Back, pageURL) }

	pctx, pcancel := context.WithTimeout(ctx, timeout)
	defer pcancel()
	var mu sync.Mutex
	canceled := false
	state := pairState{Waiting: true}
	shown := make(chan struct{})
	var shownOnce, takenOnce sync.Once
	taken := make(chan struct{}) // the page has the result
	show := func(p *phone.Pairing) {
		p.Refused = func(why string) {
			mu.Lock()
			state.Note = pairNote(why)
			mu.Unlock()
		}
		mu.Lock()
		state.Gen++
		state.Code = p.Code
		state.QR = qrOf(p.Link())
		mu.Unlock()
		shownOnce.Do(func() { close(shown) })
	}
	done := make(chan error, 1)
	go func() {
		later := false
		ph, err := phone.Pair(pctx, phone.Relay{Base: pp.Relay, HTTP: pp.HTTP}, pp.Computer, pp.UserID, pp.Phones, pp.Now, poll, pp.Renew, show,
			func(pd *phone.Paired) error {
				err := pp.Save(pd)
				later = pd.Later
				return err
			})
		mu.Lock()
		state.Waiting = false
		switch {
		case err == nil:
			state.Name, state.Confirm = ph.Name, later
		case canceled:
			err = ErrPairingCanceled
			state.Error = "Pareamento cancelado."
		case pctx.Err() != nil:
			err = ErrExpired
			state.Error = "O celular não pareou a tempo. Clique em Parear de novo na Configuração."
			if pp.Lost {
				state.Error = "O celular não respondeu a tempo. Nada mudou. Comece de novo em Perdi o celular."
			}
		default:
			state.Error = "Não foi possível parear: " + err.Error()
		}
		mu.Unlock()
		shownOnce.Do(func() { close(shown) })
		done <- err
	}()
	<-shown
	mu.Lock()
	failed := state.Gen == 0
	mu.Unlock()
	if failed {
		l.Close()
		if err := <-done; errors.Is(err, ErrPairingCanceled) || ctx.Err() != nil {
			return err
		}
		return errors.New("o retransmissor não respondeu")
	}

	mux := http.NewServeMux()
	setHeaders := func(w http.ResponseWriter) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", buildCSP(""))
	}
	short := strings.TrimPrefix(strings.TrimSuffix(pp.Relay, ".workers.dev"), "https://"+phone.RelayWorkerName+".")
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		writeNotFound(w)
	})
	mux.HandleFunc(base, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		appwindow.NoteWindow(w, r)
		mu.Lock()
		q, code := state.QR, state.Code
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = phonePairTmpl.Execute(w, map[string]any{
			"QR": q.SVG(), "Code": code, "Relay": short, "Phones": phoneNames(pp.Phones), "Lost": pp.Lost,
			"Status": base + "/estado", "Cancel": base + "/cancelar", "Csrf": csrf, "Back": back(),
		})
	})
	mux.HandleFunc(base+"/estado", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		mu.Lock()
		defer mu.Unlock()
		state.Back = back()
		writeJSON(w, http.StatusOK, state)
		if !state.Waiting {
			takenOnce.Do(func() { close(taken) })
		}
	})
	mux.HandleFunc(base+"/cancelar", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !constantTimeEqual(r.PostFormValue("csrf"), csrf) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mu.Lock()
		canceled = state.Waiting
		mu.Unlock()
		pcancel()
		writeResultPageBack(w, http.StatusOK, "Pareamento cancelado", "Nada mudou.", back())
	})
	server := &http.Server{Handler: instance.Mark(mux)}
	go func() { _ = server.Serve(l) }()
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(sctx)
	}()

	out := pp.Out
	if out == nil {
		out = os.Stderr
	}
	fmt.Fprintf(out, "EnvGuard: leia o QR com o celular: %s\n", pageURL)
	open := pp.OpenBrowser
	if open == nil {
		open = DefaultOpenBrowser
	}
	if err := open(pageURL); err != nil {
		fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
	}
	err = <-done
	if ctx.Err() == nil {
		// The page takes the result before the server ends.
		t := time.NewTimer(3 * time.Second)
		defer t.Stop()
		select {
		case <-taken:
		case <-t.C:
		}
	}
	return err
}

// pairState is what …/estado says to the page: waiting, the current QR and
// code (they change while it waits, doc 06 §40.3), and the result.
type pairState struct {
	Waiting bool   `json:"esperando"`
	Gen     int    `json:"geracao"`
	Code    string `json:"codigo,omitempty"`
	QR      QRPath `json:"qr"`
	Name    string `json:"pareado,omitempty"`
	// Confirm: a new phone, which still needs an approval (doc 06 §45).
	Confirm bool   `json:"confirmar,omitempty"`
	Error   string `json:"erro,omitempty"`
	// Note: the phone answered and was refused; the screen keeps waiting.
	Note string `json:"aviso,omitempty"`
	Back string `json:"volta,omitempty"`
}

// pairNote is what the screen says of an answer refused.
func pairNote(why string) string {
	switch why {
	case phone.RefusedKey:
		return "O celular respondeu, mas com uma chave que este computador não conhece. Veja no celular o que fazer."
	case phone.RefusedSign:
		return "O celular respondeu, mas a confirmação não conferiu. Tente de novo no celular."
	}
	return "O celular mandou uma resposta que este computador não entendeu. Feche o app do celular, abra de novo e leia o QR."
}

// QRPath is a QR code as the size and the path of an SVG, so that the page
// can redraw it without markup (only setAttribute of numbers and letters).
type QRPath struct {
	N int    `json:"n"`
	D string `json:"d"`
}

func qrOf(text string) QRPath {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return QRPath{}
	}
	var b strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	return QRPath{N: code.Size + 8, D: b.String()}
}

// SVG draws q inline (no image request: the CSP stays strict).
func (q QRPath) SVG() template.HTML {
	if q.N == 0 {
		return ""
	}
	return template.HTML(fmt.Sprintf(`<svg class="qr" id="qr" viewBox="0 0 %d %d" role="img" aria-label="QR para parear o celular" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#101828" d="%s"/></svg>`,
		q.N, q.N, q.N, q.N, q.D)) // built only from numbers and the letters M h v z
}
