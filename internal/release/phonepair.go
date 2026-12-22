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
	Timeout  time.Duration // 5 minutes by default
	Poll     time.Duration // 2 seconds by default
}

// PairPhone is the continuation of the pairing.
func PairPhone(pp PhonePairing) Continuation {
	return func(ctx context.Context, _ *Grant, mount Mount, base string) (string, <-chan error, error) {
		timeout, poll := pp.Timeout, pp.Poll
		if timeout <= 0 {
			timeout = 5 * time.Minute
		}
		if poll <= 0 {
			poll = 2 * time.Second
		}
		relay := phone.Relay{Base: pp.Relay, HTTP: pp.HTTP}
		p, err := phone.StartPairing(ctx, relay, pp.Computer, pp.UserID, pp.Now)
		if err != nil {
			return "", nil, fmt.Errorf("o retransmissor não respondeu: %w", err)
		}
		back := ""
		if pp.Back != nil && LocalPage(pp.Back()) {
			back = pp.Back()
		}
		done := make(chan error, 1)
		var mu sync.Mutex
		state := struct {
			Waiting bool   `json:"esperando"`
			Name    string `json:"pareado,omitempty"`
			Error   string `json:"erro,omitempty"`
			Back    string `json:"volta,omitempty"`
		}{Waiting: true, Back: back}
		go func() {
			wctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			ph, err := p.Wait(wctx, poll, pp.Save)
			mu.Lock()
			state.Waiting = false
			if err != nil {
				state.Error = "O celular não pareou a tempo. Peça um novo código na Configuração."
				if wctx.Err() == nil {
					state.Error = "Não foi possível gravar o celular: " + err.Error()
				}
			} else {
				state.Name = ph.Name
			}
			mu.Unlock()
			if err != nil && wctx.Err() != nil {
				err = ErrExpired
			}
			// The page takes the result before the server ends.
			time.Sleep(2 * poll)
			done <- err
		}()
		short := strings.TrimPrefix(strings.TrimSuffix(pp.Relay, ".workers.dev"), "https://"+phone.RelayWorkerName+".")
		mount("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = phonePairTmpl.Execute(w, map[string]any{
				"QR": qrSVG(p.Link()), "Code": p.Code, "Relay": short,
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

// qrSVG draws text as an inline SVG QR code (no image request: the CSP
// stays strict).
func qrSVG(text string) template.HTML {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	var b strings.Builder
	n := code.Size + 8
	fmt.Fprintf(&b, `<svg class="qr" viewBox="0 0 %d %d" role="img" aria-label="QR para parear o celular" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#101828" d="`, n, n, n, n)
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
