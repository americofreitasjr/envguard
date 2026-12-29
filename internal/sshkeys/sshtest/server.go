// Package sshtest is a small SSH server for the tests: one account in a
// temporary folder, with its authorized_keys.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Server is a running server.
type Server struct {
	Port int
	User string
	Home string // the account's folder
	Key  ssh.PublicKey

	mu       sync.Mutex
	Execs    []string // commands received
	Logins   int
	forwards []string
	signer   ssh.Signer
	ln       net.Listener
}

func newHostKey(t testing.TB) ssh.Signer {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// New starts a server for the user deploy, closed with the test.
func New(t testing.TB) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{User: "deploy", Home: t.TempDir(), Port: ln.Addr().(*net.TCPAddr).Port, ln: ln}
	s.Rekey(t)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

// Rekey gives the server another identity, as after a reinstall.
func (s *Server) Rekey(t testing.TB) {
	k := newHostKey(t)
	s.mu.Lock()
	s.signer, s.Key = k, k.PublicKey()
	s.mu.Unlock()
}

// KeysFile is the account's authorized_keys.
func (s *Server) KeysFile() string { return filepath.Join(s.Home, ".ssh", "authorized_keys") }

// Authorize writes the authorized_keys.
func (s *Server) Authorize(t testing.TB, content string) {
	if err := os.MkdirAll(filepath.Dir(s.KeysFile()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.KeysFile(), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Seen are the commands received and the logins made so far.
func (s *Server) Seen() (execs []string, logins int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.Execs...), s.Logins
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		data, _ := os.ReadFile(s.KeysFile())
		for _, line := range strings.Split(string(data), "\n") {
			p, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
			if err == nil && m.User() == s.User && string(p.Marshal()) == string(k.Marshal()) {
				return nil, nil
			}
		}
		return nil, errors.New("não")
	}}
	s.mu.Lock()
	cfg.AddHostKey(s.signer)
	s.mu.Unlock()
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	s.mu.Lock()
	s.Logins++
	s.mu.Unlock()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() == "direct-tcpip" {
			go s.forward(nc)
			continue
		}
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, rs, err := nc.Accept()
		if err != nil {
			return
		}
		go s.session(ch, rs)
	}
}

// Forwarded are the addresses the clients asked to reach through the server.
func (s *Server) Forwarded() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.forwards...)
}

func (s *Server) forward(nc ssh.NewChannel) {
	var m struct {
		Host     string
		Port     uint32
		From     string
		FromPort uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &m); err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "")
		return
	}
	addr := net.JoinHostPort(m.Host, strconv.Itoa(int(m.Port)))
	s.mu.Lock()
	s.forwards = append(s.forwards, addr)
	s.mu.Unlock()
	to, err := net.Dial("tcp", addr)
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "")
		return
	}
	defer to.Close()
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(to, ch); _ = to.Close() }()
	_, _ = io.Copy(ch, to)
}

func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for r := range reqs {
		switch r.Type {
		case "exec", "shell":
			var m struct{ Command string }
			_ = ssh.Unmarshal(r.Payload, &m)
			s.mu.Lock()
			s.Execs = append(s.Execs, m.Command)
			s.mu.Unlock()
			_ = r.Reply(true, nil)
			code := s.run(m.Command, ch)
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(code)}))
			return
		default:
			_ = r.Reply(r.Type == "env" || r.Type == "pty-req", nil)
		}
	}
}

// run runs the command as the account; "echo …" works without a shell, for
// Windows.
func (s *Server) run(command string, ch ssh.Channel) int {
	if rest, ok := strings.CutPrefix(command, "echo "); ok {
		_, _ = io.WriteString(ch, rest+"\n")
		return 0
	}
	if command == "" {
		_, _ = io.WriteString(ch, "sessão aberta\n")
		return 7
	}
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir, cmd.Env = s.Home, []string{"HOME=" + s.Home, "PATH=" + os.Getenv("PATH")}
	cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
	// As sshd: the end of the command ends the session, even if the client
	// never closes its input (the ssh of Windows). With cmd.Stdin, Wait would
	// wait for it forever.
	in, err := cmd.StdinPipe()
	if err != nil {
		return 127
	}
	if err := cmd.Start(); err != nil {
		return 127
	}
	go func() { _, _ = io.Copy(in, ch); _ = in.Close() }()
	if err := cmd.Wait(); err != nil {
		var e *exec.ExitError
		if errors.As(err, &e) {
			return e.ExitCode()
		}
		return 127
	}
	return 0
}
