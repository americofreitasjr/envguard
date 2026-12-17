// Package passkeytest is a software authenticator for tests only: it answers
// the options of the approval and registration pages the way a browser with a
// passkey would, with a P-256 test key made in the test. It never touches a
// real authenticator and is never imported by the program.
package passkeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
)

var b64 = base64.RawURLEncoding

// Authenticator holds one test credential.
type Authenticator struct {
	Key *ecdsa.PrivateKey
	ID  []byte
	// UserHandle is set by Create from the options.
	UserHandle []byte
	// NoUV answers without user verification (the UV flag off).
	NoUV bool
	// BackupEligible marks a synced passkey (the phone's).
	BackupEligible bool
	Counter        uint32
	// Attachment is "platform" or "cross-platform".
	Attachment string
}

// New makes an authenticator with a fresh test key and credential ID.
func New() *Authenticator {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		panic(err)
	}
	return &Authenticator{Key: key, ID: id, Attachment: "platform"}
}

func (a *Authenticator) flags(attested bool) byte {
	f := byte(0x01) // user present
	if !a.NoUV {
		f |= 0x04
	}
	if a.BackupEligible {
		f |= 0x08
	}
	if attested {
		f |= 0x40
	}
	return f
}

func (a *Authenticator) authData(rpID string, attested bool) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append([]byte(nil), h[:]...)
	out = append(out, a.flags(attested))
	out = binary.BigEndian.AppendUint32(out, a.Counter)
	if attested {
		out = append(out, make([]byte, 16)...) // AAGUID
		out = binary.BigEndian.AppendUint16(out, uint16(len(a.ID)))
		out = append(out, a.ID...)
		x, y := pad32(a.Key.X.Bytes()), pad32(a.Key.Y.Bytes())
		cose, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
			PublicKeyData: webauthncose.PublicKeyData{KeyType: int64(webauthncose.EllipticKey), Algorithm: int64(webauthncose.AlgES256)},
			Curve:         1, XCoord: x, YCoord: y,
		})
		if err != nil {
			panic(err)
		}
		out = append(out, cose...)
	}
	return out
}

func pad32(b []byte) []byte {
	if len(b) >= 32 {
		return b
	}
	return append(make([]byte, 32-len(b)), b...)
}

func clientData(typ string, challenge []byte, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": b64.EncodeToString(challenge), "origin": origin, "crossOrigin": false})
	return b
}

type creationOptions struct {
	Challenge string `json:"challenge"`
	RP        struct {
		ID string `json:"id"`
	} `json:"rp"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
}

// Create answers navigator.credentials.create for the options (JSON), as
// made on the page at origin.
func (a *Authenticator) Create(optionsJSON, origin string) []byte {
	var o creationOptions
	if err := json.Unmarshal([]byte(optionsJSON), &o); err != nil {
		panic(err)
	}
	challenge, err := b64.DecodeString(o.Challenge)
	if err != nil {
		panic(fmt.Sprintf("desafio: %v", err))
	}
	if a.UserHandle, err = b64.DecodeString(o.User.ID); err != nil {
		panic(err)
	}
	att, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": a.authData(o.RP.ID, true)})
	if err != nil {
		panic(err)
	}
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(a.ID), "rawId": b64.EncodeToString(a.ID), "type": "public-key",
		"authenticatorAttachment": a.Attachment,
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData("webauthn.create", challenge, origin)),
			"attestationObject": b64.EncodeToString(att),
			"transports":        []string{"internal"},
		},
	})
	return b
}

type requestOptions struct {
	Challenge string `json:"challenge"`
	RPID      string `json:"rpId"`
	Allow     []struct {
		ID string `json:"id"`
	} `json:"allowCredentials"`
}

// Allowed reports whether the options of a button ask for this credential.
func (a *Authenticator) Allowed(optionsJSON string) bool {
	var o requestOptions
	if err := json.Unmarshal([]byte(optionsJSON), &o); err != nil {
		return false
	}
	for _, c := range o.Allow {
		if c.ID == b64.EncodeToString(a.ID) {
			return true
		}
	}
	return false
}

// Get answers navigator.credentials.get for the options (JSON), on the page
// at origin.
func (a *Authenticator) Get(optionsJSON, origin string) []byte {
	var o requestOptions
	if err := json.Unmarshal([]byte(optionsJSON), &o); err != nil {
		panic(err)
	}
	challenge, err := b64.DecodeString(o.Challenge)
	if err != nil {
		panic(err)
	}
	return a.Sign(challenge, o.RPID, origin)
}

// Sign answers a get with this challenge, relying party and origin, whatever
// the page asked: what a forged or replayed answer would carry.
func (a *Authenticator) Sign(challenge []byte, rpID, origin string) []byte {
	a.Counter++
	ad := a.authData(rpID, false)
	cd := clientData("webauthn.get", challenge, origin)
	h := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte(nil), ad...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.Key, digest[:])
	if err != nil {
		panic(err)
	}
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(a.ID), "rawId": b64.EncodeToString(a.ID), "type": "public-key",
		"authenticatorAttachment": a.Attachment,
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(ad),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(a.UserHandle),
		},
	})
	return b
}
