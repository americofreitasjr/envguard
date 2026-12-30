package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/sshkeys/sshtest"
	"golang.org/x/crypto/ssh"
)

// sshRig is a computer with a vault, an empty ~/.ssh, a test server and an
// approval that answers what the test says.
type sshRig struct {
	t    *testing.T
	app  *App
	out  *bytes.Buffer
	srv  *sshtest.Server
	home string
	reqs []*request.Request
	deny bool
	// during runs while the approval is open.
	during func()
}

func newSSHRig(t *testing.T) *sshRig {
	t.Helper()
	r := &sshRig{t: t, home: t.TempDir()}
	tmp := t.TempDir()
	chdirTemp(t, tmp)
	r.app, r.out, _ = newTestApp(t, tmp)
	mustRun(t, r.app, 0, "setup", "--client-id", "test-client", "--client-secret", "secret", "--email", "dev@example.com")
	t.Setenv("HOME", r.home)
	t.Setenv("USERPROFILE", r.home)
	if err := os.MkdirAll(filepath.Join(r.home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, req *request.Request) (*release.Grant, error) {
			r.reqs = append(r.reqs, req)
			if r.during != nil {
				r.during()
			}
			if r.deny {
				return nil, &release.DenyError{Reason: "negado pelo usuário"}
			}
			return &release.Grant{Email: "dev@example.com"}, nil
		}}
	}
	r.srv = sshtest.New(t)
	return r
}

func (r *sshRig) store() *sshkeys.Store {
	r.t.Helper()
	st, err := sshkeys.Load(r.app.vaultDir())
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

// create makes a key and returns its id.
func (r *sshRig) create(name string) string {
	r.t.Helper()
	p, err := sshkeys.Generate()
	if err != nil {
		r.t.Fatal(err)
	}
	id, err := r.app.sshAddKey(p, name, false)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// server records the test server with the key, as the two screens do.
func (r *sshRig) server(name, key string) string {
	r.t.Helper()
	c, err := r.app.sshCheckServer(homepage.SSHForm{Key: key, Name: name, Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port})
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.app.sshSaveServer(c.SSHForm); err != nil {
		r.t.Fatal(err)
	}
	id, err := r.store().FindServer(name)
	if err != nil || id == "" {
		r.t.Fatalf("servidor não salvo: %v", err)
	}
	return id
}

// fileKey writes an old key, made for the test, in ~/.ssh and returns its
// public line.
func (r *sshRig) fileKey(name string) string {
	r.t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		r.t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.home, ".ssh", name), pem.EncodeToMemory(block), 0o600); err != nil {
		r.t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(priv)
	pub := sshkeys.PublicLine(signer.PublicKey())
	if err := os.WriteFile(filepath.Join(r.home, ".ssh", name+".pub"), []byte(pub+"\n"), 0o644); err != nil {
		r.t.Fatal(err)
	}
	return pub
}

func needSSH(t *testing.T) {
	t.Helper()
	if _, err := sshkeys.FindSSH(context.Background()); err != nil {
		t.Skip("sem o OpenSSH: ", err)
	}
}

// T244: a key made here or brought from a file is only encrypted in the
// vault; what is public is public; and no audit nor output has the key.
func TestT244SSHKeyOnlyEncrypted(t *testing.T) {
	r := newSSHRig(t)
	r.fileKey("id_antiga")
	raw, _ := os.ReadFile(filepath.Join(r.home, ".ssh", "id_antiga"))
	secret := strings.Split(string(raw), "\n")[3]
	if _, _, err := r.app.sshBring("id_antiga", "", "Trabalho"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.app.sshBring("id_antiga", "", "De novo"); err == nil || !strings.Contains(err.Error(), "Trabalho") {
		t.Fatalf("a mesma chave duas vezes: %v", err)
	}
	r.create("Nova")
	st := r.store()
	if len(st.Keys) != 2 {
		t.Fatalf("chaves: %d", len(st.Keys))
	}
	for id := range st.Keys {
		b, err := os.ReadFile(filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id))))
		if err != nil || bytes.Contains(b, []byte("PRIVATE KEY-----")) || !bytes.Contains(b, []byte("age")) {
			t.Fatalf("arquivo da chave: %v", err)
		}
	}
	for _, f := range []string{filepath.Join(r.app.vaultDir(), sshkeys.File), r.app.auditPath()} {
		b, err := os.ReadFile(f)
		if err != nil || bytes.Contains(b, []byte(secret)) || bytes.Contains(b, []byte("PRIVATE KEY")) {
			t.Fatalf("%s: chave privada ou erro (%v)", f, err)
		}
	}
	if strings.Contains(r.out.String(), secret) {
		t.Fatal("chave na saída")
	}
}

// T244: an SSH key never becomes a variable of a command nor opens in the
// editor, whatever file it is in.
func TestT244SSHKeyNotEnv(t *testing.T) {
	r := newSSHRig(t)
	id := r.create("Nova")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	enc := filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
	other := filepath.Join(t.TempDir(), ".env.enc") // the same content elsewhere
	b, _ := os.ReadFile(enc)
	if err := os.WriteFile(other, b, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{enc, other} {
		r.out.Reset()
		mark := filepath.Join(t.TempDir(), "rodou")
		mustRun(t, r.app, 1, "run", "-f", f, "--", self, "-test.run=^$", mark)
		if !strings.Contains(r.out.String(), "chave SSH") || strings.Contains(r.out.String(), "PRIVATE") {
			t.Fatalf("run com a chave: %s", r.out.String())
		}
	}
	events, _ := audit.ReadAll(r.app.auditPath())
	if hasType(events, "executed") {
		t.Fatal("o comando rodou com a chave")
	}
}

// T245, T251: envguard ssh connects with the approval, which shows the
// server, the identity, the key and the command; denied, nothing connects.
func TestT245SSHConnects(t *testing.T) {
	needSSH(t)
	r := newSSHRig(t)
	key := r.create("Trabalho")
	id := r.server("prod", key)
	st := r.store()
	r.srv.Authorize(t, st.Keys[key].Public+"\n")

	r.deny = true
	mustRun(t, r.app, 3, "ssh", "prod", "--", "echo", "oi")
	if execs, logins := r.srv.Seen(); len(execs) != 0 || logins != 0 {
		t.Fatalf("negado, mas conectou: %v %d", execs, logins)
	}
	r.deny = false
	r.out.Reset()
	mustRun(t, r.app, 0, "ssh", "prod", "--", "echo", "canario-ssh")
	if !strings.Contains(r.out.String(), "canario-ssh") {
		t.Fatalf("saída: %s", r.out.String())
	}
	s := r.reqs[len(r.reqs)-1].SSH
	if s == nil || s.Server != "prod" || s.User != "deploy" || s.Addr != "127.0.0.1" || s.Port != r.srv.Port || s.Key != "Trabalho" ||
		s.KeyFP != sshkeys.Fingerprint(st.Keys[key].Public) || s.HostKey != sshkeys.Fingerprint(st.Servers[id].HostKey) || s.Command != "echo canario-ssh" || s.From != "" {
		t.Fatalf("pedido: %+v", s)
	}
	// A connection that worked counts as the test.
	if v := r.app.sshView(); len(v.Keys) != 1 || len(v.Keys[0].Servers) != 1 || v.Keys[0].Servers[0].State != homepage.SSHReady {
		t.Fatalf("depois de conectar, o servidor ainda aparece sem teste: %+v", v.Keys)
	}
	mustRun(t, r.app, 7, "ssh", "prod") // open session; the server ends with 7
	if s := r.reqs[len(r.reqs)-1].SSH; s.Command != "" {
		t.Fatalf("sessão aberta com comando: %+v", s)
	}
	if strings.Contains(r.out.String(), "PRIVATE") {
		t.Fatal("chave na saída")
	}
	mustRun(t, r.app, 1, "ssh", "nao-existe")
	// Without "--", what follows the server is the command, as in ssh, and
	// the approval shows it (§41, atritos da rc.18).
	mustRun(t, r.app, 0, "ssh", "prod", "echo", "canario-sem-traco")
	if s := r.reqs[len(r.reqs)-1].SSH; s.Command != "echo canario-sem-traco" {
		t.Fatalf("sem --: %+v", s)
	}
	mustRun(t, r.app, 2, "ssh", "prod", "extra", "--", "ls")
}

// T249: a server whose identity changed fails before the approval; the new
// one is accepted only with an approval that shows both.
func TestT249SSHHostChanged(t *testing.T) {
	needSSH(t)
	r := newSSHRig(t)
	key := r.create("Trabalho")
	id := r.server("prod", key)
	r.srv.Authorize(t, r.store().Keys[key].Public+"\n")
	r.srv.Rekey(t)
	r.out.Reset()
	mustRun(t, r.app, 1, "ssh", "prod", "--", "echo", "oi")
	if len(r.reqs) != 0 || !strings.Contains(r.out.String(), "identificação de prod mudou") {
		t.Fatalf("pediu aprovação (%d) ou não avisou: %s", len(r.reqs), r.out.String())
	}
	c, err := r.app.sshCheckSaved(id)
	if err != nil || c.Old == "" || c.Saved {
		t.Fatalf("conferir: %+v %v", c, err)
	}
	// Saving the server again does not go around the approval.
	if _, err := r.app.sshSaveServer(c.SSHForm); err == nil {
		t.Fatal("salvou a identificação nova sem aprovação")
	}
	r.deny = true
	if r.app.sshAcceptHost(id, c.HostKey) == 0 {
		t.Fatal("aceitou sem aprovação")
	}
	r.deny = false
	if r.app.sshAcceptHost(id, c.HostKey) != 0 {
		t.Fatal(r.out.String())
	}
	if s := r.reqs[len(r.reqs)-1].SSH; s.HostKey != c.Old || s.NewHostKey != c.Fingerprint {
		t.Fatalf("pedido sem as duas identificações: %+v", s)
	}
	mustRun(t, r.app, 0, "ssh", "prod", "--", "echo", "oi")
}

// T250: a server altered outside EnvGuard does not connect; one recorded by
// another computer is highlighted at its first approval, and not after it.
func TestT250SSHSignatures(t *testing.T) {
	needSSH(t)
	r := newSSHRig(t)
	key := r.create("Trabalho")
	id := r.server("prod", key)
	r.srv.Authorize(t, r.store().Keys[key].Public+"\n")
	file := filepath.Join(r.app.vaultDir(), sshkeys.File)
	good, _ := os.ReadFile(file)

	bad := bytes.Replace(good, []byte(`"deploy"`), []byte(`"root"`), 1)
	if bytes.Equal(bad, good) {
		t.Fatal("ssh.json sem o usuário")
	}
	_ = os.WriteFile(file, bad, 0o644)
	r.out.Reset()
	mustRun(t, r.app, 1, "ssh", "prod", "--", "echo", "oi")
	if len(r.reqs) != 0 || !strings.Contains(r.out.String(), "alterados fora do EnvGuard") {
		t.Fatalf("adulterado: %d pedidos, %s", len(r.reqs), r.out.String())
	}
	_ = os.WriteFile(file, good, 0o644)

	other := keystoreSigner(t)
	st := r.store()
	st.SignKey(key, other)
	st.SignServer(id, other)
	data, _ := st.Marshal()
	_ = os.WriteFile(file, data, 0o644)
	mustRun(t, r.app, 0, "ssh", "prod", "--", "echo", "oi")
	if r.reqs[0].SSH.From == "" {
		t.Fatal("a primeira aprovação não destacou o outro computador")
	}
	mustRun(t, r.app, 0, "ssh", "prod", "--", "echo", "oi")
	if from := r.reqs[1].SSH.From; from != "" {
		t.Fatalf("a segunda ainda destacou: %q", from)
	}
}

func keystoreSigner(t *testing.T) registry.Signer {
	t.Helper()
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	s, ok := app.regSigner()
	if !ok {
		t.Fatal("sem assinatura")
	}
	return s
}

// T245: what the vault's file changes during the approval is not used.
func TestT245SSHChangedDuringApproval(t *testing.T) {
	needSSH(t)
	r := newSSHRig(t)
	key := r.create("Trabalho")
	r.server("prod", key)
	r.srv.Authorize(t, r.store().Keys[key].Public+"\n")
	enc := filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(key)))
	r.during = func() {
		p, _ := sshkeys.Generate()
		data, err := p.Seal([]string{mustDevice(t, r.app).Recipient()})
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(enc, data, 0o644)
	}
	r.out.Reset()
	mustRun(t, r.app, 1, "ssh", "prod", "--", "echo", "oi")
	if _, logins := r.srv.Seen(); logins != 0 || !strings.Contains(r.out.String(), "mudou depois da aprovação") {
		t.Fatalf("usou a chave trocada: %d %s", logins, r.out.String())
	}
}

// T252, T451 (doc 06 §69.5): the file of a key goes only with an approval and
// after the copy of the vault opens and is the same, and never when the
// vault's git may need it. A key that is not in the vault is kept first.
func TestT451SSHDeleteFile(t *testing.T) {
	r := newSSHRig(t)
	r.fileKey("id_antiga")
	if _, _, err := r.app.sshBring("id_antiga", "", ""); err != nil {
		t.Fatal(err)
	}
	key := r.store().KeyIDs()[0]
	path := filepath.Join(r.home, ".ssh", "id_antiga")
	dev := mustDevice(t, r.app)
	dev.Config.VaultRemote = "git@git.example.com:ana/cofre.git"
	if err := keystore.Update(r.app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(r.home, ".ssh", "config")
	if err := os.WriteFile(config, []byte("Host git.example.com\n  IdentityFile ~/.ssh/id_antiga\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r.app.sshDeleteFile("id_antiga", "", "") == 0 || !fileExists(path) || len(r.reqs) != 0 {
		t.Fatal("apagou a chave que o cofre usa, ou pediu aprovação para isso")
	}
	dev.Config.VaultRemote = ""
	if err := keystore.Update(r.app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	r.deny = true
	if r.app.sshDeleteFile("id_antiga", "", "") == 0 || !fileExists(path) {
		t.Fatal("apagou sem aprovação")
	}
	r.deny = false
	// The copy of the vault is another key, or the file changed meanwhile.
	enc := filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(key)))
	good, _ := os.ReadFile(enc)
	raw, _ := os.ReadFile(path)
	r.during = func() {
		p, _ := sshkeys.Generate()
		data, err := p.Seal([]string{mustDevice(t, r.app).Recipient()})
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(enc, data, 0o644)
	}
	if r.app.sshDeleteFile("id_antiga", "", "") == 0 || !fileExists(path) {
		t.Fatal("apagou com a cópia do cofre trocada")
	}
	_ = os.WriteFile(enc, good, 0o644)
	r.during = func() { _ = os.WriteFile(path, append(raw, '\n'), 0o600) }
	if r.app.sshDeleteFile("id_antiga", "", "") == 0 || !fileExists(path) {
		t.Fatal("apagou um arquivo que mudou depois da aprovação")
	}
	_ = os.WriteFile(path, raw, 0o600)
	r.during = nil
	if r.app.sshDeleteFile("../id_antiga", "", "") == 0 || r.app.sshDeleteFile("config", "", "") == 0 || !fileExists(config) {
		t.Fatal("apagou o que não é uma chave da lista")
	}
	if r.app.sshDeleteFile("id_antiga", "", "") != 0 || fileExists(path) {
		t.Fatalf("não apagou: %s", r.out)
	}
	if !fileExists(path + ".pub") {
		t.Fatal("apagou também a chave pública")
	}
	if q := r.reqs[len(r.reqs)-1]; q.Op != "ssh-file-delete" || q.SSH.KeyFile != "id_antiga" || q.SSH.Keep {
		t.Fatalf("pedido: %+v", q.SSH)
	}
	pub := r.fileKey("id_outra")
	if r.app.sshDeleteFile("id_outra", "", "Outra") != 0 || fileExists(filepath.Join(r.home, ".ssh", "id_outra")) {
		t.Fatalf("guardar e apagar: %s", r.out)
	}
	st := r.store()
	id := st.KeyOf(pub)
	if id == "" || st.Keys[id].Name != "Outra" || !r.reqs[len(r.reqs)-1].SSH.Keep {
		t.Fatal("a chave não foi para o cofre antes")
	}
}

func findServer(v homepage.SSHView, id string) homepage.SSHServer {
	if s := v.Server(id); s != nil {
		return *s
	}
	return homepage.SSHServer{}
}

// T253: deleting a key asks the approval, which names the servers; the keys
// are not projects of the vault.
func TestT253SSHDeleteAndLists(t *testing.T) {
	r := newSSHRig(t)
	key := r.create("Trabalho")
	r.server("prod", key)
	enc := filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(key)))
	if got := r.app.pathLabel(enc); got != "chave SSH Trabalho" {
		t.Fatalf("nome do arquivo: %q", got)
	}
	r.deny = true
	if r.app.sshDelete(key) == 0 || !fileExists(enc) {
		t.Fatal("excluiu sem aprovação")
	}
	r.deny = false
	if r.app.sshDelete(key) != 0 {
		t.Fatal(r.out.String())
	}
	if s := r.reqs[len(r.reqs)-1].SSH; strings.Join(s.Servers, ",") != "prod" {
		t.Fatalf("pedido sem os servidores: %+v", s)
	}
	if st := r.store(); len(st.Keys) != 0 || fileExists(enc) {
		t.Fatal("sobrou algo da chave")
	}
	// The server stays, without a key, and takes another (T448).
	id, _ := r.store().FindServer("prod")
	if v := findServer(r.app.sshView(), id); v.State != homepage.SSHNoKey || len(r.app.sshView().Lost) != 1 {
		t.Fatalf("o servidor sem a chave: %+v", v)
	}
	r.out.Reset()
	n := len(r.reqs)
	mustRun(t, r.app, 1, "ssh", "prod", "--", "echo", "oi")
	if len(r.reqs) != n || !strings.Contains(r.out.String(), "está sem chave") {
		t.Fatalf("sem chave: %s", r.out)
	}
	other := r.create("Outra")
	c, err := r.app.sshCheckServer(homepage.SSHForm{ID: id, Key: other, Name: "prod", Addr: "127.0.0.1", User: r.srv.User, Port: r.srv.Port})
	if err != nil || !c.Same {
		t.Fatalf("escolher a chave: %+v %v", c, err)
	}
	if _, err := r.app.sshSaveServer(c.SSHForm); err != nil {
		t.Fatal(err)
	}
	if v := findServer(r.app.sshView(), id); v.State != homepage.SSHUntested || v.Key != other {
		t.Fatalf("depois de escolher: %+v", v)
	}
	b, _ := os.ReadFile(filepath.Join(r.app.vaultDir(), sshkeys.File))
	if !json.Valid(b) {
		t.Fatal("ssh.json inválido")
	}
}

// T251: inside the time without a new code, run asks only for the click, but
// ssh still asks for the full authentication, at every connection.
func TestT251SSHAlwaysAuthenticates(t *testing.T) {
	needSSH(t)
	r := newSSHRig(t)
	key := r.create("Trabalho")
	r.server("prod", key)
	r.srv.Authorize(t, r.store().Keys[key].Public+"\n")
	dev := mustDevice(t, r.app)
	dev.Config.ReauthWindowSec = 3600
	if err := keystore.Update(r.app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	appendApproved(t, r.app, keystore.MethodOIDC)
	if !isConfirm(r.app.runReleaser(dev.Config)) {
		t.Fatal("o intervalo não está valendo neste teste")
	}
	for i := range 2 {
		mustRun(t, r.app, 0, "ssh", "prod", "--", "echo", "oi")
		if len(r.reqs) != i+1 {
			t.Fatalf("conexão %d sem autenticação completa (%d pedidos)", i+1, len(r.reqs))
		}
	}
}

// T253: giving access to another computer includes the SSH keys, and the
// export, with the full authentication, delivers the key itself.
func TestT253SSHAccessAndExport(t *testing.T) {
	r := newSSHRig(t)
	id := r.create("Trabalho")
	enc := filepath.Join(r.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
	other := keystoreSigner(t).Recipient
	mustRun(t, r.app, 0, "recipients", "add", other, "--cofre")
	if !hasRecipient(enc, other) {
		t.Fatalf("a chave SSH ficou sem o outro computador: %s", r.out.String())
	}
	mustRun(t, r.app, 0, "recipients", "remove", other, "--cofre")
	if hasRecipient(enc, other) {
		t.Fatal("tirar o acesso deixou a chave SSH aberta")
	}
	var got []byte
	r.app.ExportReleaser = exportReleaserWith(t, testGrant, nil, func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		_, got = download(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"texto_puro"}, "entendo": {"sim"}})
	})
	if _, err := r.app.exportFiles(context.Background(), opExport, []string{enc}, "teste"); err != nil {
		t.Fatal(err)
	}
	kvs, err := envfile.ParsePlain(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("BEGIN OPENSSH PRIVATE KEY")) || sshkeys.IsSecret(string(got)) || kvs == nil {
		t.Fatal("a exportação não trouxe a chave")
	}
}
