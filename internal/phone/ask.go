package phone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	// Command and Folder go only in the notice, encrypted to the phone. The
	// copy left in the relay says there is one to see on the computer (doc
	// 06 §43, R49). Partial: what the phone shows is not everything.
	Command string
	Folder  string
	Partial bool
	// NoNotice, if set, is called when no phone could be sent the notice: only
	// the copy in the relay is there, and nobody was called.
	NoNotice  func()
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
	payload, err := json.Marshal(n)
	if err != nil {
		return Decision{}, err
	}
	n.Command, n.Folder, n.Partial = "", "", n.Partial || n.Command != ""
	left, err := json.Marshal(n)
	if err != nil {
		return Decision{}, err
	}
	// deliver sends the notice to every phone and leaves the request in each
	// phone's topic, for the app to find without the notice (doc 06 §40.3).
	deliver := func() int {
		sent, pushed := 0, false
		for _, p := range cfg.Phones {
			var sub webpush.Subscription
			if json.Unmarshal(p.Subscription, &sub) == nil && send(ctx, payload, &sub, p) == nil {
				sent++
				pushed = true
			}
			if relay.Leave(ctx, PhoneTopic(p), string(left)) == nil {
				sent++
			}
		}
		if !pushed && r.NoNotice != nil {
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
		msg, err := relay.Wait(ctx, topic, poll)
		if err != nil {
			return Decision{}, err
		}
		var deny struct {
			Deny bool `json:"negar"`
		}
		if decode(msg, &deny) == nil && deny.Deny {
			return Decision{}, nil
		}
		ph, err := Verify([]byte(msg), cfg.PasskeyUser, cfg.Phones, r.Challenge)
		if err == nil {
			return Decision{Approved: true, Phone: ph}, nil
		}
	}
}

// RelayOf is the relay of cfg, with client c (nil: the default).
func RelayOf(cfg keystore.Config, c *http.Client) Relay {
	return Relay{Base: cfg.PhoneRelay, HTTP: c}
}
