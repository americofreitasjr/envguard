package sshkeys

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// signLimit is how long after the approval the agent still signs (§41.4).
const signLimit = 60 * time.Second

const bindExtension = "session-bind@openssh.com"

var errRefused = errors.New("recusado")

// Agent is the one-login SSH agent (§41.4, R44): it signs once, for the
// server, the session, the user and the key that were approved, only for the
// ssh process EnvGuard started, and then erases the key.
type Agent struct {
	key    *Private
	public ssh.PublicKey
	host   ssh.PublicKey
	user   string

	ln      net.Listener
	path    string
	cleanup func()
	timer   *time.Timer
	ready   chan struct{} // closed when pid is known
	done    chan struct{} // closed with the agent

	mu      sync.Mutex
	pid     int
	signed  bool
	unbound bool
	closed  bool
}

// StartAgent opens the agent. It owns key from here on.
func StartAgent(key *Private, host ssh.PublicKey, user string) (*Agent, error) {
	return startAgent(key, host, user, signLimit)
}

func startAgent(key *Private, host ssh.PublicKey, user string, limit time.Duration) (*Agent, error) {
	ln, path, cleanup, err := listen()
	if err != nil {
		key.Wipe()
		return nil, err
	}
	a := &Agent{key: key, public: key.Signer.PublicKey(), host: host, user: user, ln: ln, path: path, cleanup: cleanup,
		ready: make(chan struct{}), done: make(chan struct{})}
	a.mu.Lock() // Close reads the timer
	a.timer = time.AfterFunc(limit, a.Close)
	a.mu.Unlock()
	go a.serve()
	return a, nil
}

// Path is the address of the agent, for the ssh.
func (a *Agent) Path() string { return a.path }

// Allow names the only process the agent answers.
func (a *Agent) Allow(pid int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pid == 0 && pid > 0 {
		a.pid = pid
		close(a.ready)
	}
}

// Signed reports whether the login was signed; Unbound, that the ssh asked
// without telling which server it is (OpenSSH older than 8.9).
func (a *Agent) Signed() bool  { a.mu.Lock(); defer a.mu.Unlock(); return a.signed }
func (a *Agent) Unbound() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.unbound }

// Close ends the agent and erases the key.
func (a *Agent) Close() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.closed = true
	a.key.Wipe()
	close(a.done)
	a.mu.Unlock()
	a.timer.Stop()
	_ = a.ln.Close()
	a.cleanup()
}

func (a *Agent) serve() {
	for {
		c, err := a.ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			pid, err := peerPID(c)
			if err != nil {
				return
			}
			// The ssh may connect before Allow knows its number.
			select {
			case <-a.ready:
			case <-a.done:
				return
			}
			a.mu.Lock()
			ok := pid == a.pid
			a.mu.Unlock()
			if ok {
				_ = agent.ServeAgent(&agentConn{a: a}, c)
			}
		}()
	}
}

// agentConn is one connection of the ssh to the agent.
type agentConn struct {
	a   *Agent
	sid []byte // the session the server signed (session-bind)
}

func (c *agentConn) List() ([]*agent.Key, error) {
	return []*agent.Key{{Format: c.a.public.Type(), Blob: c.a.public.Marshal(), Comment: "envguard"}}, nil
}

// Extension takes the session-bind: the server's key, the session and the
// server's signature over it. Only the approved server passes.
func (c *agentConn) Extension(kind string, contents []byte) ([]byte, error) {
	if kind != bindExtension {
		return nil, agent.ErrExtensionUnsupported
	}
	var m struct {
		HostKey, SessionID, Sig []byte
		Forwarding              bool
	}
	if err := ssh.Unmarshal(contents, &m); err != nil {
		return nil, errRefused
	}
	host, err := ssh.ParsePublicKey(m.HostKey)
	if err != nil || !bytes.Equal(host.Marshal(), c.a.host.Marshal()) || m.Forwarding || c.sid != nil || len(m.SessionID) == 0 {
		return nil, errRefused
	}
	var sig ssh.Signature
	if err := ssh.Unmarshal(m.Sig, &sig); err != nil {
		return nil, errRefused
	}
	if err := host.Verify(m.SessionID, &sig); err != nil {
		return nil, errRefused
	}
	c.sid = bytes.Clone(m.SessionID)
	return nil, nil
}

func (c *agentConn) SignWithFlags(key ssh.PublicKey, data []byte, flags agent.SignatureFlags) (*ssh.Signature, error) {
	a := c.a
	a.mu.Lock()
	defer a.mu.Unlock()
	if c.sid == nil {
		a.unbound = true
		return nil, errRefused
	}
	if a.closed || a.signed || !bytes.Equal(key.Marshal(), a.public.Marshal()) || !c.approved(data) {
		return nil, errRefused
	}
	var sig *ssh.Signature
	var err error
	alg := ""
	switch {
	case flags&agent.SignatureFlagRsaSha512 != 0:
		alg = ssh.KeyAlgoRSASHA512
	case flags&agent.SignatureFlagRsaSha256 != 0:
		alg = ssh.KeyAlgoRSASHA256
	}
	if as, ok := a.key.Signer.(ssh.AlgorithmSigner); ok && alg != "" && a.public.Type() == ssh.KeyAlgoRSA {
		sig, err = as.SignWithAlgorithm(rand.Reader, data, alg)
	} else {
		sig, err = a.key.Signer.Sign(rand.Reader, data)
	}
	if err != nil {
		return nil, errRefused
	}
	a.signed = true
	a.key.Wipe()
	go a.Close() // the answer still goes: only the listener closes
	return sig, nil
}

// approved checks that data is the login (RFC 4252 §7) of the approved user,
// with this key, in the session the server signed.
func (c *agentConn) approved(data []byte) bool {
	r := &reader{b: data}
	sid := r.str()
	kind := r.byte()
	user, service, method := r.str(), r.str(), r.str()
	hasSig := r.byte()
	_ = r.str() // algorithm
	pub := r.str()
	if r.bad || kind != 50 || hasSig != 1 || !bytes.Equal(sid, c.sid) ||
		string(user) != c.a.user || string(service) != "ssh-connection" || !bytes.Equal(pub, c.a.public.Marshal()) {
		return false
	}
	switch string(method) {
	case "publickey":
	case "publickey-hostbound-v00@openssh.com":
		if !bytes.Equal(r.str(), c.a.host.Marshal()) {
			return false
		}
	default:
		return false
	}
	return !r.bad && len(r.b) == 0
}

func (c *agentConn) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return c.SignWithFlags(key, data, 0)
}
func (c *agentConn) Add(agent.AddedKey) error       { return errRefused }
func (c *agentConn) Remove(ssh.PublicKey) error     { return errRefused }
func (c *agentConn) RemoveAll() error               { return errRefused }
func (c *agentConn) Lock([]byte) error              { return errRefused }
func (c *agentConn) Unlock([]byte) error            { return errRefused }
func (c *agentConn) Signers() ([]ssh.Signer, error) { return nil, errRefused }

// reader takes the fields of an SSH message; bad once one is missing.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) byte() byte {
	if len(r.b) < 1 {
		r.bad = true
		return 0
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v
}

func (r *reader) str() []byte {
	if len(r.b) < 4 {
		r.bad = true
		return nil
	}
	n := int64(r.b[0])<<24 | int64(r.b[1])<<16 | int64(r.b[2])<<8 | int64(r.b[3])
	if n > int64(len(r.b)-4) {
		r.bad = true
		return nil
	}
	v := r.b[4 : 4+n]
	r.b = r.b[4+n:]
	return v
}
