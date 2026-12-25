package phone

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
)

// Pairing (doc 06 §39.5): after the method already configured approved it,
// this program leaves the pairing data in the relay, encrypted with the code
// of the QR; the
// app of the phone takes it with the code (typed, or from the QR), creates
// its passkey on the site of the page and its subscription to notices, and
// leaves both in a fresh topic; this program checks the passkey against the
// challenge it made and saves the phone. The code is read once (the relay
// deletes on read) and lasts 5 minutes in the relay.

// codeAlphabet has no 0/O, 1/I/L: the code is typed on a phone.
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

// codeLen is the size of the code: about 98 bits, since the key of the
// pairing comes from it (doc 06 §49.2).
const codeLen = 20

// NewCode is a new code, shown in groups of 4.
func NewCode() (string, error) {
	var out strings.Builder
	for i := range codeLen {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		if err != nil {
			return "", err
		}
		if i > 0 && i%4 == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(codeAlphabet[n.Int64()])
	}
	return out.String(), nil
}

// Offer is what the phone reads with the code.
type Offer struct {
	V         int    `json:"v"`
	Topic     string `json:"t"`  // where the phone answers
	Challenge string `json:"ch"` // base64url, of the passkey to create
	UserID    string `json:"u"`  // base64url, user handle of the passkey to create
	// Users are the user handles of the phones already paired, for the app to
	// tell a key of this computer from another's (doc 06 §46.2). They do not
	// say where the requests are.
	Users    []string `json:"us,omitempty"`
	Computer string   `json:"c"`
	Expires  int64    `json:"x"`
	// Phones are the names of the phones already paired: the app asks
	// whether it is one of them (doc 06 §45). Only names: the IDs of the
	// passkeys stay out, since each one says where that phone's requests are.
	Phones []string `json:"n,omitempty"`
	// Key encrypts the requests to this phone (doc 06 §49.2).
	Key []byte `json:"k"`
}

// Answer is what the phone leaves in Offer.Topic.
type pairAnswer struct {
	// Reg is a new passkey; Get, in its place, is the signature of the
	// passkey the phone already had (doc 06 §45).
	Reg   json.RawMessage `json:"reg"`
	Get   json.RawMessage `json:"get"`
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
	key       []byte // of the messages of this pairing, from the code
	offer     Offer
	challenge []byte
	userID    []byte // of the phones paired before each had its own
	newUser   []byte // of the passkey this pairing creates
	known     []keystore.Phone
	now       func() time.Time
	// Refused, if set (by show, before the wait), hears why an answer was
	// refused: RefusedKey, RefusedSign or RefusedAnswer.
	Refused func(why string)
}

// Why an answer of the phone was refused; the app has a text for each.
const (
	RefusedKey    = "chave"      // a passkey this computer does not know
	RefusedSign   = "assinatura" // a known passkey, but the signature does not check
	RefusedAnswer = "resposta"   // anything else
)

// Paired is the answer of a phone, checked.
type Paired struct {
	Phone keystore.Phone
	// Again: it is a phone already paired, which signed with its passkey;
	// Phone is that one with its new address for notices (doc 06 §45).
	Again bool
	// Later, set by save, leaves the answer to the phone for whoever calls
	// Answer: a new phone still needs an approval.
	Later  bool
	answer func(ok bool)
}

// Answer tells the phone whether it is paired.
func (p *Paired) Answer(ok bool) {
	if p.answer != nil {
		p.answer(ok)
	}
}

// answerTime bounds the last message to the phone, apart from the deadline
// of the pairing, which may have just passed.
const answerTime = 10 * time.Second

// StartPairing leaves the offer in the relay and returns the pairing. userID
// is the user handle of the known phones that have none of their own.
func StartPairing(ctx context.Context, relay Relay, computer string, userID []byte, known []keystore.Phone, now func() time.Time) (*Pairing, error) {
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
	newUser, err := passkey.NewUserID()
	if err != nil {
		return nil, err
	}
	codeTopic, key, err := CodeKeys(code)
	if err != nil {
		return nil, err
	}
	phoneKey, err := newKey()
	if err != nil {
		return nil, err
	}
	p := &Pairing{Relay: relay, Code: code, key: key, challenge: ch, userID: userID, newUser: newUser, known: known, now: now}
	p.offer = Offer{V: 2, Key: phoneKey, Topic: topic, Challenge: b64(ch), UserID: b64(newUser), Computer: computer, Expires: now().Add(5 * time.Minute).Unix()}
	for _, k := range known {
		p.offer.Phones = append(p.offer.Phones, k.Name)
		if u := b64(k.UserID(userID)); !slices.Contains(p.offer.Users, u) {
			p.offer.Users = append(p.offer.Users, u)
		}
	}
	b, _ := json.Marshal(p.offer)
	msg, err := Seal(key, codeTopic, b)
	if err != nil {
		return nil, err
	}
	if err := relay.Leave(ctx, codeTopic, msg); err != nil {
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
// "pareado" only after save succeeded, or by Answer when save set Later.
func (p *Pairing) Wait(ctx context.Context, poll time.Duration, save func(*Paired) error) (keystore.Phone, error) {
	for {
		msg, err := p.Relay.Wait(ctx, p.offer.Topic, poll)
		if err != nil {
			return keystore.Phone{}, err
		}
		// What does not open is not from who read the QR (R56).
		plain, err := Open(p.key, p.offer.Topic, msg)
		msg = string(plain)
		var pd *Paired
		if err == nil {
			pd, err = p.check(msg)
		}
		if err != nil {
			// Only who read the code knows this topic: say it, or the phone
			// and the computer wait for each other (doc 06 §45.2). The phone
			// may answer again.
			why := p.why(msg)
			p.tell(ctx, map[string]any{"ok": false, "m": why})
			if p.Refused != nil {
				p.Refused(why)
			}
			continue
		}
		pd.answer = func(ok bool) { p.tell(ctx, map[string]any{"ok": ok}) }
		if err := save(pd); err != nil {
			if err != errAlready {
				pd.Answer(false)
			}
			return keystore.Phone{}, err
		}
		if !pd.Later {
			pd.Answer(true)
		}
		return pd.Phone, nil
	}
}

// tell leaves m for the phone.
func (p *Pairing) tell(ctx context.Context, m map[string]any) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerTime)
	defer cancel()
	b, _ := json.Marshal(m)
	if msg, err := Seal(p.key, p.offer.Topic+"-ok", b); err == nil {
		_ = p.Relay.Leave(actx, p.offer.Topic+"-ok", msg)
	}
}

// why says what is wrong with msg, which check refused. It decides nothing.
func (p *Pairing) why(msg string) string {
	var a struct {
		Get struct {
			RawID string `json:"rawId"`
		} `json:"get"`
	}
	if decode(msg, &a) != nil || a.Get.RawID == "" {
		return RefusedAnswer
	}
	for _, k := range p.known {
		if b64(k.Passkey.ID) == a.Get.RawID {
			return RefusedSign
		}
	}
	return RefusedKey
}

// relinkChallenge is what a phone already paired signs to receive the notices
// again (doc 06 §45). It is made from the challenge of the pairing, never
// that challenge itself: a QR made by another program cannot turn the
// signature into the approval of a request, whose challenge is its hash. It
// also covers the relay and the address of the notices, so nobody on the way
// changes them.
func relinkChallenge(challenge, relay string, sub webpush.Subscription, vapidPublic string) []byte {
	h := sha256.Sum256([]byte(strings.Join([]string{"envguard-religar-1", challenge, relay, sub.Endpoint, sub.Keys.P256dh, sub.Keys.Auth, vapidPublic}, "\n")))
	return h[:]
}

func (p *Pairing) check(msg string) (*Paired, error) {
	var a pairAnswer
	if err := decode(msg, &a); err != nil || (len(a.Reg) == 0) == (len(a.Get) == 0) || len(a.Sub) == 0 {
		return nil, ErrRejected
	}
	var sub webpush.Subscription
	if err := json.Unmarshal(a.Sub, &sub); err != nil || !strings.HasPrefix(sub.Endpoint, "https://") || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		return nil, ErrRejected
	}
	if !validVAPID(a.VAPID.Public, 65) || !validVAPID(a.VAPID.Private, 32) {
		return nil, ErrRejected
	}
	if len(a.Get) > 0 {
		if len(p.known) == 0 {
			return nil, ErrRejected
		}
		ph, err := Verify(a.Get, p.userID, p.known, relinkChallenge(p.offer.Challenge, p.Relay.Base, sub, a.VAPID.Public))
		if err != nil {
			return nil, err
		}
		ph.Subscription, ph.VAPIDPublic, ph.VAPIDPrivate, ph.Key = a.Sub, a.VAPID.Public, a.VAPID.Private, p.offer.Key
		return &Paired{Phone: ph, Again: true}, nil
	}
	name := cleanName(a.Name)
	pk, err := register(a.Reg, p.newUser, p.challenge, name, p.now())
	if err != nil {
		return nil, err
	}
	return &Paired{Phone: keystore.Phone{Name: name, Passkey: pk, Subscription: a.Sub, VAPIDPublic: a.VAPID.Public, VAPIDPrivate: a.VAPID.Private, Created: pk.Created, User: p.newUser, Key: p.offer.Key}}, nil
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
