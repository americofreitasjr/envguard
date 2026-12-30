package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/sshkeys/sshtest"
	"golang.org/x/crypto/ssh"
)

// Doc 06 §69 (issue #60): a key goes to several servers with one approval.

func carryRig(t *testing.T) *sshRig {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("o servidor de teste usa sh")
	}
	return newSSHRig(t)
}

func (r *sshRig) config(text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.home, ".ssh", "config"), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// add records srv as name, entered by the key.
func (r *sshRig) add(srv *sshtest.Server, name, key string) string {
	r.t.Helper()
	old := r.srv
	r.srv = srv
	defer func() { r.srv = old }()
	return r.server(name, key)
}

func host(name string, srv *sshtest.Server, more string) string {
	return fmt.Sprintf("Host %s\n HostName 127.0.0.1\n Port %d\n User %s\n%s", name, srv.Port, srv.User, more)
}

// plan is the first step, with the identities compared by the person.
func (r *sshRig) plan(key string, picks ...string) homepage.SSHCarry {
	r.t.Helper()
	c := homepage.SSHCarry{Key: key}
	view := r.app.sshView()
	for _, p := range picks {
		pick, entry, _ := strings.Cut(p, " ")
		if v := view.Server(strings.TrimPrefix(pick, "id:")); entry == "" && v != nil {
			entry = v.Entry
		}
		c.Items = append(c.Items, homepage.SSHCarryItem{Pick: pick, Entry: entry})
	}
	c, err := r.app.sshPlanCarry(c)
	if err != nil {
		r.t.Fatal(err)
	}
	for i := range c.Items {
		c.Items[i].Checked = true
	}
	return c
}

func (r *sshRig) carry(c homepage.SSHCarry) homepage.SSHOutcome {
	r.t.Helper()
	var out homepage.SSHOutcome
	if r.app.sshCarry(c, nil, &out) != 0 {
		r.t.Fatal(r.out.String())
	}
	return out
}

func (r *sshRig) keysOf(s *sshtest.Server) string {
	b, _ := os.ReadFile(s.KeysFile())
	return string(b)
}

func fps(v homepage.SSHServer, names ...string) (out []homepage.SSHDrop) {
	for _, e := range v.Enter {
		for _, n := range names {
			if e.Name == n {
				out = append(out, homepage.SSHDrop{ID: v.ID, FP: e.Fingerprint})
			}
		}
	}
	return out
}

// T442, T444: the author's case. A new key goes, with one approval, to a
// server of EnvGuard and to one of ~/.ssh/config, without typing an address
// nor choosing the key of today; one that fails does not stop the others.
func TestT442CarryKey(t *testing.T) {
	r := carryRig(t)
	const foreign = "# linha de outra pessoa\n"
	oldKey := r.create("Antiga")
	hml, stuck := sshtest.New(t), sshtest.New(t)
	file := r.fileKey("id_hml")
	r.srv.Authorize(t, foreign+r.store().Keys[oldKey].Public+"\n")
	hml.Authorize(t, file+"\n")
	prod := r.server("prod", oldKey)
	parado := r.add(stuck, "parado", oldKey) // it accepts nobody
	if r.app.sshTest(prod, "") != 0 {
		t.Fatal(r.out)
	}
	r.config(host("homologacao", hml, " IdentityFile ~/.ssh/id_hml\n") + "Host github.com\n User git\n")
	key := r.create("Nova")
	r.reqs = nil

	c := homepage.SSHCarry{Key: key}
	for _, p := range []string{"id:" + prod, "id:" + parado, "config:homologacao"} {
		it := homepage.SSHCarryItem{Pick: p}
		if v := r.app.sshView().Server(strings.TrimPrefix(p, "id:")); v != nil {
			it.Entry = v.Entry
		}
		c.Items = append(c.Items, it)
	}
	if c.Items[0].Entry != "cofre:"+oldKey {
		t.Fatalf("a chave de hoje não veio escolhida: %q", c.Items[0].Entry)
	}
	// What is not known is asked, by name.
	if _, err := r.app.sshPlanCarry(c); err == nil || !strings.Contains(err.Error(), "parado") {
		t.Fatalf("sem a chave de hoje: %v", err)
	}
	c.Items[1].Entry = "cofre:" + oldKey
	c, err := r.app.sshPlanCarry(c)
	if err != nil {
		t.Fatal(err)
	}
	h := c.Items[2]
	if !c.Items[0].Known || h.Known || h.EntryName != "id_hml" || h.Fingerprint != sshkeys.Fingerprint(sshkeys.PublicLine(hml.Key)) || !h.New {
		t.Fatalf("plano: %+v", c.Items)
	}
	var out homepage.SSHOutcome
	if r.app.sshCarry(c, nil, &out) == 0 || len(r.reqs) != 0 {
		t.Fatal("pediu aprovação sem o Conferi")
	}
	c.Items[2].Checked = true
	r.deny = true
	if r.app.sshCarry(c, nil, &out) == 0 || strings.Contains(r.keysOf(hml), r.store().Keys[key].Public) || len(r.store().Servers) != 2 {
		t.Fatal("negado, mas algo mudou")
	}
	r.deny, r.reqs = false, nil
	out = r.carry(c)
	if len(r.reqs) != 1 || r.reqs[0].Op != "ssh-install" {
		t.Fatalf("pedidos: %d", len(r.reqs))
	}
	for i, want := range []struct{ name, key string }{{"prod", "Antiga"}, {"parado", "Antiga"}, {"homologacao", "id_hml"}} {
		if g := r.reqs[0].SSH.Targets[i]; g.Server != want.name || g.Key != want.key || g.HostKey == "" || g.KeyFP == "" || g.Port == 0 {
			t.Errorf("pedido: %+v", g)
		}
	}
	if !out.Results[0].OK || out.Results[1].OK || !out.Results[2].OK || !strings.Contains(out.Results[1].Text, "não aceitou a chave Antiga") {
		t.Fatalf("resultado: %+v", out.Results)
	}
	pub := r.store().Keys[key].Public
	if k := r.keysOf(r.srv); !strings.HasPrefix(k, foreign) || !strings.Contains(k, pub+" "+sshkeys.Mark(key)) || !strings.Contains(k, r.store().Keys[oldKey].Public) {
		t.Errorf("authorized_keys de prod: %s", k)
	}
	view := r.app.sshView()
	id, _ := r.store().FindServer("homologacao")
	if v := findServer(view, id); v.State != homepage.SSHReady || v.Key != key || len(v.Others()) != 1 || v.Others()[0].Name != "id_hml" {
		t.Errorf("homologacao: %+v", v)
	}
	if v := findServer(view, prod); v.State != homepage.SSHReady || v.Key != key {
		t.Errorf("prod: %+v", v)
	}
	if v := findServer(view, parado); v.State != homepage.SSHStopped || v.Key != oldKey || v.NewID != key || v.Installed {
		t.Errorf("parado: %+v", v)
	}
	if len(out.Files) != 1 || out.Files[0].Name != "id_hml" || out.Files[0].InVault != "" {
		t.Errorf("o arquivo antigo não foi oferecido: %+v", out.Files)
	}
	if strings.Contains(r.out.String(), "PRIVATE") {
		t.Error("chave na saída")
	}
	// Again, only with the one that failed.
	_, before := hml.Seen()
	stuck.Authorize(t, r.store().Keys[oldKey].Public+"\n")
	if out = r.carry(r.plan(key, "id:"+parado+" cofre:"+oldKey)); len(out.Results) != 1 || !out.Results[0].OK {
		t.Fatalf("tentar de novo: %+v", out)
	}
	if _, n := hml.Seen(); n != before {
		t.Error("tentar de novo mexeu no que já estava pronto")
	}
	events, _ := audit.ReadAll(r.app.auditPath())
	n := 0
	for _, ev := range events {
		if ev.Fields["action"] == "ssh_not_installed" && ev.Fields["server"] == "parado" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("eventos do que falhou: %d", n)
	}
}

// T445: what changes after the approval stops that server, and only it.
func TestT445CarryChanged(t *testing.T) {
	r := carryRig(t)
	oldKey := r.create("Antiga")
	pub := r.store().Keys[oldKey].Public + "\n"
	a, b, d := sshtest.New(t), sshtest.New(t), sshtest.New(t)
	r.srv.Authorize(t, pub)
	a.Authorize(t, pub)
	b.Authorize(t, pub)
	d.Authorize(t, r.fileKey("id_d")+"\n")
	ok, moved, rekey, file := r.server("ok", oldKey), r.add(a, "mudou", oldKey), r.add(b, "trocou", oldKey), r.add(d, "arquivo", oldKey)
	key := r.create("Nova")
	c := r.plan(key, "id:"+ok+" cofre:"+oldKey, "id:"+moved+" cofre:"+oldKey, "id:"+rekey+" cofre:"+oldKey, "id:"+file+" arquivo:id_d")
	r.during = func() {
		err := r.app.sshUpdate(mustDevice(t, r.app), "teste", nil, func(st *sshkeys.Store, me registry.Signer) error {
			st.Servers[moved].User = "root"
			st.SignServer(moved, me)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		b.Rekey(t)
		r.fileKey("id_d")
	}
	out := r.carry(c)
	for i, want := range []string{"Pronto", "mudaram depois da aprovação", "identificação", "mudou depois da aprovação"} {
		if g := out.Results[i]; g.OK != (i == 0) || !strings.Contains(g.Text, want) {
			t.Errorf("%s: %+v", want, g)
		}
	}
	for _, s := range []*sshtest.Server{a, b, d} {
		if strings.Contains(r.keysOf(s), r.store().Keys[key].Public) {
			t.Error("instalou num servidor que mudou")
		}
	}
	if v := r.store().Servers[moved]; v.Next != "" || v.Key != oldKey {
		t.Errorf("o servidor que mudou foi tocado: %+v", v)
	}
	// The key itself replaced: nothing goes.
	r.during = func() {
		p, _ := sshkeys.Generate()
		data, _ := p.Seal([]string{mustDevice(t, r.app).Recipient()})
		_ = os.WriteFile(filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(oldKey))), data, 0o644)
	}
	b.Authorize(t, pub)
	third := r.create("Terceira")
	if out := r.carry(r.plan(third, "id:"+file+" cofre:"+oldKey)); out.Results[0].OK || !strings.Contains(out.Results[0].Text, "mudou depois da aprovação") {
		t.Errorf("chave trocada no cofre: %+v", out.Results)
	}
}

// T446, T449: the server's key changes only after a test that worked. A
// change that stopped warns on the terminal, and ends by hand or is
// cancelled.
func TestT446StoppedChange(t *testing.T) {
	needSSH(t)
	r := carryRig(t)
	oldKey := r.create("Antiga")
	old := r.store().Keys[oldKey].Public + "\n"
	r.srv.Authorize(t, old)
	id := r.server("prod", oldKey)
	if r.app.sshTest(id, "") != 0 {
		t.Fatal(r.out)
	}
	key := r.create("Nova")
	pub := r.store().Keys[key].Public
	edit := func(k string) {
		t.Helper()
		if _, err := r.app.sshSaveServer(homepage.SSHForm{ID: id, Key: k, Name: "prod", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port, HostKey: r.store().Servers[id].HostKey}); err != nil {
			t.Fatal(err)
		}
	}
	edit(key) // the field Chave of Editar
	if v := findServer(r.app.sshView(), id); v.State != homepage.SSHStopped || v.Key != oldKey || v.NewID != key {
		t.Fatalf("editar a chave: %+v", v)
	}
	r.out.Reset()
	mustRun(t, r.app, 0, "ssh", "prod", "--", "echo", "oi")
	if !strings.Contains(r.out.String(), "entrando com Antiga; a troca para Nova não terminou") {
		t.Errorf("sem o aviso no terminal: %s", r.out)
	}
	if r.app.sshTest(id, key) == 0 || r.store().Servers[id].Key != oldKey {
		t.Fatal("trocou sem entrar")
	}
	// The old one is not taken off while the new one did not enter.
	var out homepage.SSHOutcome
	if v := findServer(r.app.sshView(), id); v.Enter[0].Can || r.app.sshRemoveKeys(fps(v, "Antiga"), &out) == 0 {
		t.Fatal("tirou a única chave que entra")
	}
	msg, err := r.app.sshCancelChange(id)
	if v := r.store().Servers[id]; err != nil || v.Next != "" || v.Key != oldKey || !strings.Contains(msg, "continua com a chave Antiga") {
		t.Fatalf("cancelar: %q %v %+v", msg, err, v)
	}
	if _, err := r.app.sshCancelChange(id); err == nil {
		t.Error("cancelou duas vezes")
	}
	// Put there by hand: the test ends the change.
	edit(key)
	r.srv.Authorize(t, old+pub+"\n")
	if r.app.sshTest(id, key) != 0 {
		t.Fatal(r.out)
	}
	if v := findServer(r.app.sshView(), id); v.State != homepage.SSHReady || v.Key != key || len(v.Others()) != 1 || v.Others()[0].Name != "Antiga" {
		t.Errorf("já incluí: %+v", v)
	}
	// Already refused: the terminal stops before the approval.
	r.srv.Authorize(t, old)
	if r.app.sshTest(id, "") == 0 {
		t.Fatal("conectou sem a chave")
	}
	n := len(r.reqs)
	r.out.Reset()
	mustRun(t, r.app, 1, "ssh", "prod", "--", "echo", "oi")
	if len(r.reqs) != n || !strings.Contains(r.out.String(), "use Instalar") {
		t.Errorf("falta instalar: %s", r.out)
	}
}

// T447, T450: two changes in a row keep both old keys in the list until they
// are taken off, each with an approval; the last way in never goes.
func TestT447TwoChanges(t *testing.T) {
	r := carryRig(t)
	first := r.create("Primeira")
	r.srv.Authorize(t, "# fica\n"+r.store().Keys[first].Public+"\n")
	id := r.server("prod", first)
	if r.app.sshTest(id, "") != 0 {
		t.Fatal(r.out)
	}
	second, third := r.create("Segunda"), r.create("Terceira")
	for _, k := range []string{second, third} {
		if out := r.carry(r.plan(k, "id:"+id)); !out.Results[0].OK {
			t.Fatalf("%+v", out)
		}
	}
	v := findServer(r.app.sshView(), id)
	if v.Key != third || len(v.Others()) != 2 {
		t.Fatalf("as antigas: %+v", v.Enter)
	}
	var out homepage.SSHOutcome
	r.deny = true
	if r.app.sshRemoveKeys(fps(v, "Primeira"), &out) == 0 || len(r.store().Servers[id].Still) != 2 {
		t.Fatal("tirou sem aprovação")
	}
	r.deny = false
	if r.app.sshRemoveKeys(fps(v, "Primeira", "Segunda", "Terceira"), &out) == 0 {
		t.Fatal("tirou todas as formas de entrar")
	}
	if r.app.sshRemoveKeys(fps(v, "Primeira", "Terceira"), &out) != 0 || !out.Results[0].OK {
		t.Fatalf("tirar duas: %+v %s", out, r.out)
	}
	if g := r.reqs[len(r.reqs)-1]; g.Op != "ssh-remove-old" || len(g.SSH.Targets[0].Drops) != 2 || g.SSH.Targets[0].Key != "Segunda" {
		t.Errorf("pedido: %+v", g.SSH)
	}
	st := r.store()
	k := r.keysOf(r.srv)
	if s := st.Servers[id]; s.Key != second || len(s.Still) != 0 {
		t.Errorf("depois de tirar a própria, volta à outra: %+v", s)
	}
	if !strings.HasPrefix(k, "# fica\n") || !strings.Contains(k, st.Keys[second].Public) || strings.Contains(k, st.Keys[first].Public) || strings.Contains(k, st.Keys[third].Public) {
		t.Errorf("authorized_keys: %s", k)
	}
}

// T448: deleting a key deletes no server: it goes back to another key that
// already entered.
func TestT448DeleteKeepsServers(t *testing.T) {
	r := carryRig(t)
	first := r.create("Primeira")
	r.srv.Authorize(t, r.store().Keys[first].Public+"\n")
	id := r.server("prod", first)
	if r.app.sshTest(id, "") != 0 {
		t.Fatal(r.out)
	}
	second := r.create("Segunda")
	r.carry(r.plan(second, "id:"+id))
	if r.app.sshDelete(second) != 0 {
		t.Fatal(r.out)
	}
	if s := r.reqs[len(r.reqs)-1].SSH; len(s.Servers) != 0 || strings.Join(s.Back, ",") != "prod" {
		t.Errorf("pedido: %+v", s)
	}
	v := findServer(r.app.sshView(), id)
	if v.State != homepage.SSHReady || v.Key != first || len(v.Others()) != 1 || v.Others()[0].Name != "Segunda" {
		t.Errorf("prod: %+v", v)
	}
	// In the middle of a change, deleting the new key only cancels it.
	third := r.create("Terceira")
	if _, err := r.app.sshSaveServer(homepage.SSHForm{ID: id, Key: third, Name: "prod", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port, HostKey: r.store().Servers[id].HostKey}); err != nil {
		t.Fatal(err)
	}
	if r.app.sshDelete(third) != 0 || r.store().Servers[id].Next != "" || r.store().Servers[id].Key != first {
		t.Errorf("excluir a chave nova: %+v", r.store().Servers[id])
	}
}

// T453: behind another server, a known identity is not asked and the unknown
// ones take one approval for all; the server in the way comes along, first.
func TestT453CarryVia(t *testing.T) {
	r := carryRig(t)
	pub := r.fileKey("id_ed25519") + "\n"
	banco, fila := sshtest.New(t), sshtest.New(t)
	for _, s := range []*sshtest.Server{r.srv, banco, fila} {
		s.Authorize(t, pub)
	}
	r.config(host("bastion", r.srv, "") + host("banco", banco, " ProxyJump bastion\n") + host("fila", fila, " ProxyJump bastion\n"))
	key := r.create("Nova")
	c := r.plan(key, "config:banco", "config:fila")
	if len(c.Items) != 3 || c.Items[0].Name != "bastion" || c.Items[0].For != "banco" || !c.Asks() || c.Items[1].Options.Via != c.Items[0].ID {
		t.Fatalf("plano: %+v", c.Items)
	}
	var out homepage.SSHOutcome
	if r.app.sshCarry(c, nil, &out) == 0 {
		t.Fatal("instalou sem ler a identificação")
	}
	c.Items[0].Checked = false
	if r.app.sshReadHosts(&c, nil) == 0 || len(r.reqs) != 0 {
		t.Fatal("entrou no intermediário sem o Conferi")
	}
	c.Items[0].Checked = true
	if r.app.sshReadHosts(&c, nil) != 0 || len(r.reqs) != 1 || r.reqs[0].Op != "ssh-read" || len(r.reqs[0].SSH.Targets) != 2 {
		t.Fatalf("leitura: %d pedidos, %s", len(r.reqs), r.out)
	}
	if c.Asks() || c.Items[1].HostKey != sshkeys.PublicLine(banco.Key) || c.Items[2].HostKey != sshkeys.PublicLine(fila.Key) {
		t.Fatalf("identificações: %+v", c.Items)
	}
	out = r.carry(c)
	for _, g := range out.Results {
		if !g.OK {
			t.Errorf("%+v", g)
		}
	}
	if len(r.reqs) != 2 || r.reqs[1].SSH.Targets[1].Way() != "bastion → banco" {
		t.Errorf("pedido: %+v", r.reqs[len(r.reqs)-1].SSH)
	}
	// Now all are in the vault, by the new key: nothing to read.
	other := r.create("Outra")
	id, _ := r.store().FindServer("banco")
	if c = r.plan(other, "id:"+id); c.Asks() || !c.Items[0].Known {
		t.Errorf("conhecido: %+v", c.Items)
	}
	if out = r.carry(c); !out.Results[0].OK {
		t.Errorf("%+v", out)
	}
}

// T452, T455: a git service takes no key by here, the same server twice leads
// to the one that is there, and the key of the vault is preferred.
func TestT455CarrySame(t *testing.T) {
	r := carryRig(t)
	pub := r.fileKey("id_ed25519")
	r.srv.Authorize(t, pub+"\n")
	r.config("Match user ana\n User root\n" + host("Producao", r.srv, "") + "Host github.com\n User git\n")
	if _, _, err := r.app.sshBring("id_ed25519", "", "Minha"); err != nil {
		t.Fatal(err)
	}
	key := r.store().KeyIDs()[0]
	id := r.server("prod", key)
	view := r.app.sshView()
	for _, g := range view.Suggest {
		if g.Name == "Producao" && (g.InVault != id || g.Entry != "cofre:"+key) || g.Name == "github.com" && !g.Git {
			t.Errorf("%+v", g)
		}
	}
	if !view.Partial {
		t.Error("não disse que parte do config ficou de fora")
	}
	c, err := r.app.sshCheckServer(homepage.SSHForm{Key: key, Name: "outro", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port})
	if err != nil || c.DupID != id || c.DupName != "prod" {
		t.Errorf("repetido: %+v %v", c, err)
	}
	if _, err := r.app.sshSaveServer(homepage.SSHForm{Key: key, Name: "outro", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port, HostKey: sshkeys.PublicLine(r.srv.Key)}); err == nil {
		t.Error("gravou o mesmo servidor duas vezes")
	}
	nova := r.create("Nova")
	p := r.plan(nova, "config:Producao cofre:"+key)
	if len(p.Items) != 1 || p.Items[0].ID != id || p.Items[0].New {
		t.Fatalf("não usou o que já existe: %+v", p.Items)
	}
	if _, err := r.app.sshPlanCarry(homepage.SSHCarry{Key: nova, Items: []homepage.SSHCarryItem{{Pick: "config:github.com"}}}); err == nil {
		t.Error("um serviço de git foi aceito")
	}
	// The name of another server is asked again.
	hml := sshtest.New(t)
	r.config(host("prod", hml, ""))
	if p = r.plan(nova, "config:prod cofre:"+key); !p.Items[0].NameTaken {
		t.Error("nome repetido passou")
	}
	var out homepage.SSHOutcome
	if r.app.sshCarry(p, nil, &out) == 0 {
		t.Error("gravou dois servidores com o mesmo nome")
	}
}

// T454: what only the audit knew goes to the server at the next change.
func TestT454MigrateFromAudit(t *testing.T) {
	r := carryRig(t)
	first, second := r.create("Primeira"), r.create("Segunda")
	id := r.server("prod", first)
	st := r.store()
	if st.Version >= 3 {
		t.Fatalf("versão %d sem precisar", st.Version)
	}
	gone := r.fileKey("id_velha")
	for _, f := range []map[string]any{
		{"server_id": id, "key_id": first, "ssh_key": "Primeira", "old_key": "id_velha", "old_public": gone},
		{"server_id": id, "key_id": second, "ssh_key": "Segunda", "old_key": "Primeira", "old_public": st.Keys[first].Public},
	} {
		if err := r.app.sshAudit("", "ssh_installed", f); err != nil {
			t.Fatal(err)
		}
	}
	v := findServer(r.app.sshView(), id)
	if v.State != homepage.SSHStopped || v.NewID != second || !v.Installed || len(v.Others()) != 1 || v.Others()[0].Name != "id_velha" {
		t.Fatalf("a troca da auditoria: %+v", v)
	}
	if _, err := r.app.sshCancelChange(id); err != nil {
		t.Fatal(err)
	}
	if st = r.store(); st.Version != 3 || st.Servers[id].Next != "" || !st.Servers[id].Enters(gone) || !st.Servers[id].Enters(st.Keys[second].Public) {
		t.Errorf("gravado: %d %+v", st.Version, st.Servers[id])
	}
}

// A password opens the file once, and never shows.
func TestCarryPassword(t *testing.T) {
	r := carryRig(t)
	const pass = "CANARIO-senha-da-chave"
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(pass))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.home, ".ssh", "id_cliente"), pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(priv)
	r.srv.Authorize(t, sshkeys.PublicLine(signer.PublicKey())+"\n")
	r.config(host("prod", r.srv, " IdentityFile ~/.ssh/id_cliente\n"))
	c := r.plan(r.create("Nova"), "config:prod")
	if len(c.Files()) != 1 || !c.Items[0].Pass {
		t.Fatalf("não pediu a senha: %+v", c.Items)
	}
	var out homepage.SSHOutcome
	if r.app.sshCarry(c, map[string]string{"arquivo:id_cliente": "errada"}, &out) == 0 || len(r.reqs) != 0 {
		t.Fatal("pediu aprovação com a senha errada")
	}
	if r.app.sshCarry(c, map[string]string{"arquivo:id_cliente": pass}, &out) != 0 || !out.Results[0].OK {
		t.Fatalf("%+v %s", out, r.out)
	}
	b, _ := os.ReadFile(r.app.auditPath())
	j, _ := os.ReadFile(filepath.Join(r.app.vaultDir(), sshkeys.File))
	if bytes.Contains(b, []byte(pass)) || bytes.Contains(j, []byte(pass)) || strings.Contains(r.out.String(), pass) {
		t.Error("a senha apareceu")
	}
}

// §69.5 and §69.6: renaming a key, and the list of the terminal.
func TestRenameAndList(t *testing.T) {
	r := carryRig(t)
	key := r.create("Trabalho")
	r.create("Pessoal")
	r.server("prod", key)
	if _, err := r.app.sshRename(key, "pessoal"); err == nil {
		t.Error("duas chaves com o mesmo nome")
	}
	if _, err := r.app.sshRename(key, "Empresa"); err != nil || r.store().Keys[key].Name != "Empresa" {
		t.Fatalf("renomear: %v", err)
	}
	if v := r.app.sshView(); v.Keys[0].Bad || v.Keys[1].Bad {
		t.Error("renomear estragou a assinatura")
	}
	r.out.Reset()
	mustRun(t, r.app, 0, "ssh")
	if out := r.out.String(); !strings.Contains(out, "prod") || strings.Contains(out, "Outros:") {
		t.Error(out)
	}
	// In the folder of a project, the servers of its keys come first.
	other := sshtest.New(t)
	pessoal := ""
	for id, k := range r.store().Keys {
		if k.Name == "Pessoal" {
			pessoal = id
		}
	}
	r.add(other, "zeta", pessoal)
	dir := t.TempDir()
	id, err := r.app.newProject("Loja", dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.projectKeys(id, []string{pessoal}, ""); err != nil {
		t.Fatal(err)
	}
	old := r.app.Getwd
	defer func() { r.app.Getwd = old }()
	r.app.Getwd = func() (string, error) { return dir, nil }
	r.out.Reset()
	mustRun(t, r.app, 0, "ssh")
	out := r.out.String()
	of, zeta, others, prod := strings.Index(out, "Servidores de Loja"), strings.Index(out, "zeta"), strings.Index(out, "Outros:"), strings.Index(out, "prod")
	if of < 0 || zeta < of || others < zeta || prod < others {
		t.Errorf("ordem da lista:\n%s", out)
	}
}
