package setup

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/phone"
)

// phoneState is what …/celular/estado says to the page (the same fields as
// the pairing page of the Configuração, doc 06 §40.3): the current QR and
// code while it waits, then the result. Back is where the page goes when
// the phone paired.
type phoneState struct {
	Waiting bool   `json:"esperando"`
	Gen     int    `json:"geracao"`
	Code    string `json:"codigo,omitempty"`
	QR      qrPath `json:"qr"`
	Name    string `json:"pareado,omitempty"`
	Error   string `json:"erro,omitempty"`
	Back    string `json:"volta,omitempty"`
}

// qrPath is a QR as the size and the path of an SVG: the page redraws it
// with setAttribute only.
type qrPath struct {
	N int    `json:"n"`
	D string `json:"d"`
}

func qrOf(text string) qrPath {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return qrPath{}
	}
	var b strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	return qrPath{N: code.Size + 8, D: b.String()}
}

// SVG draws q inline.
func (q qrPath) SVG() template.HTML {
	if q.N == 0 {
		return ""
	}
	return template.HTML(fmt.Sprintf(`<svg class="qr" id="qr" viewBox="0 0 %d %d" role="img" aria-label="QR para parear o celular" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#101828" d="%s"/></svg>`,
		q.N, q.N, q.N, q.N, q.D)) // built only from numbers and the letters M h v z
}

// phonePairing is the pairing of the setup in progress.
type phonePairing struct {
	relay  string
	cancel context.CancelFunc
	mu     sync.Mutex
	st     phoneState
	err    error // why the pairing ended without a phone
}

func (p *phonePairing) snapshot() phoneState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

func (p *phonePairing) failure() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *phonePairing) stop() { p.cancel() }

// relayError says which address was tried and what happened there: a typing
// mistake is seen at once.
func relayError(relay string, err error) error {
	host := strings.TrimPrefix(relay, "https://")
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return fmt.Errorf("O endereço %s não existe. Confira se foi digitado certo.", host)
	case err != nil && strings.Contains(err.Error(), "respondeu "):
		return fmt.Errorf("O retransmissor %s respondeu com erro (%s). Confira o worker na Cloudflare e tente de novo.", host, err.Error()[strings.LastIndex(err.Error(), "respondeu ")+len("respondeu "):])
	}
	return fmt.Errorf("O retransmissor %s não respondeu. Confira a conexão e o endereço e tente de novo.", host)
}

// startPhone checks the published page of the phone (R40) and starts the
// pairing; it returns once the first QR exists. saved is called (from
// another goroutine) with the phone that checked and the user handle of its
// passkey; an error there leaves the phone unpaired.
func startPhone(ctx context.Context, ps *PhoneSetup, relay string, timeout time.Duration, now func() time.Time,
	saved func(keystore.Phone, []byte) error) (*phonePairing, error) {
	if ps.Page != "-" {
		page := ps.Page
		if page == "" {
			page = phone.PageURL
		}
		if err := phone.CheckPage(ctx, ps.HTTP, page); err != nil {
			return nil, fmt.Errorf("O app do celular publicado não confere com esta versão do EnvGuard: %v", err)
		}
	}
	userID, err := passkey.NewUserID()
	if err != nil {
		return nil, err
	}
	poll := ps.Poll
	if poll <= 0 {
		poll = 2 * time.Second
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	p := &phonePairing{relay: relay, cancel: cancel, st: phoneState{Waiting: true}}
	first := make(chan struct{})
	var once sync.Once
	show := func(x *phone.Pairing) {
		p.mu.Lock()
		p.st.Gen++
		p.st.Code, p.st.QR = x.Code, qrOf(x.Link())
		p.mu.Unlock()
		once.Do(func() { close(first) })
	}
	computer := ps.Computer
	if computer == "" {
		computer = "este computador"
	}
	go func() {
		defer cancel()
		ph, err := phone.Pair(pctx, phone.Relay{Base: relay, HTTP: ps.HTTP}, computer, userID, nil, now, poll, ps.Renew, show,
			func(pd *phone.Paired) error { return saved(pd.Phone, userID) })
		p.mu.Lock()
		p.st.Waiting = false
		if err != nil {
			p.err = err
			p.st.Error = "O celular não pareou a tempo. Volte e tente de novo."
			if pctx.Err() == nil {
				p.st.Error = "Não foi possível parear: " + err.Error()
			}
		} else {
			p.st.Name = ph.Name
		}
		p.mu.Unlock()
		once.Do(func() { close(first) })
	}()
	<-first
	if st := p.snapshot(); st.Gen == 0 {
		cancel()
		if strings.Contains(st.Error, "respondeu 404") {
			// A worker that answers, but not with the code of the guide (the
			// worker of the spike, in the test of the rc.17).
			return nil, fmt.Errorf("Esse worker respondeu, mas não é o retransmissor do EnvGuard. Abra o worker na Cloudflare, troque o código pelo do passo a passo e implante.")
		}
		return nil, relayError(relay, p.failure())
	}
	return p, nil
}

// shortRelay is the relay as the person typed it: the subdomain of the
// worker named as the guide says.
func shortRelay(relay string) string {
	pre, suf := "https://"+phone.RelayWorkerName+".", ".workers.dev"
	if strings.HasPrefix(relay, pre) && strings.HasSuffix(relay, suf) {
		return strings.TrimSuffix(strings.TrimPrefix(relay, pre), suf)
	}
	return relay
}
