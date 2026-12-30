package sshkeys

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/sshkeys/sshtest"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// T403 (doc 06 §63.4): the path and the ports are inside the signature; a
// server without them is signed as before; and the first one moves the file
// to the version that older programs refuse.
func TestT403OptionsSigned(t *testing.T) {
	me := signer(t, "age1eu")
	s := NewStore()
	kid, id, jump := registry.NewID(), registry.NewID(), registry.NewID()
	s.Keys[kid] = &Key{Name: "k", Public: gen(t).Public()}
	s.Servers[jump] = &Server{Name: "bastion", Addr: "a", Port: 22, User: "u", Key: kid}
	s.Servers[id] = &Server{Name: "banco", Addr: "b", Port: 22, User: "u", Key: kid}
	if msg := string(serverMessage(id, s.Servers[id])); !strings.HasSuffix(msg, `{"nome":"banco","endereco":"b","porta":22,"usuario":"u","chave":"`+kid+`","identificacao":"","assinaturas":null}`) {
		t.Fatalf("a assinatura de um servidor sem opções mudou: %s", msg)
	}
	data, _ := s.Marshal()
	if !strings.Contains(string(data), `"versao": 1`) {
		t.Fatalf("sem opções, a versão continua 1: %s", data)
	}
	base := Options{Via: jump, Forwards: []Forward{{5433, "10.0.0.8", 5432}}, Socks: 1080, Alive: 30}
	for name, change := range map[string]func(o *Options){
		"caminho":   func(o *Options) { o.Via = "" },
		"destino":   func(o *Options) { o.Forwards = []Forward{{5433, "10.0.0.9", 5432}} },
		"porta":     func(o *Options) { o.Forwards = append(o.Forwards, Forward{6379, "x", 1}) },
		"proxy":     func(o *Options) { o.Socks = 1081 },
		"intervalo": func(o *Options) { o.Alive = 0 },
	} {
		s.Servers[id].Options = base
		s.SignServer(id, me)
		if tr, _ := s.ServerTrust(id, me); tr != Own {
			t.Fatal("assinatura inválida")
		}
		change(&s.Servers[id].Options)
		if tr, _ := s.ServerTrust(id, me); tr != Untrusted {
			t.Errorf("%s alterado por fora e a assinatura ainda vale", name)
		}
	}
	s.Servers[id].Options = base
	if data, _ = s.Marshal(); !strings.Contains(string(data), `"versao": 2`) {
		t.Errorf("com opções, a versão é 2: %s", data)
	}
	back, err := Parse(data)
	if err != nil || !back.Servers[id].Same(s.Servers[id]) {
		t.Errorf("leitura: %v", err)
	}
	if _, err := Parse([]byte(`{"versao":4}`)); err == nil {
		t.Error("aceitou uma versão mais nova")
	}
}

// T404 (doc 06 §63.2): the path has an end, up to three servers and no
// circle; the fields are checked.
func TestT404RouteAndFields(t *testing.T) {
	s := NewStore()
	ids := make([]string, 5)
	for i := range ids {
		ids[i] = registry.NewID()
		s.Servers[ids[i]] = &Server{Name: fmt.Sprintf("s%d", i)}
	}
	link := func(from, to int) { s.Servers[ids[from]].Via = ids[to] }
	link(0, 1)
	link(1, 2)
	link(2, 3)
	if r, err := s.Route(ids[0]); err != nil || !slices.Equal(r, []string{ids[3], ids[2], ids[1]}) {
		t.Fatalf("caminho: %v, %v", r, err)
	}
	if by := s.Through(ids[1]); !slices.Equal(by, []string{ids[0]}) {
		t.Errorf("quem passa por s1: %v", by)
	}
	link(3, 4)
	if _, err := s.Route(ids[0]); err == nil || !strings.Contains(err.Error(), "mais de 3") {
		t.Errorf("quatro servidores: %v", err)
	}
	link(3, 1)
	if _, err := s.Route(ids[0]); err == nil || !strings.Contains(err.Error(), "duas vezes") {
		t.Errorf("volta: %v", err)
	}
	link(0, 0)
	if _, err := s.Route(ids[0]); err == nil {
		t.Error("um servidor por ele mesmo")
	}
	s.Servers[ids[0]].Via = registry.NewID()
	if _, err := s.Route(ids[0]); err == nil || !strings.Contains(err.Error(), "não está mais na lista") {
		t.Errorf("intermediário removido: %v", err)
	}
	many := make([]Forward, 11)
	for i := range many {
		many[i] = Forward{5000 + i, "x", 1}
	}
	for name, o := range map[string]Options{
		"id":             {Via: "../../x"},
		"onze portas":    {Forwards: many},
		"repetida":       {Forwards: []Forward{{5433, "x", 1}, {5433, "y", 1}}},
		"igual ao proxy": {Forwards: []Forward{{1080, "x", 1}}, Socks: 1080},
		"opção":          {Forwards: []Forward{{5433, "-oProxyCommand=x", 1}}},
		"espaço":         {Forwards: []Forward{{5433, "x y", 1}}},
		"porta 0":        {Forwards: []Forward{{0, "x", 1}}},
		"proxy":          {Socks: 70000},
		"intervalo":      {Alive: 4000},
	} {
		if checkOptions(o) == nil {
			t.Errorf("%s: aceito", name)
		}
	}
	for _, d := range []string{"", "10.0.0.8", "10.0.0.8:0", "x:y", ":5432", "a:b:1"} {
		if _, err := ParseForward("5433", d); err == nil {
			t.Errorf("destino %q aceito", d)
		}
	}
	if f, err := ParseForward("5433", "[::1]:5432"); err != nil || f.Dest() != "[::1]:5432" {
		t.Errorf("IPv6: %v, %v", f, err)
	}
}

// chain starts n servers, each one with its own key, and gives the hops to
// the last one and it.
func chain(t *testing.T, n int) (srvs []*sshtest.Server, hops []Hop, key *Private) {
	t.Helper()
	for i := 0; i < n; i++ {
		srv, k := sshtest.New(t), gen(t)
		srv.Authorize(t, k.Public()+"\n")
		srvs = append(srvs, srv)
		if i == n-1 {
			return srvs, hops, k
		}
		hops = append(hops, Hop{Name: fmt.Sprintf("s%d", i), Target: Target{"127.0.0.1", srv.Port, srv.User, srv.Key}, Key: k})
	}
	return
}

// T405 (doc 06 §63.3): the system's ssh reaches the server through one and
// through three others; each one is entered once and only passes the
// connection on; and every key is erased.
func TestT405ThroughServers(t *testing.T) {
	for _, n := range []int{1, 3} {
		srvs, hops, key := chain(t, n+1)
		last := srvs[n]
		path, err := OpenPath(context.Background(), hops)
		if err != nil {
			t.Fatal(err)
		}
		defer path.Close()
		for _, h := range hops {
			if h.Key.Signer != nil {
				t.Errorf("a chave de %s ficou na memória", h.Name)
			}
		}
		s, out := session(t, last, last.Key, "echo", "cheguei")
		s.Path = path
		if code, err := s.Run(context.Background(), key); err != nil || code != 0 || !strings.Contains(out.String(), "cheguei") {
			t.Fatalf("por %d: código %d, %v, %s", n, code, err, out)
		}
		for i, srv := range srvs {
			execs, logins := srv.Seen()
			if logins != 1 || i < n && (len(execs) != 0 || len(srv.Forwarded()) != 1) {
				t.Errorf("servidor %d: %d entradas, comandos %v, passou %v", i, logins, execs, srv.Forwarded())
			}
		}
	}
}

// T406 (doc 06 §63.6): a server in the way with another identity never gets
// the login; and one in the way cannot stand in for the last.
func TestT406PathIdentities(t *testing.T) {
	srvs, hops, key := chain(t, 3)
	other := sshtest.New(t)
	hops[1].Host = other.Key
	if _, err := OpenPath(context.Background(), hops); err == nil || !strings.Contains(err.Error(), "s1") {
		t.Fatalf("intermediário trocado: %v", err)
	}
	if _, n := srvs[1].Seen(); n != 0 || hops[0].Key.Signer != nil || hops[1].Key.Signer != nil {
		t.Error("entrou no servidor trocado, ou uma chave ficou na memória")
	}
	key.Wipe()

	srvs, hops, key = chain(t, 2)
	path, err := OpenPath(context.Background(), hops)
	if err != nil {
		t.Fatal(err)
	}
	defer path.Close()
	s, _ := session(t, srvs[1], other.Key, "echo", "x")
	s.Path = path
	if _, err := s.Run(context.Background(), key); err != ErrNotSigned {
		t.Errorf("destino trocado: %v", err)
	}
	if _, n := srvs[1].Seen(); n != 0 {
		t.Error("entrou no destino trocado")
	}

	// A server in the way that does not take the key, and one that does not
	// reach the next, are named.
	srvs, hops, _ = chain(t, 2)
	srvs[0].Authorize(t, "")
	if _, err := OpenPath(context.Background(), hops); err == nil || !strings.Contains(err.Error(), "s0, no caminho, não aceitou") {
		t.Errorf("chave recusada no caminho: %v", err)
	}
	_, hops, _ = chain(t, 2)
	path, err = OpenPath(context.Background(), hops)
	if err != nil {
		t.Fatal(err)
	}
	defer path.Close()
	if _, err := ProbeThrough(context.Background(), path, "127.0.0.1", 1, nil); err == nil || !strings.Contains(err.Error(), "s0 não conseguiu chegar") {
		t.Errorf("sem alcance: %v", err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// T407 (doc 06 §63.2): only the approved ports, only on 127.0.0.1, and the
// protections of the ssh stay.
func TestT407TunnelArgs(t *testing.T) {
	s := &Session{ID: "x", Target: Target{Host: gen(t).Signer.PublicKey(), User: "ana"}}
	plain := strings.Join(s.sshArgs("a", "k", "10.0.0.8", 22), " ")
	if !strings.Contains(plain, "ClearAllForwardings=yes") || strings.Contains(plain, " -L ") || strings.Contains(plain, " -N ") {
		t.Errorf("sem túnel: %s", plain)
	}
	s.Options = Options{Forwards: []Forward{{5433, "10.0.0.8", 5432}, {5434, "::1", 1}}, Socks: 1080, Alive: 30}
	s.TunnelOnly = true
	got := strings.Join(s.sshArgs("a", "k", "10.0.0.8", 22), " ")
	for _, want := range []string{"-L 127.0.0.1:5433:10.0.0.8:5432", "-L 127.0.0.1:5434:[::1]:1", "-D 127.0.0.1:1080", " -N ", "GatewayPorts=no", "ExitOnForwardFailure=yes",
		"ServerAliveInterval=30", "-F none", "ForwardAgent=no", "PermitLocalCommand=no", "ControlMaster=no", "StrictHostKeyChecking=yes"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em %s", want, got)
		}
	}
	if strings.Contains(got, "ProxyJump") || strings.Contains(got, "ProxyCommand") {
		t.Errorf("o ssh não pode abrir o caminho: %s", got)
	}
}

// T408 (doc 06 §63.3): with the system's ssh, behind another server, a port
// of this computer brings what the server sees, and nothing else runs.
func TestT408Tunnel(t *testing.T) {
	db, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	go func() {
		for {
			c, err := db.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "banco fictício")
			_ = c.Close()
		}
	}()
	srvs, hops, key := chain(t, 2)
	path, err := OpenPath(context.Background(), hops)
	if err != nil {
		t.Fatal(err)
	}
	defer path.Close()
	s, out := session(t, srvs[1], srvs[1].Key)
	port, addr := freePort(t), db.Addr().(*net.TCPAddr)
	s.Path, s.TunnelOnly, s.Options = path, true, Options{Forwards: []Forward{{port, "127.0.0.1", addr.Port}}}
	up := make(chan struct{})
	s.Opened = func() { close(up) }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done, code := make(chan struct{}), -1
	go func() { defer close(done); code, _ = s.Run(ctx, key) }()
	select {
	case <-up:
	case <-done:
		t.Fatalf("o ssh terminou: %s", out)
	case <-time.After(20 * time.Second):
		t.Fatal("o túnel não abriu")
	}
	if PortFree(port) {
		t.Error("a porta aberta aparece como livre")
	}
	c, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(c)
	_ = c.Close()
	if string(got) != "banco fictício" {
		t.Errorf("veio %q", got)
	}
	// Ctrl+C that only reaches this program closes the ports too.
	if me, err := os.FindProcess(os.Getpid()); err != nil || me.Signal(os.Interrupt) != nil {
		cancel() // Windows does not send it
	} else {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("o túnel continuou aberto depois do Ctrl+C")
		}
		if code != 0 {
			t.Errorf("fechar o túnel com Ctrl+C saiu com %d", code)
		}
	}
	<-done
	if !PortFree(port) {
		t.Error("a porta continuou aberta")
	}
	if execs, _ := srvs[1].Seen(); len(execs) != 0 {
		t.Errorf("o túnel rodou algo no servidor: %v", execs)
	}
}

// T409 (doc 06 §63.1): the options of ~/.ssh/config fill the form; what runs
// a command or opens a port to others is never read.
func TestT409ConfigOptions(t *testing.T) {
	c := parseConfig(`
Host banco
  HostName 10.0.0.8
  User ana
  ProxyJump bastion
  LocalForward 5433 10.0.0.8:5432
  LocalForward localhost:6380 cache.interno:6379
  LocalForward 0.0.0.0:7000 x:1
  LocalForward /tmp/s /tmp/r
  ProxyCommand touch /tmp/x
Host dois
  User ana
  ProxyJump a,ana2@b.exemplo:2222
Host sem
  User ana
  ProxyJump none
  DynamicForward 99999
Host *
  DynamicForward 1080
  ServerAliveInterval 30
`, "/home/ana")
	b := c.Lookup("banco")
	want := Options{Forwards: []Forward{{5433, "10.0.0.8", 5432}, {6380, "cache.interno", 6379}}, Socks: 1080, Alive: 30}
	x, _ := json.Marshal(b.Options)
	y, _ := json.Marshal(want)
	if b.Jump != "bastion" || string(x) != string(y) {
		t.Errorf("banco: %q, %s", b.Jump, x)
	}
	if d := c.Lookup("dois"); d.Jump != "ana2@b.exemplo:2222" {
		t.Errorf("o último servidor é o que chega: %q", d.Jump)
	}
	if j := c.JumpServer("ana2@b.exemplo:2222"); j.Name != "b.exemplo" || j.User != "ana2" || j.Port != 2222 || j.Addr != "b.exemplo" {
		t.Errorf("servidor do caminho: %+v", j)
	}
	if s := c.Lookup("sem"); s.Jump != "" || !s.Options.None() {
		t.Errorf("none e porta inválida: %+v", s)
	}
}

// T410 (doc 06 §63.1): the known_hosts gives the identity of a server that
// this computer only reaches through another.
func TestT410KnownKey(t *testing.T) {
	dir := t.TempDir()
	if KnownKey(dir, "10.0.0.8", 22) != nil {
		t.Error("sem known_hosts")
	}
	k, p := gen(t).Signer.PublicKey(), gen(t).Signer.PublicKey()
	text := knownhosts.Line([]string{knownhosts.HashHostname("10.0.0.8")}, k) + "\n" + knownhosts.Line([]string{"[10.0.0.8]:2222"}, p) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	same := func(a, b ssh.PublicKey) bool { return a != nil && PublicLine(a) == PublicLine(b) }
	if !same(KnownKey(dir, "10.0.0.8", 22), k) || !same(KnownKey(dir, "10.0.0.8", 2222), p) || KnownKey(dir, "10.0.0.9", 22) != nil {
		t.Error("identificação do known_hosts")
	}
}
