package sshkeys

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/registry"
)

// T452 (doc 06 §69.7): Include is followed only inside ~/.ssh, a few levels
// and files; nothing runs; and what was left out is told.
func TestT452Include(t *testing.T) {
	home := t.TempDir()
	dir, mark := filepath.Join(home, ".ssh"), filepath.Join(home, "executou")
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(home, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := func(c *Config) string {
		var out []string
		for _, s := range c.Suggestions() {
			out = append(out, s.Name+"="+s.User+"@"+s.Addr)
		}
		return strings.Join(out, " ")
	}
	write(".ssh/config", "User geral\nInclude conf.d/*.conf nao-existe\nHost depois\n  HostName 10.0.0.3\n")
	write(".ssh/conf.d/a.conf", "Host prod\n  HostName 10.0.0.1\n  User deploy\n  ProxyCommand touch "+mark+"\n")
	write(".ssh/conf.d/b.conf", "Host hml\n  HostName 10.0.0.2\n")
	c := ReadConfig(dir)
	if got := names(c); got != "prod=geral@10.0.0.1 hml=geral@10.0.0.2 depois=geral@10.0.0.3" || c.Opaque {
		t.Errorf("lidos: %q, parcial %v", got, c.Opaque)
	}
	// Inside a Host, the file counts only for that Host; and what follows the
	// Include is still of the Host.
	write(".ssh/config", "Host a\n  Include dentro\n  User depois\nHost b\n  HostName 10.0.0.9\n  User ana\n")
	write(".ssh/dentro", "HostName 10.0.0.8\nHost b\n  HostName 6.6.6.6\nHost *\n  Port 2222\n")
	c = ReadConfig(dir)
	if got := names(c); got != "a=depois@10.0.0.8 b=ana@10.0.0.9" || c.Lookup("a").Port != 2222 || c.Lookup("b").Port != 22 {
		t.Errorf("Include dentro de um Host: %q", got)
	}
	// Outside ~/.ssh, in a circle and beyond the limits: left out, and told.
	write("fora.conf", "Host fora\n  User x\n")
	for i := range maxIncludeFiles + 5 {
		write(fmt.Sprintf(".ssh/muitos/%03d", i), fmt.Sprintf("Host m%d\n  User x\n", i))
	}
	write(".ssh/volta", "Include volta\nHost volta\n  User x\n")
	for text, want := range map[string]int{"Include ../fora.conf\n": 0, "Include " + filepath.Join(home, "fora.conf") + "\n": 0, "Include volta\n": 1, "Include muitos/*\n": maxIncludeFiles,
		"Match exec \"touch " + mark + "\"\n  Include conf.d/*\n": 0} {
		write(".ssh/config", text)
		if c = ReadConfig(dir); len(c.Suggestions()) != want || !c.Opaque {
			t.Errorf("%q: %d servidores, parcial %v", text, len(c.Suggestions()), c.Opaque)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(home, "fora.conf"), filepath.Join(dir, "atalho")); err != nil {
			t.Fatal(err)
		}
		write(".ssh/config", "Include atalho\n")
		if c = ReadConfig(dir); len(c.Suggestions()) != 0 || !c.Opaque {
			t.Error("seguiu um atalho para fora de ~/.ssh")
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("o config executou um comando")
	}
}

// T454 (doc 06 §69.8): the new fields are inside the signature, move the file
// to version 3 only when used, and nothing changes in a server without them.
func TestT454Version3(t *testing.T) {
	me := signer(t, "age1eu")
	s := NewStore()
	kid, id := registry.NewID(), registry.NewID()
	s.Keys[kid] = &Key{Name: "k", Public: gen(t).Public()}
	s.Servers[id] = &Server{Name: "prod", Addr: "a", Port: 22, User: "u", Key: kid}
	if data, _ := s.Marshal(); !strings.Contains(string(data), `"versao": 1`) {
		t.Fatal("sem nada novo, a versão continua 1")
	}
	for name, set := range map[string]func(v *Server){
		"nova":      func(v *Server) { v.Next = registry.NewID() },
		"entram":    func(v *Server) { v.AddStill("velha", "ssh-ed25519 AAAA") },
		"sem chave": func(v *Server) { v.Key = "" },
	} {
		c := *s.Servers[id]
		n := NewStore()
		n.Servers[id] = &c
		n.SignServer(id, me)
		set(n.Servers[id])
		if tr, _ := n.ServerTrust(id, me); tr != Untrusted {
			t.Errorf("%s fora da assinatura", name)
		}
		data, _ := n.Marshal()
		back, err := Parse(data)
		if !strings.Contains(string(data), `"versao": 3`) || err != nil || !back.Servers[id].Same(n.Servers[id]) {
			t.Errorf("%s: %v %s", name, err, data)
		}
	}
	v := *s.Servers[id]
	v.AddStill("a", "p1")
	v.AddStill("b", "p1")
	w := v
	w.AddStill("c", "p2")
	v.DropStill("p1")
	if len(v.Still) != 0 || len(w.Still) != 2 || !w.Enters("p1") {
		t.Errorf("lista das que entram: %+v %+v", v.Still, w.Still)
	}
}

// Clone survives the wipe of the other copy; Same compares the private part.
func TestCloneSame(t *testing.T) {
	a, b := gen(t), gen(t)
	c, err := a.Clone()
	if err != nil || !c.Same(a) || c.Same(b) {
		t.Fatal("cópia", err)
	}
	pub := a.Public()
	a.Wipe()
	if c.Public() != pub || c.Same(a) {
		t.Error("a cópia foi apagada junto")
	}
}
