// Package phone approves a request on the phone (doc 06 §39.5): the request
// goes to the phone as an encrypted notice (Web Push), the person sees it in
// the EnvGuard app of the phone (a page installed on the home screen, served
// by the site of the project) and signs the request hash with a passkey of
// that phone. The signature comes back through a relay (the one of the
// project or the person's own, doc 06 §49), encrypted, and is checked here
// with go-webauthn.
//
// Nothing here is trusted to approve except the signature: the relay and
// the push service only carry the notice and the answer. A relay that drops
// or delays them only makes the request expire, and nothing is released
// (R41). The page of the phone is the one embedded in this program; before
// pairing and before each notice, the published page is compared with it
// (R40).
package phone

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// The site of the phone page: the passkeys of the phone belong to it.
const (
	RPID    = "americofreitasjr.github.io"
	Origin  = "https://" + RPID
	PageURL = Origin + "/envguard/celular/"
)

// RelayWorkerName is the name the guide gives the worker, so that the phone
// can be told only the account's subdomain.
const RelayWorkerName = "envguard-retransmissor"

var (
	// ErrRejected: an answer that is not a valid signature of the request.
	ErrRejected = errors.New("a assinatura do celular não confere")
	// ErrRelay: the relay address is not usable.
	ErrRelay = errors.New("endereço do retransmissor inválido: use o endereço https do worker")
)

// NormalizeRelay accepts the relay as the person pastes it: the full https
// address of the worker or only the subdomain of the account (the worker
// named RelayWorkerName on workers.dev). Empty is the common one, if this
// version has it.
func NormalizeRelay(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		if CommonRelay != "" {
			return CommonRelay, nil
		}
		return "", ErrRelay
	}
	if !strings.Contains(s, "/") && !strings.Contains(s, ".") {
		s = "https://" + RelayWorkerName + "." + strings.ToLower(s) + ".workers.dev"
	} else if !strings.Contains(s, "://") {
		// The address as the Cloudflare shows it, without https:// (rc.17).
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrRelay
	}
	return "https://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// Relay talks to the relay: the phone leaves a message in a
// topic, this program takes it (and the relay deletes it), and back.
type Relay struct {
	Base string
	HTTP *http.Client
}

func (r Relay) client() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func validTopic(t string) bool {
	if len(t) < 8 || len(t) > 80 {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// Take returns the message of topic, if there is one ("" otherwise).
func (r Relay) Take(ctx context.Context, topic string) (string, error) {
	if !validTopic(topic) {
		return "", errors.New("tópico inválido")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Base+"/t/"+topic, nil)
	if err != nil {
		return "", err
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	switch resp.StatusCode {
	case http.StatusOK:
		return string(b), nil
	case http.StatusNoContent:
		return "", nil
	}
	return "", statusError(resp.StatusCode)
}

// Leave leaves msg in topic, as the page of the phone would (the relay takes
// messages only from the origin of the page; this program says it is).
func (r Relay) Leave(ctx context.Context, topic, msg string) error {
	if !validTopic(topic) {
		return errors.New("tópico inválido")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Base+"/t/"+topic, strings.NewReader(msg))
	if err != nil {
		return err
	}
	req.Header.Set("Origin", Origin)
	req.Header.Set("Content-Type", "text/plain")
	resp, err := r.client().Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode)
	}
	return nil
}

// Wait asks the relay for topic every poll until a message comes or ctx
// ends. Failures of the relay are retried: only the deadline ends it.
func (r Relay) Wait(ctx context.Context, topic string, poll time.Duration) (string, error) {
	return r.wait(ctx, topic, poll, nil)
}

// downAfter is how many failures in a row say the relay is down.
const downAfter = 3

// wait is Wait; down hears, once, that the relay keeps failing.
func (r Relay) wait(ctx context.Context, topic string, poll time.Duration, down func(error)) (string, error) {
	fails := 0
	for {
		m, err := r.Take(ctx, topic)
		if err == nil && m != "" {
			return m, nil
		}
		if err == nil {
			fails = 0
		} else if fails++; fails == downAfter && down != nil {
			down(err)
		}
		t := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return "", ctx.Err()
		case <-t.C:
		}
	}
}

// NewTopic is a fresh random topic name with prefix.
func NewTopic(prefix string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// ------------------------------------------------------------------ WebAuthn

type user struct {
	id    []byte
	creds []webauthn.Credential
}

func (u *user) WebAuthnID() []byte                         { return u.id }
func (u *user) WebAuthnName() string                       { return "envguard" }
func (u *user) WebAuthnDisplayName() string                { return "EnvGuard" }
func (u *user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func rp() (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{RPID: RPID, RPDisplayName: "EnvGuard", RPOrigins: []string{Origin}})
}

func credential(p keystore.Passkey) webauthn.Credential {
	c := webauthn.Credential{ID: p.ID, PublicKey: p.PublicKey}
	c.Flags.BackupEligible = p.BackupEligible
	c.Flags.BackupState = p.BackupState
	c.Authenticator.AAGUID = p.AAGUID
	return c
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// register checks the answer of navigator.credentials.create on the phone
// page to challenge, for the user id.
func register(answer []byte, userID, challenge []byte, name string, now time.Time) (keystore.Passkey, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return keystore.Passkey{}, ErrRejected
	}
	w, err := rp()
	if err != nil {
		return keystore.Passkey{}, err
	}
	sess := webauthn.SessionData{Challenge: b64(challenge), UserID: userID, UserVerification: protocol.VerificationRequired,
		CredParams: webauthn.CredentialParametersDefault()}
	cred, err := w.CreateCredential(&user{id: userID}, sess, parsed)
	if err != nil {
		return keystore.Passkey{}, ErrRejected
	}
	return keystore.Passkey{
		ID: cred.ID, PublicKey: cred.PublicKey, Kind: keystore.PasskeyPhoneApp, Name: name,
		Created: now.UTC().Truncate(time.Second), BackupEligible: cred.Flags.BackupEligible,
		BackupState: cred.Flags.BackupState, AAGUID: cred.Authenticator.AAGUID,
	}, nil
}

// Verify checks that answer (navigator.credentials.get on the phone page) is
// a signature of challenge by one of phones; it returns that phone. userID is
// the user handle of the phones that have none of their own.
func Verify(answer []byte, userID []byte, phones []keystore.Phone, challenge []byte) (keystore.Phone, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return keystore.Phone{}, ErrRejected
	}
	w, err := rp()
	if err != nil {
		return keystore.Phone{}, err
	}
	for _, p := range phones {
		if !bytes.Equal(p.Passkey.ID, parsed.RawID) {
			continue
		}
		u := &user{id: p.UserID(userID), creds: []webauthn.Credential{credential(p.Passkey)}}
		sess := webauthn.SessionData{Challenge: b64(challenge), UserID: u.id, UserVerification: protocol.VerificationRequired, AllowedCredentialIDs: [][]byte{p.Passkey.ID}}
		if _, err := w.ValidateLogin(u, sess, parsed); err != nil {
			return keystore.Phone{}, ErrRejected
		}
		return p, nil
	}
	return keystore.Phone{}, ErrRejected
}

// decode reads a JSON message of the relay into v.
func decode(msg string, v any) error {
	d := json.NewDecoder(strings.NewReader(msg))
	return d.Decode(v)
}
