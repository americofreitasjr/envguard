package phone

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// Pairing (doc 06 §39.5): after the method already configured approved it,
// this program leaves the pairing data in the relay under a short code; the
// app of the phone takes it with the code (typed, or from the QR), creates
// its passkey on the site of the page and its subscription to notices, and
// leaves both in a fresh topic; this program checks the passkey against the
// challenge it made and saves the phone. The code is read once (the relay
// deletes on read) and lasts 5 minutes in the relay.

// codeAlphabet has no 0/O, 1/I/L: the code is typed on a phone.
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewCode is an 8-character code (about 39 bits), shown as XXXX-XXXX.
func NewCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 8)
	for i, v := range b {
		out[i] = codeAlphabet[int(v)%len(codeAlphabet)]
	}
	return string(out[:4]) + "-" + string(out[4:]), nil
}

// codeTopic is the topic of the pairing data of code.
func codeTopic(code string) string {
	return "p-" + strings.ToLower(strings.ReplaceAll(code, "-", ""))
}

// Offer is what the phone reads with the code.
type Offer struct {
	V         int    `json:"v"`
	Topic     string `json:"t"`  // where the phone answers
	Challenge string `json:"ch"` // base64url, of the passkey to create
	UserID    string `json:"u"`  // base64url, user handle of the passkey
	Computer  string `json:"c"`
	Expires   int64  `json:"x"`
}

// Answer is what the phone leaves in Offer.Topic.
type pairAnswer struct {
	Reg   json.RawMessage `json:"reg"`
	Sub   json.RawMessage `json:"sub"`
	Name  string          `json:"n"`
	VAPID struct {
		Public  string `json:"pub"`
		Private string `json:"priv"`
	} `json:"vk"`
}

// Pairing is one pairing in progress.
type Pairing struct {
	Relay     Relay
	Code      string
	offer     Offer
	challenge []byte
	userID    []byte
	now       func() time.Time
}

// StartPairing leaves the offer in the relay and returns the pairing.
func StartPairing(ctx context.Context, relay Relay, computer string, userID []byte, now func() time.Time) (*Pairing, error) {
	if now == nil {
		now = time.Now
	}
	code, err := NewCode()
	if err != nil {
		return nil, err
	}
	topic, err := NewTopic("r-")
	if err != nil {
		return nil, err
	}
	ch := make([]byte, 32)
	if _, err := rand.Read(ch); err != nil {
		return nil, err
	}
	p := &Pairing{Relay: relay, Code: code, challenge: ch, userID: userID, now: now}
	p.offer = Offer{V: 1, Topic: topic, Challenge: b64(ch), UserID: b64(userID), Computer: computer, Expires: now().Add(5 * time.Minute).Unix()}
	b, _ := json.Marshal(p.offer)
	if err := relay.Leave(ctx, codeTopic(code), string(b)); err != nil {
		return nil, err
	}
	return p, nil
}

// Link is the address of the QR: the page of the phone with the relay and
// the code after # (never sent to the site).
func (p *Pairing) Link() string {
	return PageURL + "#r=" + p.Relay.Base + "&c=" + p.Code
}

// Wait waits for the answer of the phone and checks it. The phone is told
// "pareado" only after Save succeeded.
func (p *Pairing) Wait(ctx context.Context, poll time.Duration, save func(keystore.Phone) error) (keystore.Phone, error) {
	for {
		msg, err := p.Relay.Wait(ctx, p.offer.Topic, poll)
		if err != nil {
			return keystore.Phone{}, err
		}
		ph, err := p.check(msg)
		if err != nil {
			continue // not the phone's answer: keep waiting until the deadline
		}
		if err := save(ph); err != nil {
			return keystore.Phone{}, err
		}
		_ = p.Relay.Leave(ctx, p.offer.Topic+"-ok", `{"ok":true}`)
		return ph, nil
	}
}

func (p *Pairing) check(msg string) (keystore.Phone, error) {
	var a pairAnswer
	if err := decode(msg, &a); err != nil || len(a.Reg) == 0 || len(a.Sub) == 0 {
		return keystore.Phone{}, ErrRejected
	}
	var sub webpush.Subscription
	if err := json.Unmarshal(a.Sub, &sub); err != nil || !strings.HasPrefix(sub.Endpoint, "https://") || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		return keystore.Phone{}, ErrRejected
	}
	if !validVAPID(a.VAPID.Public, 65) || !validVAPID(a.VAPID.Private, 32) {
		return keystore.Phone{}, ErrRejected
	}
	name := cleanName(a.Name)
	pk, err := register(a.Reg, p.userID, p.challenge, name, p.now())
	if err != nil {
		return keystore.Phone{}, err
	}
	return keystore.Phone{Name: name, Passkey: pk, Subscription: a.Sub, VAPIDPublic: a.VAPID.Public, VAPIDPrivate: a.VAPID.Private, Created: pk.Created}, nil
}

// validVAPID: base64url (no padding) of n bytes.
func validVAPID(s string, n int) bool {
	b, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil && len(b) == n
}

// cleanName: one line, at most 40 characters; empty becomes "Celular".
func cleanName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for utf8.RuneCountInString(s) > 40 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	if s == "" {
		return "Celular"
	}
	return s
}

// UserIDFrom decodes a user handle of an Offer (tests and the page).
func UserIDFrom(s string) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, errors.New("usuário inválido")
	}
	return b, nil
}
