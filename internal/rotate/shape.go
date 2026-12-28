package rotate

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The new value (doc 06 §57): the size and the characters of the old one, as
// long as that gives a strong value; otherwise 32 letters and digits.

const (
	digits = "0123456789"
	lower  = "abcdefghijklmnopqrstuvwxyz"
	upper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	alnum  = upper + lower + digits

	minBits = 128 // below this the shape of the old value is not kept
	maxLen  = 512
)

var (
	// The same address the editor's Gerar valor knows (doc 06 §55): only the
	// password changes.
	addrRe = regexp.MustCompile(`^(\s*[A-Za-z][A-Za-z0-9+.-]*://[^:@/?#\s]*:)([^/?#\s]+)(@[\s\S]*)$`)
	uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	hexRe  = regexp.MustCompile(`^([0-9a-f]+|[0-9A-F]+)$`)
)

var (
	errAddress = errors.New("este endereço não tem senha para trocar. Se ele mudou, use Colar; se não, Não trocar")
	errShape   = errors.New("este valor tem várias partes ou linhas, e o EnvGuard não gera um igual. Crie a nova no serviço e use Colar")
)

// password is the password of an address, and what is around it.
func password(v string) (before, pass, after string, ok bool) {
	m := addrRe.FindStringSubmatch(v)
	if m == nil {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// Generate makes the value that takes the place of old.
func Generate(old string) (string, error) {
	if before, pass, after, ok := password(old); ok {
		novo, err := like(pass)
		return before + novo + after, err
	}
	if strings.Contains(old, "://") {
		return "", errAddress
	}
	if strings.ContainsAny(strings.TrimSpace(old), " \t\r\n{}[]\"") {
		return "", errShape
	}
	return like(strings.TrimSpace(old))
}

func like(old string) (string, error) {
	for {
		v, err := random(old)
		if err != nil || v != old {
			return v, err
		}
	}
}

func random(old string) (string, error) {
	n := len(old)
	switch {
	case uuidRe.MatchString(old):
		b, err := randomBytes(16)
		if err != nil {
			return "", err
		}
		b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
		h := hex.EncodeToString(b)
		u := h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
		if strings.ToUpper(old) == old && strings.ToLower(old) != old {
			u = strings.ToUpper(u)
		}
		return u, nil
	case n > maxLen:
		return "", errShape
	case hexRe.MatchString(old) && n%2 == 0 && n >= 32 && strings.ContainsAny(old, "abcdefABCDEF"):
		b, err := randomBytes(n / 2)
		if err != nil {
			return "", err
		}
		h := hex.EncodeToString(b)
		if strings.ToUpper(old) == old {
			h = strings.ToUpper(h)
		}
		return h, nil
	case strings.ContainsAny(old, "+/=") && n >= 24:
		if raw, err := base64.StdEncoding.DecodeString(old); err == nil {
			b, err := randomBytes(len(raw))
			return base64.StdEncoding.EncodeToString(b), err
		}
	}
	set := ""
	for _, class := range []string{upper, lower, digits, "-", "_"} {
		if strings.ContainsAny(old, class) {
			set += class
		}
	}
	if len(set) < 2 || float64(n)*math.Log2(float64(len(set))) < minBits {
		set, n = alnum, 32
	}
	out := make([]byte, n)
	for i := range out {
		k, err := rand.Int(rand.Reader, big.NewInt(int64(len(set)))) // no bias
		if err != nil {
			return "", err
		}
		out[i] = set[k.Int64()]
	}
	return string(out), nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := rand.Read(b)
	return b, err
}

// Tail is what identifies a value without showing it: its last 4 characters,
// of the password in an address. A short value shows none.
func Tail(v string) string {
	if _, pass, _, ok := password(v); ok {
		v = pass
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return "vazia"
	}
	if utf8.RuneCountInString(v) < 16 || strings.ContainsAny(v, "\r\n") {
		return "••••"
	}
	r := []rune(v)
	return "••••" + string(r[len(r)-4:])
}
