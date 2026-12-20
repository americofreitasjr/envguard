// Package totp implements time-based one-time codes (RFC 6238, HMAC-SHA1, 6 digits,
// 30 s), the format every authenticator app understands. Only the standard library
// HMAC is used; there is no custom cryptography here.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	Period = 30
	Digits = 6
	// Skew accepts the previous and the next code, for clocks a little off.
	Skew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a random 160-bit secret in base32, as authenticator apps expect.
func NewSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

func decode(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.ReplaceAll(secret, " ", ""))
	key, err := b32.DecodeString(strings.TrimRight(s, "="))
	if err != nil || len(key) < 10 {
		return nil, errors.New("chave do app autenticador inválida")
	}
	return key, nil
}

// Step is the 30-second time step of t.
func Step(t time.Time) int64 { return t.Unix() / Period }

func codeAt(key []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000)
}

// Code returns the code for time t.
func Code(secret string, t time.Time) (string, error) {
	key, err := decode(secret)
	if err != nil {
		return "", err
	}
	return codeAt(key, Step(t)), nil
}

// Verify checks code against the steps around now. A step at or before lastUsed is
// never accepted, so each code works once. It returns the matched step.
func Verify(secret, code string, now time.Time, lastUsed int64) (int64, bool) {
	key, err := decode(secret)
	if err != nil || len(code) != Digits {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	cur := Step(now)
	var matched int64
	found := false
	for st := cur - Skew; st <= cur+Skew; st++ {
		// Compare every step in constant time; keep the first unused match.
		eq := subtle.ConstantTimeCompare([]byte(codeAt(key, st)), []byte(code)) == 1
		if eq && st > lastUsed && !found {
			matched, found = st, true
		}
	}
	return matched, found
}

// Match checks code against the steps around now, without the control of
// use: it returns the latest step the code matches, whether or not it was
// already used (doc 06 §29.6). The caller compares it with the last step used:
// Verify is Match plus that control.
func Match(secret, code string, now time.Time) (int64, bool) {
	key, err := decode(secret)
	if err != nil || len(code) != Digits {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	cur := Step(now)
	var matched int64
	found := false
	for st := cur - Skew; st <= cur+Skew; st++ {
		// Compare every step in constant time; keep the latest match.
		if subtle.ConstantTimeCompare([]byte(codeAt(key, st)), []byte(code)) == 1 {
			matched, found = st, true
		}
	}
	return matched, found
}

// URI is the otpauth:// link encoded in the enrollment QR code: the account
// is shown by the app under the issuer (doc 06 §30.3: the installation's name,
// under "EnvGuard" or "EnvGuard RC").
func URI(secret, issuer, account string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(Digits))
	q.Set("period", fmt.Sprint(Period))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Group formats a secret in blocks of four for manual entry.
func Group(secret string) string {
	var b strings.Builder
	for i, r := range secret {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}
