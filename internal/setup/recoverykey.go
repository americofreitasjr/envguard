package setup

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"filippo.io/age"
)

// Colar a chave em "Perdi meu computador" (doc 06 §33.6, R38, decisão 75).
// The field takes the path of the file or the key itself. With
// "AGE-SECRET-KEY-" in the text, it is a key: read from the body of the form
// as bytes (never through FormValue, which would keep a string), checked,
// and handed to the CLI only in memory, in Result.RecoverKey. The page never
// shows what was pasted, not even in an error.

// maxVaultForm bounds the body of the vault step.
const maxVaultForm = 64 << 10

const keyPrefix = "AGE-SECRET-KEY-"

var (
	errNotRecoveryKey = errors.New("O texto colado não é uma chave de recuperação do EnvGuard. Cole a linha que começa com AGE-SECRET-KEY-1, ou informe o caminho do arquivo.")
	errManyKeys       = errors.New("O texto colado tem mais de uma chave. Cole só a chave de recuperação.")
)

// LooksLikeKey reports whether text holds a secret key (pasted), not a path.
func LooksLikeKey(text []byte) bool {
	return bytes.Contains(bytes.ToUpper(text), []byte(keyPrefix))
}

// ParseRecoveryKey takes the secret key out of the text pasted, with or
// without the comment lines of the file (also when the browser joined the
// lines). It returns a copy of the key alone, "AGE-SECRET-KEY-1…", checked
// with age as an X25519 key; the caller wipes it. The text is not changed.
func ParseRecoveryKey(text []byte) ([]byte, error) {
	upper := bytes.ToUpper(text)
	defer wipe(upper)
	i := bytes.Index(upper, []byte(keyPrefix))
	if i < 0 {
		return nil, errNotRecoveryKey
	}
	if bytes.Contains(upper[i+len(keyPrefix):], []byte(keyPrefix)) {
		return nil, errManyKeys
	}
	end := i + len(keyPrefix)
	for end < len(upper) && isBech32Upper(upper[end]) {
		end++
	}
	key := bytes.Clone(upper[i:end])
	if !bytes.HasPrefix(key, []byte(keyPrefix+"1")) {
		wipe(key)
		return nil, errNotRecoveryKey
	}
	if _, err := age.ParseX25519Identity(string(key)); err != nil {
		wipe(key)
		return nil, errNotRecoveryKey
	}
	return key, nil
}

func isBech32Upper(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c == '-'
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// readFormKeeping parses an urlencoded body like ParseForm, but the field
// secret is decoded into bytes and left out of r.PostForm and r.Form. The
// body read is wiped.
func readFormKeeping(r *http.Request, secret string) ([]byte, error) {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		return nil, errors.New("formulário inválido")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxVaultForm+1))
	defer wipe(body)
	if err != nil || len(body) > maxVaultForm {
		return nil, errors.New("formulário grande demais")
	}
	vals := url.Values{}
	var sec []byte
	for _, pair := range bytes.Split(body, []byte("&")) {
		if len(pair) == 0 {
			continue
		}
		k, v, _ := bytes.Cut(pair, []byte("="))
		key, err := url.QueryUnescape(string(k))
		if err != nil {
			wipe(sec)
			return nil, errors.New("formulário inválido")
		}
		if key == secret {
			wipe(sec)
			if sec, err = unescapeBytes(v); err != nil {
				return nil, errors.New("formulário inválido")
			}
			continue
		}
		val, err := url.QueryUnescape(string(v))
		if err != nil {
			wipe(sec)
			return nil, errors.New("formulário inválido")
		}
		vals.Add(key, val)
	}
	r.PostForm, r.Form = vals, vals
	return sec, nil
}

// unescapeBytes decodes a value of an urlencoded body ("+" is a space).
func unescapeBytes(v []byte) ([]byte, error) {
	out := make([]byte, 0, len(v))
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '+':
			out = append(out, ' ')
		case '%':
			if i+2 >= len(v) || unhex(v[i+1]) < 0 || unhex(v[i+2]) < 0 {
				wipe(out)
				return nil, errors.New("escape inválido")
			}
			out = append(out, byte(unhex(v[i+1])<<4|unhex(v[i+2])))
			i += 2
		default:
			out = append(out, c)
		}
	}
	return out, nil
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}
