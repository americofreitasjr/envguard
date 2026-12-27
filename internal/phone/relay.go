package phone

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// CommonRelay is the relay the project keeps for everyone (doc 06 §49.3): it
// comes chosen, and asks nothing. Empty: this version offers only the
// person's own. The app of the phone has the same address (COMUM in app.js;
// a test compares them).
var CommonRelay = "https://retransmissor-envguard.americofreitas.dev"

// RelayGuideURL is the documentation of who uses their own relay.
const RelayGuideURL = "https://github.com/americofreitasjr/envguard/blob/main/docs/retransmissor.md"

// maxMessage is what a relay takes in one message.
const maxMessage = 4096

// IsCommon tells whether relay is the one of the project.
func IsCommon(relay string) bool { return CommonRelay != "" && relay == CommonRelay }

// ShortRelay is the relay as the person types it: nothing for the common one,
// the subdomain for a worker named as the guide says, or the address.
func ShortRelay(relay string) string {
	if IsCommon(relay) {
		return ""
	}
	pre, suf := "https://"+RelayWorkerName+".", ".workers.dev"
	if strings.HasPrefix(relay, pre) && strings.HasSuffix(relay, suf) {
		return strings.TrimSuffix(strings.TrimPrefix(relay, pre), suf)
	}
	return relay
}

// statusError is a relay that answered, but not what it should.
type statusError int

func (e statusError) Error() string { return fmt.Sprintf("o retransmissor respondeu %d", int(e)) }

// errNotKept: the relay took a message and does not have it.
var errNotKept = errors.New("o retransmissor não guardou a mensagem")

// keptWait is between the tries of taking the test message back: a KV of the
// Cloudflare may take a moment.
var keptWait = 500 * time.Millisecond

// Check leaves a test message in the relay and takes it back, before the
// pairing (doc 06 §49.1). The error says what to do.
func (r Relay) Check(ctx context.Context) error {
	topic, err := NewTopic("teste-")
	if err != nil {
		return err
	}
	if err := r.Leave(ctx, topic, "teste"); err != nil {
		return r.explain(err)
	}
	for i := 0; ; i++ {
		m, err := r.Take(ctx, topic)
		if err != nil {
			return r.explain(err)
		}
		if m == "teste" {
			return nil
		}
		if m != "" || i == 3 {
			return r.explain(errNotKept)
		}
		select {
		case <-ctx.Done():
			return r.explain(ctx.Err())
		case <-time.After(keptWait):
		}
	}
}

// explain says to the person what is wrong with the relay.
func (r Relay) explain(err error) error {
	host := strings.TrimPrefix(r.Base, "https://")
	var st statusError
	code := 0
	if errors.As(err, &st) {
		code = int(st)
	}
	if IsCommon(r.Base) {
		if code == http.StatusTooManyRequests {
			return errors.New("O retransmissor do EnvGuard está no limite de uso agora. Tente de novo mais tarde, ou use o seu.")
		}
		return errors.New("O retransmissor do EnvGuard não respondeu. Confira a conexão e tente de novo, ou use o seu.")
	}
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound:
		return fmt.Errorf("O endereço %s não existe. Confira se foi digitado certo.", host)
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("O retransmissor %s está no limite de uso agora. Tente de novo mais tarde.", host)
	case errors.Is(err, errNotKept) || code >= 500:
		return fmt.Errorf("O retransmissor %s respondeu, mas não guardou a mensagem de teste. Falta o armazenamento: publique de novo como diz a documentação.", host)
	case code != 0:
		return fmt.Errorf("O endereço %s respondeu, mas não é o retransmissor do EnvGuard. Publique o código da documentação nele.", host)
	}
	return fmt.Errorf("O retransmissor %s não respondeu. Confira a conexão e o endereço e tente de novo.", host)
}
