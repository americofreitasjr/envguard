package sshkeys

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/sshkeys/sshtest"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func signer(t *testing.T, name string) registry.Signer {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return registry.Signer{Recipient: name, Key: k}
}

func gen(t *testing.T) *Private {
	t.Helper()
	p, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pemOf(t *testing.T, raw any, pass string) []byte {
	t.Helper()
	var b *pem.Block
	var err error
	if pass == "" {
		b, err = ssh.MarshalPrivateKey(raw, "")
	} else {
		b, err = ssh.MarshalPrivateKeyWithPassphrase(raw, "", []byte(pass))
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(b)
}

// T244: every accepted format opens, is sealed without the private key or
// the password in the file, and opens again as the same key.
func TestT244KeyFormats(t *testing.T) {
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rs, _ := rsa.GenerateKey(rand.Reader, 2048)
	id, _ := age.GenerateX25519Identity()
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rs)})
	p8, _ := x509.MarshalPKCS8PrivateKey(ec)
	const pass = "senha-canario-ssh"
	for name, c := range map[string]struct {
		data []byte
		pass string
	}{
		"ed25519":           {pemOf(t, ed, ""), ""},
		"ed25519 com senha": {pemOf(t, ed, pass), pass},
		"ecdsa":             {pemOf(t, ec, ""), ""},
		"rsa com senha":     {pemOf(t, rs, pass), pass},
		"rsa PEM":           {pkcs1, ""},
		"ecdsa PKCS8":       {pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p8}), ""},
		"senha sobrando":    {pemOf(t, ed, ""), "sobra"},
	} {
		p, err := ParsePrivate(c.data, []byte(c.pass))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		pub := p.Public()
		enc, err := p.Seal([]string{id.Recipient().String()})
		if err != nil {
			t.Fatal(name, err)
		}
		if bytes.Contains(enc, []byte("PRIVATE KEY")) || bytes.Contains(enc, []byte(pass)) {
			t.Errorf("%s: o arquivo mostra a chave", name)
		}
		f, err := envfile.ParseEnc(enc)
		if err != nil {
			t.Fatal(name, err)
		}
		kvs, err := f.DecryptAll(id)
		if err != nil || !IsSecret(kvs[0].Value) {
			t.Fatal(name, err)
		}
		back, err := Open(kvs, pub)
		if err != nil || back.Public() != pub {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := Open(kvs, gen(t).Public()); err == nil {
			t.Errorf("%s: abriu com outra chave pública", name)
		}
		back.Wipe()
		if back.Signer != nil {
			t.Error("a chave continua na memória")
		}
	}
	if _, err := ParsePrivate(pemOf(t, ed, pass), nil); err != ErrPassphrase {
		t.Errorf("sem a senha: %v", err)
	}
	if _, err := ParsePrivate(pemOf(t, ed, pass), []byte("errada")); err != ErrWrongPassphrase {
		t.Errorf("senha errada: %v", err)
	}
	if _, err := ParsePrivate([]byte("canario-nao-e-chave"), nil); err == nil || strings.Contains(err.Error(), "canario") {
		t.Errorf("o que não é chave: %v", err)
	}
	t.Setenv("GODEBUG", "rsa1024min=0")
	if weak, err := rsa.GenerateKey(rand.Reader, 1024); err == nil {
		if _, err := newPrivate(weak); err == nil {
			t.Error("RSA de 1024 bits aceita")
		}
	}
}

func TestLocalKeys(t *testing.T) {
	dir := t.TempDir()
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	write := func(n string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("id_ed25519", pemOf(t, ed, ""))
	write("servidor", pemOf(t, ed, "x"))
	write("known_hosts", []byte("nada"))
	write("config", []byte("Host a"))
	write("servidor.pub", []byte("ssh-ed25519 AAAA"))
	got := LocalKeys(dir)
	if len(got) != 2 || got[0].Name != "id_ed25519" || got[0].Encrypted || !got[1].Encrypted || got[0].Public == "" || got[0].Public != got[1].Public {
		t.Fatalf("%+v", got)
	}
	if LocalKeys(filepath.Join(dir, "nao-existe")) != nil {
		t.Error("pasta que não existe")
	}
}

// T250: an item changed outside EnvGuard has no trust; another computer's is
// told apart until this one signs it.
func TestT250Trust(t *testing.T) {
	ana, rui := signer(t, "age1ana"), signer(t, "age1rui")
	s := NewStore()
	kid, sid := registry.NewID(), registry.NewID()
	s.Keys[kid] = &Key{Name: "trabalho", Public: gen(t).Public()}
	s.Servers[sid] = &Server{Name: "servidor-prod", Addr: "10.0.0.5", Port: 22, User: "deploy", Key: kid, HostKey: gen(t).Public()}
	s.SignKey(kid, ana)
	s.SignServer(sid, ana)
	data, _ := s.Marshal()
	s, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if tr, _ := s.ServerTrust(sid, ana); tr != Own {
		t.Errorf("neste computador: %v", tr)
	}
	if tr, by := s.ServerTrust(sid, rui); tr != Foreign || by != "age1ana" {
		t.Errorf("no outro: %v %s", tr, by)
	}
	if !s.AdoptServer(sid, rui) || s.AdoptServer(sid, rui) {
		t.Error("adotar assina uma vez só")
	}
	if tr, _ := s.ServerTrust(sid, rui); tr != Own {
		t.Errorf("depois de aprovar: %v", tr)
	}
	if tr, _ := s.ServerTrust(sid, ana); tr != Own {
		t.Error("adotar tirou a assinatura do outro")
	}
	s.Servers[sid].Addr = "10.6.6.6"
	for _, who := range []registry.Signer{ana, rui} {
		if tr, _ := s.ServerTrust(sid, who); tr != Untrusted {
			t.Errorf("alterado fora do EnvGuard: %v", tr)
		}
	}
	// A signature under this computer's name with another key is nothing.
	forged := signer(t, "age1ana")
	s.SignServer(sid, forged)
	if tr, _ := s.ServerTrust(sid, ana); tr != Untrusted {
		t.Errorf("assinatura com outra chave: %v", tr)
	}
	if s.KeyByPublic(gen(t).Signer.PublicKey()) != "" {
		t.Error("achou uma chave que não existe")
	}
	s.Servers[registry.NewID()] = &Server{Name: "SERVIDOR-prod"}
	if _, err := s.FindServer("servidor-prod"); err == nil {
		t.Error("dois servidores com o mesmo nome")
	}
	if _, err := Parse([]byte("{")); err == nil {
		t.Error("arquivo corrompido")
	}
	if _, err := Parse([]byte(`{"versao":9}`)); err == nil {
		t.Error("versão mais nova")
	}
	if s, _ := Parse([]byte(`{"chaves":{"../x":{"nome":"a"}},"servidores":{"b":null}}`)); len(s.Keys)+len(s.Servers) != 0 {
		t.Error("identificador que sai da pasta")
	}
}

func TestCheckServer(t *testing.T) {
	ok := Server{Name: "servidor-prod", Addr: "10.0.0.5", Port: 22, User: "deploy"}
	if err := CheckServer(&ok); err != nil {
		t.Fatal(err)
	}
	for _, f := range []func(*Server){
		func(s *Server) { s.Name = "-oProxyCommand=x" },
		func(s *Server) { s.Name = "a b" },
		func(s *Server) { s.Addr = "-oProxyCommand=x" },
		func(s *Server) { s.Addr = "a;b" },
		func(s *Server) { s.Addr = "ana@servidor" },
		func(s *Server) { s.User = "-l" },
		func(s *Server) { s.User = "" },
		func(s *Server) { s.Port = 0 },
	} {
		v := ok
		f(&v)
		if CheckServer(&v) == nil {
			t.Errorf("aceito: %+v", v)
		}
	}
}

// T248: a hostile config only suggests; nothing of it runs.
func TestT248Config(t *testing.T) {
	home := t.TempDir()
	mark := filepath.Join(home, "executou")
	c := parseConfig(`
User padrao
Host prod "outro nome" *.lan
  HostName=10.0.0.5
  Port 2222
  User deploy
  IdentityFile ~/.ssh/trabalho
  ProxyCommand touch `+mark+`
  LocalCommand touch `+mark+`
Host -oProxyCommand=touch
Match exec "touch `+mark+`"
  HostName 6.6.6.6
Host git.exemplo.com
  IdentityFile vault_key # comentário
Host *
  Port 22
`, home)
	got := c.Suggestions()
	if len(got) != 2 || got[0].Name != "prod" || got[0].Addr != "10.0.0.5" || got[0].Port != 2222 || got[0].User != "padrao" ||
		got[0].IdentityFile != filepath.Join(home, ".ssh", "trabalho") || got[1].Name != "git.exemplo.com" {
		t.Fatalf("%+v", got)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("o config executou um comando")
	}
	if !c.Opaque || !c.GitUses("git@github.com:ana/cofre.git", "/x/qualquer") {
		t.Error("com Match, na dúvida a chave é do git")
	}
	c = parseConfig("Host git.exemplo.com\n  IdentityFile vault_key\n", home)
	for _, x := range []struct {
		remote, file string
		want         bool
	}{
		{"git@git.exemplo.com:ana/cofre.git", filepath.Join(home, ".ssh", "vault_key"), true},
		{"git@git.exemplo.com:ana/cofre.git", filepath.Join(home, ".ssh", "id_rsa"), false},
		{"ssh://git@github.com:22/ana/cofre.git", filepath.Join(home, ".ssh", "id_ed25519"), true},
		{"ssh://git@github.com/ana/cofre.git", filepath.Join(home, ".ssh", "trabalho"), false},
		{"https://github.com/ana/cofre.git", filepath.Join(home, ".ssh", "id_ed25519"), false},
		{"/srv/cofre.git", filepath.Join(home, ".ssh", "id_ed25519"), false},
		{`C:\cofre.git`, filepath.Join(home, ".ssh", "id_ed25519"), false},
	} {
		if g := c.GitUses(x.remote, x.file); g != x.want {
			t.Errorf("GitUses(%s, %s) = %v", x.remote, x.file, g)
		}
	}
}

func TestVersion(t *testing.T) {
	for v, ok := range map[string]bool{
		"OpenSSH_8.9p1 Ubuntu-3, OpenSSL 3.0.2": true, "OpenSSH_9.8p1, LibreSSL": true, "OpenSSH_for_Windows_9.5p1, LibreSSL 3.8.2": true,
		"OpenSSH_10.0p2": true, "OpenSSH_8.8p1": false, "OpenSSH_for_Windows_8.1p1": false, "Dropbear v2022": false,
	} {
		if (checkVersion(v) == nil) != ok {
			t.Errorf("%s", v)
		}
	}
}

// login is what an ssh signs to log in.
func login(sid []byte, user string, key, host ssh.PublicKey) []byte {
	m := struct {
		SID     []byte
		Kind    byte
		User    string
		Service string
		Method  string
		HasSig  bool
		Algo    string
		Key     []byte
		Host    []byte
	}{sid, 50, user, "ssh-connection", "publickey-hostbound-v00@openssh.com", true, key.Type(), key.Marshal(), host.Marshal()}
	return ssh.Marshal(m)
}

func bind(host ssh.Signer, sid []byte, fwd bool) []byte {
	sig, _ := host.Sign(rand.Reader, sid)
	return ssh.Marshal(struct {
		HostKey, SID, Sig []byte
		Fwd               bool
	}{host.PublicKey().Marshal(), sid, ssh.Marshal(sig), fwd})
}

// T246: the agent signs only the approved login, once.
func TestT246AgentRefuses(t *testing.T) {
	host, other := gen(t), gen(t)
	sid := []byte("sessao-canario")
	type step func(c *agentConn, pub ssh.PublicKey) []byte
	good := func(c *agentConn, pub ssh.PublicKey) []byte {
		if _, err := c.Extension(bindExtension, bind(host.Signer, sid, false)); err != nil {
			t.Fatal(err)
		}
		return login(sid, "deploy", pub, host.Signer.PublicKey())
	}
	start := func(limit time.Duration) (*Agent, ssh.PublicKey) {
		k := gen(t)
		pub := k.Signer.PublicKey()
		a, err := startAgent(k, host.Signer.PublicKey(), "deploy", limit)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(a.Close)
		return a, pub
	}
	for name, f := range map[string]step{
		"outra sessão": func(c *agentConn, pub ssh.PublicKey) []byte {
			good(c, pub)
			return login([]byte("outra"), "deploy", pub, host.Signer.PublicKey())
		},
		"outro usuário": func(c *agentConn, pub ssh.PublicKey) []byte {
			good(c, pub)
			return login(sid, "root", pub, host.Signer.PublicKey())
		},
		"outro servidor no login": func(c *agentConn, pub ssh.PublicKey) []byte {
			good(c, pub)
			return login(sid, "deploy", pub, other.Signer.PublicKey())
		},
		"outra chave no login": func(c *agentConn, pub ssh.PublicKey) []byte {
			good(c, pub)
			return login(sid, "deploy", other.Signer.PublicKey(), host.Signer.PublicKey())
		},
		"dados a mais": func(c *agentConn, pub ssh.PublicKey) []byte { return append(good(c, pub), 0) },
		"dados soltos": func(c *agentConn, pub ssh.PublicKey) []byte { good(c, pub); return []byte("assine isto") },
		"sem vínculo": func(c *agentConn, pub ssh.PublicKey) []byte {
			return login(sid, "deploy", pub, host.Signer.PublicKey())
		},
		"outro servidor": func(c *agentConn, pub ssh.PublicKey) []byte {
			if _, err := c.Extension(bindExtension, bind(other.Signer, sid, false)); err == nil {
				t.Error("vinculou a outro servidor")
			}
			return login(sid, "deploy", pub, host.Signer.PublicKey())
		},
		"repasse": func(c *agentConn, pub ssh.PublicKey) []byte {
			if _, err := c.Extension(bindExtension, bind(host.Signer, sid, true)); err == nil {
				t.Error("vinculou um repasse")
			}
			return login(sid, "deploy", pub, host.Signer.PublicKey())
		},
		"assinatura do servidor falsa": func(c *agentConn, pub ssh.PublicKey) []byte {
			sig, _ := other.Signer.Sign(rand.Reader, sid)
			m := ssh.Marshal(struct {
				HostKey, SID, Sig []byte
				Fwd               bool
			}{host.Signer.PublicKey().Marshal(), sid, ssh.Marshal(sig), false})
			if _, err := c.Extension(bindExtension, m); err == nil {
				t.Error("aceitou a assinatura de outro servidor")
			}
			return login(sid, "deploy", pub, host.Signer.PublicKey())
		},
	} {
		a, pub := start(time.Minute)
		c := &agentConn{a: a}
		if _, err := c.SignWithFlags(pub, f(c, pub), 0); err == nil || a.Signed() {
			t.Errorf("%s: assinou", name)
		}
		if name == "sem vínculo" && !a.Unbound() {
			t.Error("não notou o ssh antigo")
		}
	}

	a, pub := start(time.Minute)
	c := &agentConn{a: a}
	data := good(c, pub)
	if _, err := c.SignWithFlags(other.Signer.PublicKey(), data, 0); err == nil {
		t.Error("assinou com outra chave")
	}
	sig, err := c.SignWithFlags(pub, data, 0)
	if err != nil || pub.Verify(data, sig) != nil {
		t.Fatalf("o login aprovado: %v", err)
	}
	if _, err := c.SignWithFlags(pub, data, 0); err == nil {
		t.Error("assinou duas vezes")
	}
	a.mu.Lock() // Close runs apart
	kept := a.key.Signer != nil
	a.mu.Unlock()
	if kept {
		t.Error("a chave ficou na memória depois do login")
	}
	if _, err := c.Extension("outra", nil); err != agent.ErrExtensionUnsupported {
		t.Error(err)
	}

	a, pub = start(30 * time.Millisecond)
	c = &agentConn{a: a}
	data = good(c, pub)
	<-a.done
	if _, err := c.SignWithFlags(pub, data, 0); err == nil {
		t.Error("assinou depois do prazo")
	}
}

func session(t *testing.T, srv *sshtest.Server, host ssh.PublicKey, command ...string) (*Session, *bytes.Buffer) {
	t.Helper()
	p, err := FindSSH(context.Background())
	if err != nil {
		t.Skip(err)
	}
	var out bytes.Buffer
	return &Session{SSH: p, ID: registry.NewID(), Target: Target{Addr: "127.0.0.1", Port: srv.Port, User: srv.User, Host: host},
		Command: command, Stdout: &out, Stderr: &out, Env: os.Environ()}, &out
}

// T245 and T248 with the system's ssh: the approved server connects, with a
// hostile ~/.ssh/config that does not run; another identity never logs in.
func TestT245SystemSSH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(home, "outro-agente"))
	mark := filepath.Join(home, "executou")
	_ = os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	_ = os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("Host *\n  ProxyCommand touch "+mark+"\n"), 0o600)

	srv := sshtest.New(t)
	k := gen(t)
	pub := k.Public()
	srv.Authorize(t, pub+"\n")
	s, out := session(t, srv, srv.Key, "echo", "conectado", "a  b")
	pid := 0
	s.Started = func(p int) error { pid = p; return nil }
	code, err := s.Run(context.Background(), k)
	if err != nil || code != 0 || !strings.Contains(out.String(), "conectado a  b") || pid == 0 {
		t.Fatalf("código %d, erro %v, saída %s", code, err, out)
	}
	if k.Signer != nil {
		t.Error("a chave ficou na memória")
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("o ~/.ssh/config foi usado")
	}

	// The command that looks like an option stays a command.
	k = gen(t)
	srv.Authorize(t, k.Public()+"\n")
	s, _ = session(t, srv, srv.Key, "-oProxyCommand=touch "+mark)
	_, _ = s.Run(context.Background(), k)
	execs, _ := srv.Seen()
	if execs[len(execs)-1] != "-oProxyCommand=touch "+mark {
		t.Errorf("o servidor recebeu %q", execs)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("o comando virou opção do ssh")
	}

	// An open session gives back the code of the server.
	k = gen(t)
	srv.Authorize(t, k.Public()+"\n")
	s, out = session(t, srv, srv.Key)
	if code, err := s.Run(context.Background(), k); err != nil || code != 7 {
		t.Errorf("sessão aberta: %d %v %s", code, err, out)
	}

	_, before := srv.Seen()
	k = gen(t)
	srv.Authorize(t, k.Public()+"\n")
	s, _ = session(t, srv, gen(t).Signer.PublicKey(), "echo", "x")
	if code, err := s.Run(context.Background(), k); err != ErrNotSigned || code == 0 {
		t.Errorf("outra identificação: %d %v", code, err)
	}
	if _, after := srv.Seen(); after != before {
		t.Error("entrou num servidor com outra identificação")
	}
}

// T247: another process of the same account gets nothing, and the agent's
// address is gone after the login.
func TestT247OtherProcess(t *testing.T) {
	srv := sshtest.New(t)
	k := gen(t)
	srv.Authorize(t, k.Public()+"\n")
	a, err := StartAgent(k, srv.Key, srv.User)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Allow(os.Getpid() + 100000) // not the process that will ask
	s, _ := session(t, srv, srv.Key, "echo", "x")
	known := filepath.Join(t.TempDir(), "known")
	_ = os.WriteFile(known, []byte("envguard-"+s.ID+" "+PublicLine(srv.Key)+"\n"), 0o600)
	if out, err := exec.Command(s.SSH, s.sshArgs(a.Path(), known, s.Target.Addr, s.Target.Port)...).CombinedOutput(); err == nil {
		t.Fatalf("outro processo entrou: %s", out)
	}
	if a.Signed() {
		t.Fatal("assinou para outro processo")
	}
	a.Close()
	a.Close()
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(a.Path()); err == nil {
			t.Error("o endereço do agente ficou")
		}
	}
	// Interrupted before the login: the context ends the ssh and the agent.
	ctx, cancel := context.WithCancel(context.Background())
	k = gen(t)
	s, _ = session(t, srv, srv.Key)
	s.Started = func(int) error { cancel(); return nil }
	if _, err := s.Run(ctx, k); err == nil {
		t.Log("o login venceu a interrupção")
	}
	if k.Signer != nil {
		t.Error("a chave ficou na memória")
	}
}

// T249: the server's identity is read without a login and compared.
func TestT249Probe(t *testing.T) {
	ctx := context.Background()
	srv := sshtest.New(t)
	got, err := Probe(ctx, "127.0.0.1", srv.Port)
	if err != nil || !bytes.Equal(got.Marshal(), srv.Key.Marshal()) {
		t.Fatal(err)
	}
	if _, n := srv.Seen(); n != 0 {
		t.Error("a leitura entrou no servidor")
	}
	dir := t.TempDir()
	kh := func(k ssh.PublicKey) {
		line := "[127.0.0.1]:" + strconv.Itoa(srv.Port) + " " + PublicLine(k) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, st := CheckKnown(ctx, dir, "127.0.0.1", srv.Port, got); st != KnownNo {
		t.Error("sem known_hosts:", st)
	}
	kh(srv.Key)
	if _, st := CheckKnown(ctx, dir, "127.0.0.1", srv.Port, got); st != KnownSame {
		t.Error("igual:", st)
	}
	kh(gen(t).Signer.PublicKey())
	if _, st := CheckKnown(ctx, dir, "127.0.0.1", srv.Port, got); st != KnownOther {
		t.Error("diferente:", st)
	}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecs, _ := ssh.NewSignerFromKey(ec)
	kh(ecs.PublicKey())
	if _, st := CheckKnown(ctx, dir, "127.0.0.1", srv.Port, got); st != KnownOther {
		t.Error("outro tipo, que o servidor não tem:", st)
	}
	old := srv.Key
	srv.Rekey(t)
	if now, err := ProbeType(ctx, "127.0.0.1", srv.Port, old); err != nil || bytes.Equal(now.Marshal(), old.Marshal()) {
		t.Error("a mudança não apareceu", err)
	}
	if _, err := Login(ctx, nil, Target{Addr: "127.0.0.1", Port: srv.Port, User: srv.User, Host: old}, gen(t)); err == nil {
		t.Error("entrou com a identificação antiga")
	}
	if _, err := Probe(ctx, "127.0.0.1", 1); err == nil || !strings.Contains(err.Error(), "não respondeu") {
		t.Error(err)
	}
}

// T254 and T255: the new key is added once and nothing else changes; the old
// one leaves only by the login of the new one, only its line.
func TestT254InstallAndRemove(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("servidor com sh")
	}
	ctx := context.Background()
	srv := sshtest.New(t)
	old, neu, third := gen(t), gen(t), gen(t)
	base := "# trabalho " + blob(old.Signer.PublicKey()) + "\n\nfrom=\"10.0.0.0/8\" " + third.Public() + " rui\n" + old.Public() + " ana@note" // no newline at the end
	srv.Authorize(t, base)
	target := Target{Addr: "127.0.0.1", Port: srv.Port, User: srv.User, Host: srv.Key}
	c, err := Login(ctx, nil, target, old)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := Login(ctx, nil, target, neu); err != ErrLogin {
		t.Errorf("a nova antes de instalar: %v", err)
	}
	// Without the new key on the server, the old one does not leave.
	if _, err := RemoveKey(ctx, c, old.Signer.PublicKey(), neu.Signer.PublicKey()); err == nil {
		t.Error("tirou a antiga sem a nova")
	}
	if b, _ := os.ReadFile(srv.KeysFile()); string(b) != base {
		t.Fatalf("mudou: %s", b)
	}
	if already, err := InstallKey(ctx, c, "0123456789abcdef", neu.Signer.PublicKey()); err != nil || already {
		t.Fatal(already, err)
	}
	want := base + "\n" + neu.Public() + " envguard-01234567\n"
	if b, _ := os.ReadFile(srv.KeysFile()); string(b) != want {
		t.Fatalf("depois de instalar:\n%s", b)
	}
	if already, err := InstallKey(ctx, c, "0123456789abcdef", neu.Signer.PublicKey()); err != nil || !already {
		t.Fatal("repetiu a chave", err)
	}
	c2, err := Login(ctx, nil, target, neu)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if _, err := RemoveKey(ctx, c2, neu.Signer.PublicKey(), neu.Signer.PublicKey()); err == nil {
		t.Error("tirou a chave em uso")
	}
	if already, err := RemoveKey(ctx, c2, old.Signer.PublicKey(), neu.Signer.PublicKey()); err != nil || already {
		t.Fatal(already, err)
	}
	want = strings.Replace(want, old.Public()+" ana@note\n", "", 1)
	if b, _ := os.ReadFile(srv.KeysFile()); string(b) != want {
		t.Fatalf("depois de tirar:\n%s\nesperado:\n%s", b, want)
	}
	if info, _ := os.Stat(srv.KeysFile()); info.Mode().Perm() != 0o600 {
		t.Error("permissões", info.Mode())
	}
	if already, err := RemoveKey(ctx, c2, old.Signer.PublicKey(), neu.Signer.PublicKey()); err != nil || !already {
		t.Error(already, err)
	}
	execs, _ := srv.Seen()
	for _, e := range execs {
		if e != "sh" {
			t.Errorf("comando remoto %q", e)
		}
	}
	// An account without the file gets one.
	_ = os.RemoveAll(filepath.Dir(srv.KeysFile()))
	if already, err := InstallKey(ctx, c2, "0123456789abcdef", neu.Signer.PublicKey()); err != nil || already {
		t.Error("conta sem o arquivo", err)
	}
}
