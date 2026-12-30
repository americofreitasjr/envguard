package sshkeys

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"golang.org/x/crypto/ssh"
)

// VarName is the only variable of an encrypted key file. secretMark starts
// its value: run and edit refuse any file with such a value, whatever its
// name or folder, so a private key never reaches a command (§41.2).
const (
	VarName    = "SSH_PRIVATE_KEY"
	secretMark = "envguard-chave-ssh-v1\n"
)

// IsSecret reports whether a decrypted value is an SSH private key of the
// vault; Unmark is the key without the mark, for the export.
func IsSecret(value string) bool { return strings.HasPrefix(value, secretMark) }
func Unmark(value string) string { return strings.TrimPrefix(value, secretMark) }
func PublicLine(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

// ParsePublic reads "tipo base64", without options and only of the types
// accepted here.
func ParsePublic(line string) (ssh.PublicKey, error) {
	k, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(opts) > 0 || len(bytes.TrimSpace(rest)) > 0 {
		return nil, errors.New("chave pública inválida")
	}
	return k, nil
}

// Fingerprint is "SHA256:…" of a public line, or "" when it is not one.
func Fingerprint(line string) string {
	k, err := ParsePublic(line)
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(k)
}

// TypeName is the short name of a key type.
func TypeName(line string) string {
	t, _, _ := strings.Cut(line, " ")
	switch {
	case t == ssh.KeyAlgoED25519:
		return "Ed25519"
	case t == ssh.KeyAlgoRSA:
		return "RSA"
	case strings.HasPrefix(t, "ecdsa-"):
		return "ECDSA"
	}
	return t
}

// Private is a private key in memory. Wipe erases what Go lets it erase.
type Private struct {
	raw    crypto.PrivateKey
	Signer ssh.Signer
}

// Public is the public line of the key.
func (p *Private) Public() string { return PublicLine(p.Signer.PublicKey()) }

// Wipe overwrites the private numbers.
func (p *Private) Wipe() {
	if p == nil {
		return
	}
	zero := func(n *big.Int) {
		if n != nil {
			clear(n.Bits())
		}
	}
	switch k := p.raw.(type) {
	case ed25519.PrivateKey:
		clear(k)
	case *ecdsa.PrivateKey:
		zero(k.D) //nolint:staticcheck // the only way to erase it
	case *rsa.PrivateKey:
		zero(k.D)
		for _, n := range k.Primes {
			zero(n)
		}
		zero(k.Precomputed.Dp)
		zero(k.Precomputed.Dq)
		zero(k.Precomputed.Qinv)
	}
	p.raw, p.Signer = nil, nil
}

// Clone is another copy in memory, for what wipes the key it gets.
func (p *Private) Clone() (*Private, error) {
	if k, ok := p.raw.(ed25519.PrivateKey); ok {
		return newPrivate(append(ed25519.PrivateKey(nil), k...))
	}
	der, err := x509.MarshalPKCS8PrivateKey(p.raw)
	if err != nil {
		return nil, errors.New("não foi possível usar esta chave")
	}
	defer clear(der)
	raw, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, errors.New("não foi possível usar esta chave")
	}
	return newPrivate(raw)
}

// Same reports whether both are the same private key, not only a pair with
// the same public part.
func (p *Private) Same(o *Private) bool {
	k, ok := p.raw.(interface{ Equal(crypto.PrivateKey) bool })
	return ok && o != nil && k.Equal(o.raw)
}

// Generate makes a new Ed25519 key.
func Generate() (*Private, error) {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return newPrivate(k)
}

func newPrivate(raw any) (*Private, error) {
	if p, ok := raw.(*ed25519.PrivateKey); ok {
		raw = *p
	}
	switch k := raw.(type) {
	case ed25519.PrivateKey, *ecdsa.PrivateKey:
	case *rsa.PrivateKey:
		if k.N.BitLen() < 2048 {
			return nil, errors.New("esta chave RSA tem menos de 2048 bits e já não é segura; crie uma nova")
		}
	default:
		return nil, errors.New("este tipo de chave não é aceito; use Ed25519, ECDSA ou RSA")
	}
	s, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return nil, errors.New("não foi possível usar esta chave")
	}
	return &Private{raw: raw, Signer: s}, nil
}

// ErrPassphrase is a key with a password that was not given; ErrWrongPassphrase,
// one that did not open it.
var (
	ErrPassphrase      = errors.New("esta chave tem senha; informe a senha dela")
	ErrWrongPassphrase = errors.New("a senha não abre esta chave")
)

// ParsePrivate reads an OpenSSH or PEM private key, with or without a
// password. No error repeats the content.
func ParsePrivate(data, passphrase []byte) (*Private, error) {
	var raw any
	var err error
	if len(passphrase) > 0 {
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase(data, passphrase)
		if err != nil {
			// A password for a key without one: open it all the same.
			if r2, err2 := ssh.ParseRawPrivateKey(data); err2 == nil {
				raw, err = r2, nil
			}
		}
		if err != nil {
			var missing *ssh.PassphraseMissingError
			if _, e := ssh.ParseRawPrivateKey(data); errors.As(e, &missing) {
				return nil, ErrWrongPassphrase
			}
		}
	} else {
		raw, err = ssh.ParseRawPrivateKey(data)
	}
	if err != nil {
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			return nil, ErrPassphrase
		}
		return nil, errors.New("este arquivo não é uma chave SSH que o EnvGuard conheça")
	}
	return newPrivate(raw)
}

// Seal encrypts the private key for the recipients, in the format of the
// vault's files: only this content is ever written.
func (p *Private) Seal(recipients []string) ([]byte, error) {
	block, err := ssh.MarshalPrivateKey(p.raw, "")
	if err != nil {
		return nil, errors.New("não foi possível guardar esta chave")
	}
	text := pem.EncodeToMemory(block)
	defer clear(text)
	recips, err := envfile.ParseRecipients(recipients)
	if err != nil {
		return nil, err
	}
	f := &envfile.File{Recipients: recipients, Lines: []envfile.Line{{IsVar: true, Key: VarName, Value: secretMark + string(text)}}}
	if err := f.EncryptAll(recips); err != nil {
		return nil, err
	}
	return f.MarshalEnc(), nil
}

// Open is the private key of a decrypted file, which must be the pair of the
// public key the person saw.
func Open(kvs []envfile.KV, public string) (*Private, error) {
	if len(kvs) != 1 || kvs[0].Key != VarName || !IsSecret(kvs[0].Value) {
		return nil, errors.New("o arquivo desta chave no cofre não é de uma chave SSH")
	}
	p, err := ParsePrivate([]byte(Unmark(kvs[0].Value)), nil)
	if err != nil {
		return nil, err
	}
	if p.Public() != public {
		p.Wipe()
		return nil, errors.New("a chave guardada no cofre não é a que aparece na lista; nada foi usado")
	}
	return p, nil
}

// LocalKey is a private key found in ~/.ssh: name and public part only.
type LocalKey struct {
	Name      string
	Path      string
	Public    string // "" when only the password would tell
	Encrypted bool
}

// UserDir is ~/.ssh.
func UserDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh")
}

// maxKeyFile is far above any SSH key.
const maxKeyFile = 64 << 10

// ReadKeyFile reads a private key file, never more than a key could have.
func ReadKeyFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxKeyFile {
		return nil, fmt.Errorf("não foi possível ler %s", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("não foi possível ler %s", filepath.Base(path))
	}
	return data, nil
}

// LocalKeys lists the private keys of dir (~/.ssh) by name.
func LocalKeys(dir string) []LocalKey {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []LocalKey
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if strings.HasSuffix(e.Name(), ".pub") {
			continue
		}
		data, err := ReadKeyFile(p)
		if err != nil {
			continue
		}
		k, ok := inspect(p, data)
		clear(data)
		if ok {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// NamedKeys are the private keys named by IdentityFile outside dir (§69.7),
// with the path in the place of the name; "~" is the home folder.
func (c *Config) NamedKeys(dir string) []LocalKey {
	var out []LocalKey
	seen := map[string]bool{}
	for _, s := range c.Suggestions() {
		f := s.IdentityFile
		if f == "" || seen[f] || filepath.Dir(f) == filepath.Clean(dir) {
			continue
		}
		seen[f] = true
		data, err := ReadKeyFile(f)
		if err != nil {
			continue
		}
		k, ok := inspect(f, data)
		clear(data)
		if ok {
			k.Name = ShortPath(c.home, f)
			out = append(out, k)
		}
	}
	return out
}

// ShortPath is the path as people write it: "~/chaves/cliente".
func ShortPath(home, path string) string {
	if rel, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}

// inspect reads the public part of a private key, without its password.
func inspect(path string, data []byte) (LocalKey, bool) {
	k := LocalKey{Name: filepath.Base(path), Path: path}
	if !bytes.Contains(data, []byte("PRIVATE KEY-----")) {
		return k, false
	}
	raw, err := ssh.ParseRawPrivateKey(data)
	if err == nil {
		p, err := newPrivate(raw)
		if err != nil {
			return k, false // sk-, DSA or a short RSA
		}
		k.Public = p.Public()
		p.Wipe()
		return k, true
	}
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		return k, false
	}
	k.Encrypted = true
	pub := missing.PublicKey
	if pub == nil {
		// The old PEM format hides it; the .pub next to it tells.
		if line, err := os.ReadFile(path + ".pub"); err == nil {
			pub, _, _, _, _ = ssh.ParseAuthorizedKey(line)
		}
	}
	if pub != nil {
		if strings.HasPrefix(pub.Type(), "sk-") {
			return k, false
		}
		k.Public = PublicLine(pub)
	}
	return k, true
}
