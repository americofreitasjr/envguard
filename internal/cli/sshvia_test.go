package cli

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/sshkeys/sshtest"
	"golang.org/x/crypto/ssh/knownhosts"
)

// viaRig has bastion, the rig's server, and banco, behind it, each with its
// own key.
func viaRig(t *testing.T, o homepage.SSHOptions) (r *sshRig, banco *sshtest.Server, bastionID, bancoID string) {
	t.Helper()
	needSSH(t)
	r = newSSHRig(t)
	kb, kd := r.create("Chave bastion"), r.create("Chave banco")
	bastionID = r.server("bastion", kb)
	banco = sshtest.New(t)
	r.srv.Authorize(t, r.store().Keys[kb].Public+"\n")
	banco.Authorize(t, r.store().Keys[kd].Public+"\n")
	o.Via = bastionID
	f := homepage.SSHForm{Key: kd, Name: "banco", Addr: "127.0.0.1", User: banco.User, Port: banco.Port, Options: o}
	c, err := r.app.sshCheckServer(f)
	if err != nil || !c.Ask || c.HostKey != "" {
		t.Fatalf("atrás de outro, a identificação pede aprovação: %+v, %v", c, err)
	}
	if code := r.app.sshReadHost(c.SSHForm, &c); code != 0 || c.HostKey != sshkeys.PublicLine(banco.Key) {
		t.Fatalf("leitura: %d, %+v, %s", code, c, r.out)
	}
	if _, err := r.app.sshSaveServer(c.SSHForm); err != nil {
		t.Fatal(err)
	}
	bancoID, _ = r.store().FindServer("banco")
	return r, banco, bastionID, bancoID
}

func unusedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// T413 (doc 06 §63.3, §63.4): one approval, which shows the way, both keys
// and both identities, connects through the other server.
func TestT413SSHVia(t *testing.T) {
	r, banco, bastionID, bancoID := viaRig(t, homepage.SSHOptions{})
	read := r.reqs[0]
	if read.Op != "ssh-read" || len(read.SSH.Via) != 1 || read.SSH.Via[0].Server != "bastion" || read.SSH.HostKey != "" {
		t.Fatalf("pedido da leitura: %+v", read.SSH)
	}
	if _, n := banco.Seen(); n != 0 {
		t.Error("a leitura entrou no destino")
	}
	r.reqs = nil
	r.out.Reset()
	mustRun(t, r.app, 0, "ssh", "banco", "--", "echo", "pelo-caminho")
	if !strings.Contains(r.out.String(), "pelo-caminho") || !strings.Contains(r.out.String(), "conectando em banco, por bastion") || len(r.reqs) != 1 {
		t.Fatalf("%d pedidos: %s", len(r.reqs), r.out)
	}
	st := r.store()
	s := r.reqs[0].SSH
	if len(r.reqs[0].Files) != 2 || s.Way() != "bastion → banco" || s.Via[0].Key != "Chave bastion" || s.Via[0].HostKey != sshkeys.Fingerprint(st.Servers[bastionID].HostKey) ||
		s.Via[0].KeyFP != sshkeys.Fingerprint(st.Keys[st.Servers[bastionID].Key].Public) || s.HostKey != sshkeys.Fingerprint(st.Servers[bancoID].HostKey) {
		t.Fatalf("pedido: %+v", s)
	}
	r.out.Reset()
	if code := r.app.sshTest(bancoID, ""); code != 0 || !strings.Contains(r.out.String(), "Conectou em banco") {
		t.Fatalf("testar: %d %s", code, r.out)
	}
	// The saved identity, asked again through the other server.
	var c homepage.SSHCheck
	if code := r.app.sshReadHost(homepage.SSHForm{ID: bancoID}, &c); code != 0 || !c.Saved {
		t.Fatalf("conferir: %d %+v", code, c)
	}
	// Who is in the way does not leave the list, nor its key.
	if _, err := r.app.sshDropServer(bastionID); err == nil || !strings.Contains(err.Error(), "caminho para banco") {
		t.Errorf("remover o bastion: %v", err)
	}
	n := len(r.reqs)
	if r.app.sshDelete(st.Servers[bastionID].Key) == 0 || len(r.reqs) != n {
		t.Error("excluiu a chave de um servidor que é caminho")
	}
	// Going around in a circle is refused.
	f := homepage.SSHForm{ID: bastionID, Key: st.Servers[bastionID].Key, Name: "bastion", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port, Options: homepage.SSHOptions{Via: bancoID}}
	if _, err := r.app.sshCheckServer(f); err == nil || !strings.Contains(err.Error(), "duas vezes") {
		t.Errorf("volta: %v", err)
	}
	b, _ := os.ReadFile(r.app.auditPath())
	if !strings.Contains(string(b), `"via":["bastion"]`) {
		t.Error("a auditoria não diz o caminho")
	}
}

// T414 (doc 06 §63.6): what was changed outside stops before the approval;
// an identity that changed stops the first server before it, and the last
// one after it, without a login.
func TestT414SSHViaTampered(t *testing.T) {
	r, banco, bastionID, _ := viaRig(t, homepage.SSHOptions{Ports: []homepage.SSHPort{{Local: "5433", Dest: "10.0.0.8:5432"}}})
	file := filepath.Join(r.app.vaultDir(), sshkeys.File)
	good, _ := os.ReadFile(file)
	r.reqs = nil
	for name, c := range map[string][2]string{"caminho": {`"por": "` + bastionID + `"`, `"por": ""`}, "porta": {"10.0.0.8", "10.0.0.9"}, "bastion": {`"nome": "bastion"`, `"nome": "Bastion"`}} {
		bad := bytes.Replace(good, []byte(c[0]), []byte(c[1]), 1)
		if bytes.Equal(bad, good) {
			t.Fatalf("%s não está no arquivo:\n%s", name, good)
		}
		_ = os.WriteFile(file, bad, 0o644)
		r.out.Reset()
		mustRun(t, r.app, 1, "ssh", "banco", "--", "echo", "x")
		if len(r.reqs) != 0 || !strings.Contains(r.out.String(), "alterados fora do EnvGuard") {
			t.Errorf("%s: %d pedidos, %s", name, len(r.reqs), r.out)
		}
	}
	_ = os.WriteFile(file, good, 0o644)
	_, before := banco.Seen()
	banco.Rekey(t)
	r.out.Reset()
	mustRun(t, r.app, 1, "ssh", "banco", "--", "echo", "x")
	if _, n := banco.Seen(); n != before || !strings.Contains(r.out.String(), "identificação de banco mudou") {
		t.Errorf("destino trocado: %d entradas, %s", n-before, r.out)
	}
	r.srv.Rekey(t)
	n := len(r.reqs)
	r.out.Reset()
	mustRun(t, r.app, 1, "ssh", "banco", "--", "echo", "x")
	if len(r.reqs) != n || !strings.Contains(r.out.String(), "identificação de bastion mudou") {
		t.Errorf("bastion trocado: %d pedidos novos, %s", len(r.reqs)-n, r.out)
	}
}

// T415 (doc 06 §63.3): the ports open with a session, never with a command;
// one in use is left out, and with --tunel it stops before the approval.
func TestT415SSHPorts(t *testing.T) {
	needSSH(t)
	r := newSSHRig(t)
	key := r.create("Trabalho")
	r.srv.Authorize(t, r.store().Keys[key].Public+"\n")
	other := sshtest.New(t)
	other.Authorize(t, r.store().Keys[key].Public+"\n")
	c, err := r.app.sshCheckServer(homepage.SSHForm{Key: key, Name: "sem", Addr: "127.0.0.1", User: other.User, Port: other.Port})
	if err == nil {
		_, err = r.app.sshSaveServer(c.SSHForm)
	}
	if err != nil {
		t.Fatal(err)
	}
	free, busy := unusedPort(t), 0
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy = ln.Addr().(*net.TCPAddr).Port
	c, err = r.app.sshCheckServer(homepage.SSHForm{Key: key, Name: "banco", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port,
		Options: homepage.SSHOptions{Ports: []homepage.SSHPort{{Local: fmt.Sprint(free), Dest: "10.0.0.8:5432"}, {Local: fmt.Sprint(busy), Dest: "10.0.0.8:1"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.sshSaveServer(c.SSHForm); err != nil {
		t.Fatal(err)
	}
	mustRun(t, r.app, 0, "ssh", "banco", "--", "echo", "x")
	if s := r.reqs[0].SSH; s.Opens() {
		t.Errorf("um comando abriu portas: %+v", s)
	}
	r.out.Reset()
	mustRun(t, r.app, 7, "ssh", "banco")
	if s := r.reqs[1].SSH; len(s.Ports) != 1 || s.Ports[0].Local != free || s.Tunnel || !strings.Contains(r.out.String(), fmt.Sprintf("a porta %d já está em uso", busy)) {
		t.Errorf("sessão: %+v, %s", s, r.out)
	}
	for _, args := range [][]string{{"ssh", "--tunel", "banco"}, {"ssh", "banco", "--tunel"}, {"ssh", "--tunel", "sem"}} {
		r.out.Reset()
		mustRun(t, r.app, 1, args...)
		if len(r.reqs) != 2 || !strings.Contains(r.out.String(), "já está em uso") && !strings.Contains(r.out.String(), "não tem portas") {
			t.Errorf("%v: %d pedidos, %s", args, len(r.reqs), r.out)
		}
	}
	mustRun(t, r.app, 2, "ssh", "--tunel")
	mustRun(t, r.app, 2, "ssh", "--tunel", "banco", "--", "ls")
	_ = ln.Close()
	r.deny = true
	mustRun(t, r.app, 3, "ssh", "--tunel", "banco")
	if s := r.reqs[2].SSH; !s.Tunnel || len(s.Ports) != 2 || s.Command != "" {
		t.Errorf("pedido do túnel: %+v", s)
	}
	if !sshkeys.PortFree(free) {
		t.Error("negado, mas a porta abriu")
	}
}

// T416 (doc 06 §63.1): the suggestion says which server to record first and,
// once it is there, comes with the way chosen; what the computer already
// knows of the last one is not asked again.
func TestT416SSHSuggestVia(t *testing.T) {
	r := newSSHRig(t)
	key := r.create("Trabalho")
	cfg := fmt.Sprintf("Host bastion\n HostName 127.0.0.1\n Port %d\n User %s\nHost banco\n HostName 10.0.0.8\n User ana\n ProxyJump bastion\n LocalForward 5433 10.0.0.8:5432\nHost solto\n User ana\n ProxyJump ana@outro.exemplo:2222\n", r.srv.Port, r.srv.User)
	dir := filepath.Join(r.home, ".ssh")
	_ = os.WriteFile(filepath.Join(dir, "config"), []byte(cfg), 0o600)
	find := func(name string) (s homepage.SSHSuggestion) {
		for _, g := range r.app.sshView().Suggest {
			if g.Name == name {
				s = g
			}
		}
		return s
	}
	if g := find("banco"); g.NeedsJump != "bastion" || len(g.Options.Ports) != 1 || g.Options.Via != "" {
		t.Fatalf("antes: %+v", g)
	}
	if find("solto").NeedsJump != "outro.exemplo" || find("outro.exemplo").Port != 2222 {
		t.Errorf("caminho escrito por extenso: %+v, %+v", find("solto"), find("outro.exemplo"))
	}
	id := r.server("meu-bastion", key)
	g := find("banco")
	if g.NeedsJump != "" || g.Options.Via != id {
		t.Fatalf("depois: %+v", g)
	}
	_ = os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(knownhosts.Line([]string{"10.0.0.8"}, r.srv.Key)+"\n"), 0o600)
	c, err := r.app.sshCheckServer(homepage.SSHForm{Key: key, Name: "banco", Addr: g.Addr, User: g.User, Port: g.Port, Options: g.Options})
	if err != nil || c.Ask || !c.Known || len(r.reqs) != 0 {
		t.Fatalf("já conhecido: %+v, %v", c, err)
	}
	if _, err := r.app.sshSaveServer(c.SSHForm); err != nil {
		t.Fatal(err)
	}
}
