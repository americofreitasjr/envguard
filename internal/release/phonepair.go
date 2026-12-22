package release

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/webui"
	"rsc.io/qr"
)

//go:embed phone_pair.html
var phonePairHTML string

var phonePairTmpl = template.Must(template.New("celular").Funcs(webui.Funcs()).Parse(phonePairHTML))

// PhonePairing pairs a phone after the method already configured approved
// it (doc 06 §39.5): the offer goes to the relay, the page shows the QR and
// the code, and the phone is saved when its passkey checks.
type PhonePairing struct {
	Relay    string // https address of the relay
	UserID   []byte
	Computer string
	Now      func() time.Time
	Back     func() string
	Save     func(keystore.Phone) error
	HTTP     *http.Client
	Timeout  time.Duration // how long the screen waits; 15 minutes by default
	Poll     time.Duration // 2 seconds by default
	Renew    time.Duration // a new QR this long after the last (doc 06 §40.3)
}

// PairPhone is the continuation of the pairing.
func PairPhone(pp PhonePairing) Continuation {
	return func(ctx context.Context, _ *Grant, mount Mount, base string) (string, <-chan error, error) {
		timeout, poll := pp.Timeout, pp.Poll
		if timeout <= 0 {
			timeout = 15 * time.Minute
		}
		if poll <= 0 {
			poll = 2 * time.Second
		}
		relay := phone.Relay{Base: pp.Relay, HTTP: pp.HTTP}
		back := ""
		if pp.Back != nil && LocalPage(pp.Back()) {
			back = pp.Back()
		}
		var mu sync.Mutex
		state := pairState{Waiting: true, Back: back}
		shown := make(chan struct{})
		var shownOnce sync.Once
		show := func(p *phone.Pairing) {
			mu.Lock()
			state.Gen++
			state.Code = p.Code
			state.QR = qrOf(p.Link())
			mu.Unlock()
			shownOnce.Do(func() { close(shown) })
		}
		done := make(chan error, 1)
		pctx, pcancel := context.WithTimeout(ctx, timeout)
		go func() {
			defer pcancel()
			ph, err := phone.Pair(pctx, relay, pp.Computer, pp.UserID, pp.Now, poll, pp.Renew, show, pp.Save)
			mu.Lock()
			state.Waiting = false
			if err != nil {
				state.Error = "O celular não pareou a tempo. Peça um novo código na Configuração."
				if pctx.Err() == nil {
					state.Error = "Não foi possível parear: " + err.Error()
				}
			} else {
				state.Name = ph.Name
			}
			mu.Unlock()
			if err != nil && pctx.Err() != nil {
				err = ErrExpired
			}
			shownOnce.Do(func() { close(shown) })
			// The page takes the result before the server ends.
			time.Sleep(2 * poll)
			done <- err
		}()
		<-shown
		mu.Lock()
		failed := state.Gen == 0
		mu.Unlock()
		if failed {
			<-done
			return "", nil, fmt.Errorf("o retransmissor não respondeu")
		}
		short := strings.TrimPrefix(strings.TrimSuffix(pp.Relay, ".workers.dev"), "https://"+phone.RelayWorkerName+".")
		mount("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			mu.Lock()
			q, code := state.QR, state.Code
			mu.Unlock()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = phonePairTmpl.Execute(w, map[string]any{
				"QR": q.SVG(), "Code": code, "Relay": short,
				"Status": base + "/estado", "Back": back,
			})
		})
		mount("/estado", func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			writeJSON(w, http.StatusOK, state)
		})
		return base + "/", done, nil
	}
}

// pairState is what …/estado says to the page: waiting, the current QR and
// code (they change while it waits, doc 06 §40.3), and the result.
type pairState struct {
	Waiting bool   `json:"esperando"`
	Gen     int    `json:"geracao"`
	Code    string `json:"codigo,omitempty"`
	QR      QRPath `json:"qr"`
	Name    string `json:"pareado,omitempty"`
	Error   string `json:"erro,omitempty"`
	Back    string `json:"volta,omitempty"`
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
