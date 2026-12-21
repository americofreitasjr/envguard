// Package passkey is the WebAuthn side of approving with a passkey (doc 06
// §21): the options the page hands to the browser and the check of what comes
// back. All the CBOR, COSE and signature work is github.com/go-webauthn/webauthn;
// nothing here is cryptography of its own.
//
// The relying party is "localhost", the only name WebAuthn accepts for a page
// on this computer (it refuses 127.0.0.1), and the only origin accepted is the
// page of the request: http://localhost:<port>.
package passkey

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/americofreitasjr/envguard/internal/keystore"
)

// RPID is the relying party of every EnvGuard passkey.
const RPID = "localhost"

// Origin is the only origin accepted for a page on port.
func Origin(port int) string { return "http://localhost:" + strconv.Itoa(port) }

// NewUserID is a new WebAuthn user handle for this computer: random, made at
// the first registration and kept in keystore.Config.PasskeyUser. Not a secret.
func NewUserID() ([]byte, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// Kinds in the order the page and the Configuração list them.
var Kinds = []string{keystore.PasskeyComputer, keystore.PasskeyPhone, keystore.PasskeyKey}

// ValidKind reports whether k is one of Kinds.
func ValidKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// ErrRejected is any answer that does not approve: another request, another
// origin, no user verification, a passkey not registered, a bad signature.
// The details stay out of messages and of the audit log.
var ErrRejected = errors.New("passkey recusada")

type user struct {
	id    []byte
	creds []webauthn.Credential
}

func (u *user) WebAuthnID() []byte                         { return u.id }
func (u *user) WebAuthnName() string                       { return "envguard" }
func (u *user) WebAuthnDisplayName() string                { return "EnvGuard" }
func (u *user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func credential(p keystore.Passkey) webauthn.Credential {
	var tr []protocol.AuthenticatorTransport
	for _, t := range p.Transports {
		tr = append(tr, protocol.AuthenticatorTransport(t))
	}
	return webauthn.Credential{
		ID:                p.ID,
		PublicKey:         p.PublicKey,
		AttestationType:   "none",
		AttestationFormat: "none",
		Transport:         tr,
		Flags: webauthn.CredentialFlags{
			UserPresent: true, UserVerified: true,
			BackupEligible: p.BackupEligible, BackupState: p.BackupState,
		},
		Authenticator: webauthn.Authenticator{AAGUID: p.AAGUID},
	}
}

func newUser(id []byte, list []keystore.Passkey) *user {
	u := &user{id: id}
	for _, p := range list {
		u.creds = append(u.creds, credential(p))
	}
	return u
}

func newRP(origin string) (*webauthn.WebAuthn, error) {
	if !strings.HasPrefix(origin, "http://localhost:") {
		return nil, fmt.Errorf("origem inválida para passkey: %s", origin)
	}
	return webauthn.New(&webauthn.Config{
		RPID:          RPID,
		RPDisplayName: "EnvGuard",
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			UserVerification: protocol.VerificationRequired,
		},
	})
}

// ---------------------------------------------------------------- approval

// Login checks the answer to one approval page. Its challenge is the request
// hash, as the nonce of the login: a signature approves only that request.
type Login struct {
	rp        *webauthn.WebAuthn
	user      *user
	list      []keystore.Passkey
	challenge []byte
	session   *webauthn.SessionData
}

// NewLogin prepares the approval of the request whose hash is challenge
// (32 bytes), on the page at origin, with the registered passkeys.
func NewLogin(origin string, userID []byte, list []keystore.Passkey, challenge []byte) (*Login, error) {
	if len(list) == 0 {
		return nil, errors.New("nenhuma passkey cadastrada")
	}
	rp, err := newRP(origin)
	if err != nil {
		return nil, err
	}
	l := &Login{rp: rp, user: newUser(userID, list), list: list, challenge: challenge}
	_, l.session, err = rp.BeginLogin(l.user, webauthn.WithChallenge(challenge),
		webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, err
	}
	return l, nil
}

// Options are the publicKey options of the button of one kind: only the
// passkeys of that kind (with all of them, Windows Hello answers for the
// phone and never asks it).
func (l *Login) Options(kind string) (string, error) {
	var allow []protocol.CredentialDescriptor
	for _, p := range l.list {
		if p.Kind == kind {
			c := credential(p)
			d := c.Descriptor()
			d.Transport = transportsFor(kind, d.Transport)
			allow = append(allow, d)
		}
	}
	if len(allow) == 0 {
		return "", fmt.Errorf("nenhuma passkey do tipo %s", kind)
	}
	assertion, _, err := l.rp.BeginLogin(l.user, webauthn.WithChallenge(l.challenge),
		webauthn.WithAllowedCredentials(allow),
		webauthn.WithAssertionPublicKeyCredentialHints([]protocol.PublicKeyCredentialHints{hintFor(kind)}),
		webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(assertion.Response)
	return string(b), err
}

// hintFor is the hint of a button: the browser offers the authenticator of
// that kind first. Without it, Windows Hello answering late after the PIN made
// the browser offer the phone's QR code for a passkey of the computer
// (achado do autor no teste da rc.10). The same hints as the registration.
func hintFor(kind string) protocol.PublicKeyCredentialHints {
	switch kind {
	case keystore.PasskeyPhone:
		return protocol.PublicKeyCredentialHintHybrid
	case keystore.PasskeyKey:
		return protocol.PublicKeyCredentialHintSecurityKey
	}
	return protocol.PublicKeyCredentialHintClientDevice
}

// transportsFor are the transports asked for a passkey of kind, whatever the
// browser told at the registration: the computer only by its own
// authenticator, the phone only by hybrid, a security key never by those two.
// They only guide the browser; Verify checks the signature as before.
func transportsFor(kind string, saved []protocol.AuthenticatorTransport) []protocol.AuthenticatorTransport {
	switch kind {
	case keystore.PasskeyComputer:
		return []protocol.AuthenticatorTransport{protocol.Internal}
	case keystore.PasskeyPhone:
		return []protocol.AuthenticatorTransport{protocol.Hybrid}
	}
	var out []protocol.AuthenticatorTransport
	for _, t := range saved {
		if t != protocol.Internal && t != protocol.Hybrid {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		out = []protocol.AuthenticatorTransport{protocol.USB, protocol.NFC, protocol.BLE}
	}
	return out
}

// Verify checks the answer (the JSON the page sends) and returns the passkey
// that signed it. Any failure is ErrRejected.
func (l *Login) Verify(answer []byte) (keystore.Passkey, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return keystore.Passkey{}, ErrRejected
	}
	cred, err := l.rp.ValidateLogin(l.user, *l.session, parsed)
	if err != nil {
		return keystore.Passkey{}, ErrRejected
	}
	for _, p := range l.list {
		if bytes.Equal(p.ID, cred.ID) {
			return p, nil
		}
	}
	return keystore.Passkey{}, ErrRejected
}

// ---------------------------------------------------------------- registration

// Registration is one registration, opened only after the method already
// configured approved it (doc 06 §21.2).
type Registration struct {
	rp      *webauthn.WebAuthn
	user    *user
	session *webauthn.SessionData
	kind    string
	name    string
	options string
}

// NewRegistration prepares the registration of a passkey of kind on the page
// at origin. The passkeys already registered are excluded, so the same one is
// not registered twice.
func NewRegistration(origin string, userID []byte, existing []keystore.Passkey, kind, name string) (*Registration, error) {
	if !ValidKind(kind) {
		return nil, fmt.Errorf("tipo de passkey desconhecido: %s", kind)
	}
	rp, err := newRP(origin)
	if err != nil {
		return nil, err
	}
	u := newUser(userID, existing)
	sel := protocol.AuthenticatorSelection{
		ResidentKey:      protocol.ResidentKeyRequirementPreferred,
		UserVerification: protocol.VerificationRequired,
	}
	opts := []webauthn.RegistrationOption{
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
		webauthn.WithExclusions(webauthn.Credentials(u.creds).CredentialDescriptors()),
	}
	switch kind {
	case keystore.PasskeyComputer:
		sel.AuthenticatorAttachment = protocol.Platform
		opts = append(opts, webauthn.WithPublicKeyCredentialHints([]protocol.PublicKeyCredentialHints{protocol.PublicKeyCredentialHintClientDevice}))
	case keystore.PasskeyPhone:
		sel.AuthenticatorAttachment = protocol.CrossPlatform
		opts = append(opts, webauthn.WithPublicKeyCredentialHints([]protocol.PublicKeyCredentialHints{protocol.PublicKeyCredentialHintHybrid}))
	case keystore.PasskeyKey:
		sel.AuthenticatorAttachment = protocol.CrossPlatform
		sel.ResidentKey = protocol.ResidentKeyRequirementDiscouraged
		opts = append(opts, webauthn.WithPublicKeyCredentialHints([]protocol.PublicKeyCredentialHints{protocol.PublicKeyCredentialHintSecurityKey}))
	}
	opts = append(opts, webauthn.WithAuthenticatorSelection(sel))
	creation, session, err := rp.BeginRegistration(u, opts...)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(creation.Response)
	if err != nil {
		return nil, err
	}
	return &Registration{rp: rp, user: u, session: session, kind: kind, name: name, options: string(b)}, nil
}

// Options are the publicKey options for navigator.credentials.create.
func (r *Registration) Options() string { return r.options }

// Finish checks the answer of navigator.credentials.create and returns the
// passkey to keep. Any failure is ErrRejected.
func (r *Registration) Finish(answer []byte, now time.Time) (keystore.Passkey, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return keystore.Passkey{}, ErrRejected
	}
	cred, err := r.rp.CreateCredential(r.user, *r.session, parsed)
	if err != nil {
		return keystore.Passkey{}, ErrRejected
	}
	var tr []string
	for _, t := range cred.Transport {
		tr = append(tr, string(t))
	}
	return keystore.Passkey{
		ID:             cred.ID,
		PublicKey:      cred.PublicKey,
		Kind:           r.kind,
		Name:           r.name,
		Created:        now.UTC().Truncate(time.Second),
		Transports:     tr,
		BackupEligible: cred.Flags.BackupEligible,
		BackupState:    cred.Flags.BackupState,
		AAGUID:         cred.Authenticator.AAGUID,
	}, nil
}
