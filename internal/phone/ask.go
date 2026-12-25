package phone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// Request is what the phone shows (doc 06 §39.5): the operation, the
// project, the environment and the computer. Never a value.
type Request struct {
	Op       string // "Liberar os segredos?"
	Project  string
	Env      string
	Computer string
	// Command and Folder go in the notice and in the copy left in the relay,
	// both encrypted to the phone (doc 06 §43 and §49.2, R49). Partial: what
	// the phone shows is not everything.
	Command string
	Folder  string
	Partial bool
	// NoNotice, if set, is called when no phone could be sent the notice: only
	// the copy in the relay is there, and nobody was called.
	NoNotice func()
	// RelayDown, if set, hears that the relay is not working, in words for
	// the person: the answer of the phone has no way back.
	RelayDown func(error)
	Challenge []byte // the request hash: the phone signs exactly this
	Expires   time.Time
}

// notice is the content of the notice, encrypted to each phone.
type notice struct {
	V         int      `json:"v"`
	ID        string   `json:"id"`
	Op        string   `json:"o"`
	Project   string   `json:"p"`
	Env       string   `json:"e,omitempty"`
	Computer  string   `json:"c"`
	Command   string   `json:"m,omitempty"`
	Folder    string   `json:"d,omitempty"`
	Partial   bool     `json:"f,omitempty"`
	Challenge string   `json:"ch"`
	Topic     string   `json:"t"`
	Relay     string   `json:"r"`
	Creds     []string `json:"k"`
	Expires   int64    `json:"x"`
	Key       string   `json:"s,omitempty"` // encrypts the answer (doc 06 §49.2)
}

// Decision is the answer of a phone.
type Decision struct {
	Approved bool
	Phone    keystore.Phone // the phone that signed (Approved)
}

// ErrNotSent: no phone could be reached (the notice service refused all).
var ErrNotSent = errors.New("o aviso não chegou a nenhum celular")

// Sender sends one notice; tests replace it.
type Sender func(ctx context.Context, payload []byte, sub *webpush.Subscription, p keystore.Phone) error

// SendPush is the Sender of the Web Push services.
func SendPush(ctx context.Context, payload []byte, sub *webpush.Subscription, p keystore.Phone) error {
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub, &webpush.Options{
		Subscriber:      "https://github.com/americofreitasjr/envguard",
		VAPIDPublicKey:  p.VAPIDPublic,
		VAPIDPrivateKey: p.VAPIDPrivate,
		TTL:             300,
		Urgency:         webpush.UrgencyHigh,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("o serviço de avisos respondeu %d", resp.StatusCode)
	}
	return nil
}

// Ask sends r to every paired phone and waits, until ctx ends, for a signed
// answer. Answers that do not check are ignored (they cannot approve); "não
// fui eu" denies. It returns ctx.Err() when nothing valid came.
//
// Each value from again sends the notice once more ("Mandar de novo", doc 06
// §40.3); nil: no resend.
func Ask(ctx context.Context, cfg keystore.Config, r Request, send Sender, relay Relay, poll time.Duration, again <-chan struct{}) (Decision, error) {
	if len(cfg.Phones) == 0 || cfg.PhoneRelay == "" {
		return Decision{}, errors.New("nenhum celular pareado")
	}
	if send == nil {
		send = SendPush
	}
	topic, err := NewTopic("a-")
	if err != nil {
		return Decision{}, err
	}
	n := notice{V: 1, ID: topic[2:14], Op: r.Op, Project: r.Project, Env: r.Env, Computer: r.Computer, Command: r.Command, Folder: r.Folder, Partial: r.Partial,
		Challenge: b64(r.Challenge), Topic: topic, Relay: relay.Base, Expires: r.Expires.Unix()}
	for _, p := range cfg.Phones {
		n.Creds = append(n.Creds, b64(p.Passkey.ID))
	}
	// The answer comes encrypted with a key of this request, which goes to
	// the phones with it (doc 06 §49.2). Phones paired before that, on the
	// person's own relay, go on as they were.
	key, err := newKey()
	if err != nil {
		return Decision{}, err
	}
	old := !IsCommon(relay.Base) && slices.ContainsFunc(cfg.Phones, func(p keystore.Phone) bool { return len(p.Key) == 0 })
	keyed := n
	keyed.Key = b64(key)
	payload, err := json.Marshal(keyed)
	if err != nil {
		return Decision{}, err
	}
	payloadOld, err := json.Marshal(n)
	if err != nil {
		return Decision{}, err
	}
	// copyFor is what is left in the topic of p: the whole request,
	// encrypted, or for a phone without a key the one without the command.
	copyFor := func(p keystore.Phone) string {
		if len(p.Key) > 0 {
			if s, err := Seal(p.Key, PhoneTopic(p), payload); err == nil && len(s) <= maxMessage {
				return s
			}
			less := keyed
			less.Command, less.Folder, less.Partial = "", "", true
			b, _ := json.Marshal(less)
			s, _ := Seal(p.Key, PhoneTopic(p), b)
			return s
		}
		if !old {
			return "" // nothing readable in the common relay
		}
		less := n
		less.Command, less.Folder, less.Partial = "", "", n.Partial || n.Command != ""
		b, _ := json.Marshal(less)
		return string(b)
	}
	relayDown := func(err error) {
		if r.RelayDown != nil && ctx.Err() == nil {
			r.RelayDown(relay.explain(err))
		}
	}
	// deliver sends the notice to every phone and leaves the request in each
	// phone's topic, for the app to find without the notice (doc 06 §40.3).
	deliver := func() int {
		sent, pushed := 0, false
		var down error
		for _, p := range cfg.Phones {
			content := payload
			if len(p.Key) == 0 && old {
				content = payloadOld
			}
			var sub webpush.Subscription
			if json.Unmarshal(p.Subscription, &sub) == nil && send(ctx, content, &sub, p) == nil {
				sent++
				pushed = true
			}
			if c := copyFor(p); c != "" {
				if err := relay.Leave(ctx, PhoneTopic(p), c); err == nil {
					sent++
				} else {
					down = err
				}
			}
		}
		if down != nil {
			relayDown(down)
		} else if !pushed && r.NoNotice != nil {
			r.NoNotice()
		}
		return sent
	}
	if deliver() == 0 {
		return Decision{}, ErrNotSent
	}
	if again != nil {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case _, ok := <-again:
					if !ok {
						return
					}
					deliver()
				}
			}
		}()
	}
	for {
		msg, err := relay.wait(ctx, topic, poll, relayDown)
		if err != nil {
			return Decision{}, err
		}
		plain, err := Open(key, topic, msg)
		if err != nil {
			if !old {
				continue // not from a phone that has the request
			}
			plain = []byte(msg)
		}
		var deny struct {
			Deny bool `json:"negar"`
		}
		if decode(string(plain), &deny) == nil && deny.Deny {
			return Decision{}, nil
		}
		ph, err := Verify(plain, cfg.PasskeyUser, cfg.Phones, r.Challenge)
		if err == nil {
			return Decision{Approved: true, Phone: ph}, nil
		}
	}
}

// RelayOf is the relay of cfg, with client c (nil: the default).
func RelayOf(cfg keystore.Config, c *http.Client) Relay {
	return Relay{Base: cfg.PhoneRelay, HTTP: c}
}
