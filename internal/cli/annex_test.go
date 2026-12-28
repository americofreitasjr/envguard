package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/wslside"
)

const annexCanary = "EGCAN-260a1b2c3d4e5f60"

// annexRig is a Windows with a vault in a repository and one WSL, whose
// EnvGuard is another App that answers what wsl.exe would run.
type annexRig struct {
	t        *testing.T
	win, wsl *App
	tmp      string
	exe      string
	asked    []*request.Request // on Windows
	askedWSL int
	deny     bool
	git      string // answer of the check
	down     string // action that does not answer
	args     []string
	sent     []annexMessage
	list     string
}

func newAnnexRig(t *testing.T) *annexRig {
	t.Helper()
	r := &annexRig{t: t, git: "ok", list: "Ubuntu\ndocker-desktop\n"}
	r.win, r.tmp = vaultProject(t, "git@github.com:voce/loja.git", "SECRET="+annexCanary+"\n")
	approveAll(r.win)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, r.tmp, "init", "-q", "--bare", bare)
	mustRun(t, r.win, 0, "vault", "remote", bare)
	mustRun(t, r.win, 0, "init", "--yes")
	r.win.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, req *request.Request) (*release.Grant, error) {
			r.asked = append(r.asked, req)
			if r.deny {
				return nil, &release.DenyError{Reason: "negado pelo usuário"}
			}
			return testGrant, nil
		}}
	}
	r.win.WSLRun = r.run

	side := t.TempDir()
	r.wsl, _, _ = newTestApp(t, side)
	r.wsl.annexID = "wsl:Ubuntu"
	r.exe = filepath.Join(side, "envguard")
	r.wsl.annexExe = r.exe
	r.wsl.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(context.Context, *request.Request) (*release.Grant, error) {
			r.askedWSL++
			return nil, &release.DenyError{Reason: "negado pelo usuário"}
		}}
	}
	return r
}

func (r *annexRig) run(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
	r.args = append(r.args, args...)
	if args[0] == "--list" {
		return []byte(r.list), nil
	}
	if args[1] != "Ubuntu" {
		r.t.Errorf("distribuição errada: %q", args)
	}
	if args[len(args)-1] == "-ls" {
		return []byte("Bem-vindo\n" + wslside.Mark + "versao=" + Version + "\n" + wslside.Mark + "git=" + r.git + "\n"), nil
	}
	var m annexMessage
	if err := json.Unmarshal(stdin, &m); err != nil {
		r.t.Fatal(err)
	}
	r.sent = append(r.sent, m)
	if r.down == m.Action {
		return nil, errors.New("o WSL não respondeu a tempo")
	}
	return r.deliver(stdin)
}

func (r *annexRig) deliver(stdin []byte) ([]byte, error) {
	var out bytes.Buffer
	b := *r.wsl
	b.Stdin, b.Stdout = bytes.NewReader(stdin), &out
	if b.Main([]string{annexCommand}) != 0 {
		return out.Bytes(), errors.New("exit status 1")
	}
	return out.Bytes(), nil
}

func (r *annexRig) device(a *App) *keystore.Device {
	r.t.Helper()
	dev, err := keystore.Load(a.devicePath())
	if err != nil {
		r.t.Fatal(err)
	}
	return dev
}

func (r *annexRig) use() {
	r.t.Helper()
	if code, err := r.win.annexWSL("Ubuntu"); code != 0 || err != nil {
		r.t.Fatalf("usar no WSL: %d %v", code, err)
	}
}

func fileRecipients(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	return enc.Recipients
}

// T260: what goes to the WSL has no private key nor the secret of the
// authenticator app, and goes only by the standard input.
func TestT260AnnexConfigHasNoSecret(t *testing.T) {
	dev, err := keystore.New(keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: "JBSWY3DPEHPK3PXP", VaultRemote: "git@github.com:ana/cofre.git",
		Phones: []keystore.Phone{{Name: "iPhone de Ana"}}, PhoneRelay: "https://retransmissor.example"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(annexConfigOf(dev))
	for _, s := range []string{dev.Identity, dev.SignKey, dev.Config.TOTPSecret, "AGE-SECRET-KEY"} {
		if strings.Contains(string(raw), s) {
			t.Fatal("a configuração enviada leva um segredo")
		}
	}
	x := annexConfigOf(dev)
	if x.Method != keystore.MethodPhone || x.DefaultMethod != keystore.DefaultPhone {
		t.Fatalf("com o app autenticador, o WSL aprova pelo celular: %q %q", x.Method, x.DefaultMethod)
	}
	if why := wslBlocked(keystore.Config{Method: keystore.MethodTOTP, VaultRemote: "x"}); !strings.Contains(why, "pareie o celular") {
		t.Fatalf("sem celular: %q", why)
	}
	if why := wslBlocked(keystore.Config{Method: keystore.MethodOIDC}); !strings.Contains(why, "repositório privado") {
		t.Fatalf("sem repositório: %q", why)
	}

	r := newAnnexRig(t)
	r.use()
	args := strings.Join(r.args, " ")
	for _, m := range r.sent {
		if m.Config != "" && strings.Contains(args, m.Config) || strings.Contains(args, m.Key) {
			t.Fatal("a mensagem foi por argumento")
		}
	}
	if win, wsl := r.device(r.win), r.device(r.wsl); win.Identity == wsl.Identity || win.SignKey == wsl.SignKey {
		t.Fatal("o WSL ficou com a chave do Windows")
	}
}

// T261: one approval gives the access and the configuration; denying changes
// nothing on either side.
func TestT261AnnexOneApproval(t *testing.T) {
	r := newAnnexRig(t)
	file := r.win.homeVault().vaultFiles()[0]
	before := fileRecipients(t, file)

	r.git = "erro"
	if _, err := r.win.annexWSL("Ubuntu"); err == nil || !strings.Contains(err.Error(), "gh auth login") || len(r.asked) != 0 {
		t.Fatalf("sem acesso ao repositório, avisa antes de pedir a aprovação: %v", err)
	}
	r.git = "ok"

	r.deny = true
	if code, _ := r.win.annexWSL("Ubuntu"); code == 0 {
		t.Fatal("negado, mas terminou bem")
	}
	if len(r.sent) != 0 || fileExists(r.wsl.devicePath()) || !slices.Equal(fileRecipients(t, file), before) || len(r.device(r.win).WSL) != 0 {
		t.Fatal("negar mudou alguma coisa")
	}

	r.deny, r.asked = false, nil
	r.use()
	if len(r.asked) != 1 || r.askedWSL != 0 {
		t.Fatalf("aprovações: %d no Windows, %d no WSL", len(r.asked), r.askedWSL)
	}
	if req := r.asked[0]; req.Op != "wsl" || len(req.Files) != 1 {
		t.Fatalf("pedido: %+v", req)
	}
	wsl := r.device(r.wsl)
	if !slices.Contains(fileRecipients(t, file), wsl.Recipient()) {
		t.Fatal("o WSL não recebeu acesso")
	}
	if len(r.wsl.homeVault().vaultFiles()) != 1 {
		t.Fatal("o WSL não trouxe o cofre")
	}
	if wsl.Config.ClientID != "c" || !slices.Equal(wsl.Config.AllowedEmails, []string{"dev@example.com"}) {
		t.Fatalf("configuração do WSL: %+v", wsl.Config)
	}
	if v := r.win.wslView(); len(v.Distros) != 1 || !v.Distros[0].On || v.Distros[0].Pending || v.Distros[0].NoAccess || v.Ask {
		t.Fatalf("tela: %+v", v)
	}

	// What is created on one side opens on the other.
	win := r.device(r.win)
	if got := r.win.doorsForNew(win, recipientsForNew(win)); !slices.Contains(got, wsl.Recipient()) {
		t.Fatal("arquivo novo do Windows não abre no WSL")
	}
	if got := r.wsl.doorsForNew(wsl, recipientsForNew(wsl)); !slices.Contains(got, win.Recipient()) {
		t.Fatal("arquivo novo do WSL não abre no Windows")
	}
	// Until the access is taken.
	mustRun(t, r.win, 0, "recipients", "remove", wsl.Recipient(), "--cofre")
	if got := r.win.doorsForNew(win, recipientsForNew(win)); slices.Contains(got, wsl.Recipient()) {
		t.Fatal("acesso tirado voltou num arquivo novo")
	}
	r.win.forgetWSL(wsl.Recipient())
	if len(r.device(r.win).WSL) != 0 {
		t.Fatal("o Windows ainda segue o WSL sem acesso")
	}
}

// T262: repeating after a failure gives the access once, to the same key.
func TestT262AnnexRetry(t *testing.T) {
	r := newAnnexRig(t)
	file := r.win.homeVault().vaultFiles()[0]
	before := fileRecipients(t, file)

	r.down = annexApply
	if _, err := r.win.annexWSL("Ubuntu"); err == nil {
		t.Fatal("o WSL não respondeu, mas terminou bem")
	}
	if !slices.Equal(fileRecipients(t, file), before) {
		t.Fatal("deu acesso antes de a chave do WSL existir")
	}
	r.down = annexFinish
	if _, err := r.win.annexWSL("Ubuntu"); err == nil || !strings.Contains(err.Error(), "não trouxe o cofre") {
		t.Fatalf("falha no fim: %v", err)
	}
	r.down = ""
	r.use()
	r.use()
	if got := fileRecipients(t, file); len(got) != len(before)+1 {
		t.Fatalf("acessos: %d, eram %d", len(got), len(before))
	}
	if n := len(r.device(r.win).WSL); n != 1 {
		t.Fatalf("o Windows conhece %d vezes o mesmo WSL", n)
	}
}

// T263: removing a phone gets to the WSL, or stays pending and visible.
func TestT263AnnexPhoneRemoved(t *testing.T) {
	r := newAnnexRig(t)
	dev := r.device(r.win)
	dev.Config.Phones = []keystore.Phone{{Name: "iPhone de Ana"}}
	if err := keystore.Update(r.win.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	r.use()
	if n := len(r.device(r.wsl).Config.Phones); n != 1 {
		t.Fatalf("celulares no WSL: %d", n)
	}
	dev = r.device(r.win)
	dev.Config.Phones = nil
	if err := keystore.Update(r.win.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	r.down = annexApply
	msg, err := r.win.annexAfter("Celular removido.", nil)
	if err != nil || !strings.Contains(msg, "O WSL ainda não recebeu") {
		t.Fatalf("sem resposta: %q %v", msg, err)
	}
	if v := r.win.wslView(); !v.Distros[0].Pending || v.Distros[0].Error == "" {
		t.Fatalf("a pendência não aparece: %+v", v)
	}
	r.down = ""
	if _, err := r.win.retryWSL(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.device(r.wsl).Config.Phones); n != 0 {
		t.Fatal("o celular removido ainda vale no WSL")
	}
	if v := r.win.wslView(); v.Distros[0].Pending || v.Distros[0].Error != "" {
		t.Fatalf("a pendência ficou: %+v", v)
	}
	if r.askedWSL != 0 {
		t.Fatal("a mudança pediu aprovação no WSL")
	}
}

// R50: only the Windows side that configured the WSL changes it, with a new
// message; a WSL with a setup of its own asks its own approval.
func TestAnnexOnlyFromItsWindows(t *testing.T) {
	r := newAnnexRig(t)
	r.use()
	was := r.device(r.wsl)
	first, _ := json.Marshal(r.sent[0])
	if _, err := r.deliver(first); err == nil {
		t.Fatal("aceitou uma mensagem repetida")
	}
	changed := r.sent[0]
	changed.Serial = r.sent[len(r.sent)-1].Serial + 1
	forged, _ := json.Marshal(changed)
	if _, err := r.deliver(forged); err == nil {
		t.Fatal("aceitou uma mensagem alterada")
	}
	other := newAnnexRig(t) // another Windows
	other.win.WSLRun = r.run
	if _, err := other.win.annexWSL("Ubuntu"); err == nil {
		t.Fatal("aceitou outro Windows")
	}
	if now := r.device(r.wsl); now.Config.VaultRemote != was.Config.VaultRemote || now.Annex.Key != was.Annex.Key {
		t.Fatal("a configuração mudou")
	}

	own := newAnnexRig(t)
	mustRun(t, own.wsl, 0, "setup", "--client-id", "outro", "--client-secret", "s", "--email", "ana@example.com")
	if _, err := own.win.annexWSL("Ubuntu"); err == nil || own.askedWSL != 1 {
		t.Fatalf("WSL com configuração própria: %v, %d aprovações nele", err, own.askedWSL)
	}
	if c := own.device(own.wsl).Config; c.ClientID != "outro" {
		t.Fatal("negado no WSL, mas a configuração mudou")
	}
}

// T264: without WSL, nothing shows.
func TestT264NoWSL(t *testing.T) {
	r := newAnnexRig(t)
	if v := r.win.wslView(); !v.Ask || len(v.Distros) != 1 || v.Distros[0].Name != "Ubuntu" {
		t.Fatalf("com o Ubuntu: %+v", v)
	}
	if err := r.win.hideWSLHint(); err != nil {
		t.Fatal(err)
	}
	if v := r.win.wslView(); v.Ask {
		t.Fatal("Agora não, e a pergunta voltou")
	}
	r.win.annex = nil
	r.list = "docker-desktop\n"
	if v := r.win.wslView(); v.Ask || len(v.Distros) != 0 {
		t.Fatalf("só com o Docker: %+v", v)
	}
	r.win.annex, r.win.WSLRun = nil, nil
	if v := r.win.wslView(); v.Ask || len(v.Distros) != 0 {
		t.Fatalf("fora do Windows: %+v", v)
	}
}

// Desinstalar on Windows takes the WSL along, and says what stayed.
func TestAnnexUninstall(t *testing.T) {
	r := newAnnexRig(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	r.use()
	if err := os.WriteFile(r.exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	dev := r.device(r.win)
	r.down = annexRemove
	if note := r.win.annexUninstallAll(dev, true, false); !strings.Contains(note, "continua instalado") {
		t.Fatalf("sem resposta: %q", note)
	}
	r.down = ""
	if note := r.win.annexUninstallAll(dev, true, false); !strings.Contains(note, "Saiu também do Ubuntu") {
		t.Fatalf("desinstalar: %q", note)
	}
	if fileExists(r.exe) || fileExists(r.wsl.devicePath()) || fileExists(r.wsl.vaultDir()) {
		t.Fatal("ficou algo no WSL")
	}
	if r.askedWSL != 0 {
		t.Fatal("pediu outra aprovação no WSL")
	}
}
