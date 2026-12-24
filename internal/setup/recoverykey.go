package setup

import (
	"bytes"
	"errors"

	"filippo.io/age"
)

// Colar a chave em "Perdi meu computador" (doc 06 §33.6, R38, decisão 75).
// The field takes the path of the file or the key itself. With
// "AGE-SECRET-KEY-" in the text, it is a key: read from the body of the form
// as bytes (never through FormValue, which would keep a string), checked,
// and handed to the CLI only in memory, in Result.RecoverKey. The page never
// shows what was pasted, not even in an error.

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
