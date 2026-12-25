package phone

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// What goes through the relay is encrypted (doc 06 §49.2): whoever keeps the
// relay sees when a message passes and its size, never what it says, and
// cannot put an answer of their own in the place of the phone's. Only the
// standard library: HKDF-SHA256 for the keys and AES-256-GCM for the
// messages; app.js does the same with WebCrypto.

// KeySize is the size of every key of the messages.
const KeySize = 32

const (
	sealPrefix = "1."
	infoTopic  = "envguard-retransmissor-1 topico"
	infoKey    = "envguard-retransmissor-1 chave"
	aadPrefix  = "envguard-retransmissor-1\n"
)

// ErrSealed: a message that is not from who has the key, or was changed.
var ErrSealed = errors.New("mensagem do retransmissor não confere")

// CodeKeys are the topic of the offer and the key of the pairing made from
// the code of the QR. The code never goes to the relay, which sees only the
// topic: one does not lead to the other.
func CodeKeys(code string) (topic string, key []byte, err error) {
	ikm := []byte(strings.ToUpper(strings.ReplaceAll(code, "-", "")))
	t, err := hkdf.Key(sha256.New, ikm, nil, infoTopic, 16)
	if err != nil {
		return "", nil, err
	}
	key, err = hkdf.Key(sha256.New, ikm, nil, infoKey, KeySize)
	return "p-" + hex.EncodeToString(t), key, err
}

// newKey is a random key for messages.
func newKey() ([]byte, error) {
	k := make([]byte, KeySize)
	_, err := rand.Read(k)
	return k, err
}

func gcm(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, ErrSealed
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(b)
}

// Seal encrypts msg for topic: it opens only with key and only as a message
// of that topic.
func Seal(key []byte, topic string, msg []byte) (string, error) {
	g, err := gcm(key)
	if err != nil {
		return "", err
	}
	return sealPrefix + b64(g.Seal(nil, nil, msg, []byte(aadPrefix+topic))), nil
}

// Open is the reverse of Seal; anything else is ErrSealed.
func Open(key []byte, topic, msg string) ([]byte, error) {
	g, err := gcm(key)
	if err != nil {
		return nil, err
	}
	in, ok := strings.CutPrefix(msg, sealPrefix)
	if !ok {
		return nil, ErrSealed
	}
	b, err := base64.RawURLEncoding.DecodeString(in)
	if err != nil {
		return nil, ErrSealed
	}
	out, err := g.Open(nil, nil, b, []byte(aadPrefix+topic))
	if err != nil {
		return nil, ErrSealed
	}
	return out, nil
}
