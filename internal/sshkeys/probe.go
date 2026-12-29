package sshkeys

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// dialLimit is how long a server has to answer.
const dialLimit = 10 * time.Second

// hostAlgorithms are the algorithms to ask a host key of this type with.
func hostAlgorithms(keyType string) []string {
	if keyType == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{keyType}
}

var allHostAlgorithms = []string{
	ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
}

// Unreachable is a server that did not answer; its text is for people.
type Unreachable struct {
	Addr string
	From string // the server that tried, when it was not this computer
}

func (e *Unreachable) Error() string {
	if e.From != "" {
		return fmt.Sprintf("%s não conseguiu chegar a %s; confira o endereço e a porta, vistos de %s", e.From, e.Addr, e.From)
	}
	return fmt.Sprintf("o servidor não respondeu em %s; confira o endereço, a porta e a rede (VPN)", e.Addr)
}

var errProbed = errors.New("identificação lida")

// Probe reads the server's own key without logging in.
func Probe(ctx context.Context, addr string, port int) (ssh.PublicKey, error) {
	return probe(ctx, nil, addr, port, allHostAlgorithms)
}

// ProbeType is Probe asking for a key of the same type as saved, for the
// comparison with it: a server has one key of each type.
func ProbeType(ctx context.Context, addr string, port int, saved ssh.PublicKey) (ssh.PublicKey, error) {
	return ProbeThrough(ctx, nil, addr, port, saved)
}

// ProbeThrough is ProbeType, or Probe with a nil saved, from the end of path.
func ProbeThrough(ctx context.Context, path *Path, addr string, port int, saved ssh.PublicKey) (ssh.PublicKey, error) {
	if saved != nil {
		if k, err := probe(ctx, path, addr, port, hostAlgorithms(saved.Type())); err == nil {
			return k, nil
		}
		// The server no longer has that type: read what it has now.
	}
	return probe(ctx, path, addr, port, allHostAlgorithms)
}

func probe(ctx context.Context, path *Path, addr string, port int, algorithms []string) (ssh.PublicKey, error) {
	var got ssh.PublicKey
	cfg := &ssh.ClientConfig{
		User:              "envguard",
		HostKeyAlgorithms: algorithms,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			got = k
			return errProbed
		},
	}
	c, err := dial(ctx, path, addr, port, cfg)
	if c != nil {
		_ = c.Close()
	}
	if got != nil {
		return got, nil
	}
	var un *Unreachable
	if errors.As(err, &un) {
		return nil, err
	}
	return nil, errors.New("quem respondeu nesse endereço não é um servidor SSH que o EnvGuard conheça")
}

// dial opens an SSH connection, from this computer or from the end of path,
// bounded by dialLimit and ctx.
func dial(ctx context.Context, path *Path, addr string, port int, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, dialLimit)
	defer cancel()
	target := net.JoinHostPort(addr, strconv.Itoa(port))
	conn, err := path.dial(ctx, target)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	cc, chans, reqs, err := ssh.NewClientConn(conn, target, cfg)
	if !stop() && err == nil {
		err = &Unreachable{Addr: target}
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(cc, chans, reqs), nil
}

// Known is what ~/.ssh/known_hosts says of a server.
type Known int

const (
	KnownNo    Known = iota // the computer never saw this server
	KnownSame               // the same key
	KnownOther              // another key: never saved
)

// CheckKnown compares the server's key with the known_hosts of dir (~/.ssh).
// A server known by a key of another type is asked for that type.
func CheckKnown(ctx context.Context, dir, addr string, port int, key ssh.PublicKey) (ssh.PublicKey, Known) {
	check, err := knownhosts.New(filepath.Join(dir, "known_hosts"))
	if err != nil {
		return key, KnownNo // no file, or one this library does not read
	}
	target := net.JoinHostPort(addr, strconv.Itoa(port))
	compare := func(k ssh.PublicKey) (Known, []knownhosts.KnownKey) {
		err := check(target, &net.TCPAddr{}, k)
		var ke *knownhosts.KeyError
		switch {
		case err == nil:
			return KnownSame, nil
		case errors.As(err, &ke) && len(ke.Want) == 0:
			return KnownNo, nil
		case errors.As(err, &ke):
			return KnownOther, ke.Want
		}
		return KnownOther, nil // revoked
	}
	st, want := compare(key)
	if st != KnownOther {
		return key, st
	}
	for _, w := range want {
		if w.Key.Type() == key.Type() {
			return key, KnownOther
		}
	}
	for _, w := range want {
		k, err := probe(ctx, nil, addr, port, hostAlgorithms(w.Key.Type()))
		if err == nil && bytes.Equal(k.Marshal(), w.Key.Marshal()) {
			return k, KnownSame
		}
	}
	return key, KnownOther
}

// KnownKey is the identity the known_hosts of dir has for a server, or nil:
// for one that this computer only reaches through another (§63.1).
func KnownKey(dir, addr string, port int) ssh.PublicKey {
	check, err := knownhosts.New(filepath.Join(dir, "known_hosts"))
	if err != nil {
		return nil
	}
	_, ask, err := ed25519.GenerateKey(rand.Reader) // no server has this one
	if err != nil {
		return nil
	}
	s, err := ssh.NewSignerFromKey(ask)
	if err != nil {
		return nil
	}
	var ke *knownhosts.KeyError
	if !errors.As(check(net.JoinHostPort(addr, strconv.Itoa(port)), &net.TCPAddr{}, s.PublicKey()), &ke) {
		return nil
	}
	for _, alg := range []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSA} {
		for _, w := range ke.Want {
			if w.Key.Type() == alg {
				return w.Key
			}
		}
	}
	return nil
}

// Target is where to connect, already checked and approved.
type Target struct {
	Addr string
	Port int
	User string
	Host ssh.PublicKey
}

// ErrLogin is a server that did not accept the key.
var ErrLogin = errors.New("o servidor não aceitou esta chave para este usuário")

// Login connects with the key, from the end of path (nil: from this
// computer), accepting only the saved server.
func Login(ctx context.Context, path *Path, t Target, key *Private) (*ssh.Client, error) {
	c, err := dial(ctx, path, t.Addr, t.Port, &ssh.ClientConfig{
		User:              t.User,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(key.Signer)},
		HostKeyAlgorithms: hostAlgorithms(t.Host.Type()),
		HostKeyCallback:   ssh.FixedHostKey(t.Host),
	})
	if err == nil {
		return c, nil
	}
	var un *Unreachable
	switch {
	case errors.As(err, &un):
		return nil, err
	case strings.Contains(err.Error(), "unable to authenticate"):
		return nil, ErrLogin
	case strings.Contains(err.Error(), "host key"):
		return nil, errors.New("a identificação do servidor não é a que foi salva; nada foi enviado")
	}
	return nil, errors.New("a conexão com o servidor falhou")
}
