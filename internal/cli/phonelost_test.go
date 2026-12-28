package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/SherClockHolmes/webpush-go"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
)

// lostRig is a Windows, with a WSL, whose only method is a phone that is
// gone: a vault in a repository, an SSH key and a file in the project folder,
// all of them open to the recovery key.
type lostRig struct {
	*annexRig
	relay   *phonetest.Relay
	neu     *phonetest.Phone
	rec     []byte // the recovery key, as the person kept it
	recPub  string
	old     *keystore.Device
	outside string
}

func newLostRig(t *testing.T) *lostRig {
	t.Helper()
	r := &lostRig{annexRig: newAnnexRig(t), relay: phonetest.NewRelay()}
	t.Cleanup(r.relay.Close)
	r.neu = phonetest.New(r.relay, "Pixel")
	app := r.win
	app.PhoneHTTP, app.PhonePage, app.PhonePoll = r.relay.Client(), "-", 10*time.Millisecond
	file := filepath.Join(t.TempDir(), "recuperacao-envguard.txt")
	pub, err := app.approvedRecovery(r.device(app), file)
	if err != nil {
		t.Fatal(err)
	}
	if r.rec, err = os.ReadFile(file); err != nil {
		t.Fatal(err)
	}
	r.recPub = pub
	if msg, err := app.completeDoors(nil); err != nil {
		t.Fatalf("incluir a chave de recuperação: %q %v", msg, err)
	}
	k, err := sshkeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.sshAddKey(k, "homelab", false); err != nil {
		t.Fatal(err)
	}
	dev := r.device(app)
	if _, err := app.registerFolder(dev, entriesOf(t, app)[0], r.tmp, "loja"); err != nil {
		t.Fatal(err)
	}
	app.setComputerName(app.vaultRepo(dev), dev.Recipient(), "NOTE-ANA")
	// A file kept in the project folder, as before the vault.
	data, err := os.ReadFile(app.homeVault().vaultFiles()[0])
	if err != nil {
		t.Fatal(err)
	}
	r.outside = filepath.Join(r.tmp, ".env.local.enc")
	if err := os.WriteFile(r.outside, data, 0o644); err != nil {
		t.Fatal(err)
	}
	setConfig(t, app, func(c *keystore.Config) {
		c.Method, c.DefaultMethod, c.PhoneRelay = keystore.MethodPhone, keystore.DefaultPhone, r.relay.URL()
		c.PasskeyUser = []byte("usuario-do-computador")
		c.Phones = []keystore.Phone{{Name: "iPhone da Ana", Passkey: keystore.Passkey{ID: []byte("perdida")}}}
	})
	r.old = r.device(app)
	return r
}

func entriesOf(t *testing.T, a *App) []string {
	t.Helper()
	var out []string
	for _, rel := range a.vaultRepo(a.loadDeviceQuiet()).Files() {
		if !sshkeys.InDir(rel) {
			out = append(out, strings.TrimSuffix(rel, "/"+filepath.Base(rel)))
		}
	}
	if len(out) == 0 {
		t.Fatal("cofre vazio")
	}
	return out
}

func (r *lostRig) files() []string { return append(r.win.homeVault().vaultFiles(), r.outside) }

// person reads the QR with the new phone and pastes each of keys.
// The function it returns waits for the end and gives the pages seen.
func (r *lostRig) person(keys ...string) func() []string {
	pages, done := &[]string{}, make(chan struct{})
	r.win.OpenBrowser = pairPages(r.t, r.neu.Pair, func(u, page, csrf string) {
		defer close(done)
		*pages = append(*pages, page)
		for _, k := range keys {
			p, resp := httpBody(noFollow().PostForm(u+"/approve", url.Values{"csrf": {csrf}, "recuperacao": {k}}))
			*pages = append(*pages, p)
			if to := resp.Header.Get("Location"); to != "" {
				host := u[:strings.Index(u, "/a/")]
				p, _ = httpBody(noFollow().Get(host + to))
				*pages = append(*pages, p)
				return
			}
		}
		httpBody(noFollow().PostForm(u+"/deny", url.Values{"csrf": {csrf}}))
	})
	return func() []string {
		select {
		case <-done:
			return *pages
		case <-time.After(10 * time.Second):
			r.t.Error("a pessoa não chegou ao fim")
			return nil
		}
	}
}

// snapshot keeps the computer (configuration, vault, repository and the file
// in the project folder) and returns what puts it back.
func (r *lostRig) snapshot() func() {
	r.t.Helper()
	keep := r.t.TempDir()
	dirs := []string{r.win.vaultDir(), r.old.Config.VaultRemote}
	files := map[string][]byte{r.win.devicePath(): nil, r.outside: nil}
	for f := range files {
		files[f], _ = os.ReadFile(f)
	}
	for i, d := range dirs {
		if err := os.CopyFS(filepath.Join(keep, strconv.Itoa(i)), os.DirFS(d)); err != nil {
			r.t.Fatal(err)
		}
	}
	return func() {
		r.t.Helper()
		for i, d := range dirs {
			if err := errors.Join(os.RemoveAll(d), os.CopyFS(d, os.DirFS(filepath.Join(keep, strconv.Itoa(i))))); err != nil {
				r.t.Fatal(err)
			}
		}
		for f, data := range files {
			if err := os.WriteFile(f, data, 0o600); err != nil {
				r.t.Fatal(err)
			}
		}
		again := *r.win
		again.reg = nil
		r.win = &again
	}
}

func opens(t *testing.T, path string, dev *keystore.Device) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := dev.AgeIdentity()
	_, err = enc.DecryptAll(id)
	return err == nil
}

// whole checks that exactly one configuration works on every file: the old
// one or the new one.
func (r *lostRig) whole(when string, wantNew bool) {
	r.t.Helper()
	dev := r.device(r.win)
	if dev.Replacing != "" || dev.Replaced != "" {
		r.t.Errorf("%s: a troca não terminou", when)
	}
	if isNew := dev.Recipient() != r.old.Recipient(); isNew != wantNew {
		r.t.Fatalf("%s: chave nova = %v", when, isNew)
	}
	for _, f := range r.files() {
		got := fileRecipients(r.t, f)
		if !opens(r.t, f, dev) || len(got) != 2 || !slices.Contains(got, r.recPub) {
			r.t.Errorf("%s: %s não ficou só com este computador e a recuperação: %v", when, filepath.Base(f), got)
		}
		if wantNew && opens(r.t, f, r.old) {
			r.t.Errorf("%s: a chave antiga ainda abre %s", when, filepath.Base(f))
		}
	}
	name := "iPhone da Ana"
	if wantNew {
		name = "Pixel"
	}
	if len(dev.Config.Phones) != 1 || dev.Config.Phones[0].Name != name || dev.Config.VaultRemote != r.old.Config.VaultRemote {
		r.t.Errorf("%s: configuração: %+v", when, dev.Config)
	}
	s, _ := r.win.regSigner()
	if reg, m := r.win.myRegistry(); s.Recipient != dev.Recipient() || m == nil || m.Folders[r.tmp] == "" || !reg.ProjectOK(m.Folders[r.tmp]) || len(reg.Machines) != 1 {
		r.t.Errorf("%s: as pastas deste computador se perderam", when)
	}
	st, _ := sshkeys.Load(r.win.vaultDir())
	if tr, _ := st.KeyTrust(st.KeyIDs()[0], s); tr != sshkeys.Own {
		r.t.Errorf("%s: a chave SSH deixou de ser deste computador", when)
	}
	names := loadComputerNames(r.win.vaultDir())
	if names[dev.Recipient()] != "NOTE-ANA" || (wantNew && names[r.old.Recipient()] != "") {
		r.t.Errorf("%s: nomes: %v", when, names)
	}
	if out := gitT(r.t, r.win.vaultDir(), "status", "--porcelain"); strings.TrimSpace(out) != "" {
		r.t.Errorf("%s: ficou sem commit: %s", when, out)
	}
	if _, err := os.Stat(r.win.devicePath() + ".troca"); err == nil {
		r.t.Errorf("%s: a trava ficou", when)
	}
}

// T277 (doc 06 §46.1): with the recovery key, the vault, the SSH keys and the
// project files open with the new key of this computer and not with the old
// one; the new phone approves alone; projects, names and repository stay; the
// key never goes to the audit or to a page, and the change does not open the
// time without a new code.
func TestT277LostPhone(t *testing.T) {
	r := newLostRig(t)
	setConfig(t, r.win, func(c *keystore.Config) { c.ReauthWindowSec = 900 })
	before, _ := r.win.lastFullAuth()
	pages := r.person("AGE-SECRET-KEY-1NADA", string(r.rec))
	msg, err := r.win.lostPhone(context.Background())
	if err != nil || !strings.Contains(msg, "Pixel aprova os pedidos") {
		t.Fatalf("%q %v", msg, err)
	}
	r.whole("troca completa", true)
	if d := os.Getenv("EG_TELAS"); d != "" {
		for i, p := range pages() {
			_ = os.WriteFile(filepath.Join(d, fmt.Sprintf("perdi-%d.html", i)), []byte(p), 0o600)
		}
	}
	all := strings.Join(pages(), "\n")
	for _, want := range []string{"Passo 2 de 2", "libera o celular <b>Pixel</b>", "Trocar o celular", "Esta chave não é a de recuperação", "Pronto, você voltou a aprovar", "americofreitasjr.github.io", "Cadastre uma reserva"} {
		if !strings.Contains(all, want) {
			t.Errorf("as páginas não dizem %q", want)
		}
	}
	log, _ := os.ReadFile(r.win.auditPath())
	secret := string(r.rec[strings.Index(string(r.rec), "AGE-SECRET-KEY-1"):])
	if s := strings.TrimSpace(secret); strings.Contains(string(log), s) || strings.Contains(all, s) {
		t.Fatal("a chave de recuperação vazou")
	}
	events, _ := audit.ReadAll(r.win.auditPath())
	var saw bool
	for _, e := range events {
		saw = saw || e.Type == "config" && e.Fields["phone_swapped"] == "Pixel" && e.Fields["phones_removed"] == "iPhone da Ana"
	}
	if after, _ := r.win.lastFullAuth(); !saw || after != before {
		t.Fatalf("auditoria: troca %v, tempo sem novo código de %v para %v", saw, before, after)
	}
	if cfg := r.device(r.win).Config; cfg.RecoveryTrusted != r.recPub {
		t.Error("a chave que acabou de provar não ficou marcada")
	}

	// The new phone approves.
	r.win.PhoneSend = r.neu.Sender(nil)
	r.win.OpenBrowser = func(string) error { return nil }
	g, err := r.win.baseReleaser(r.device(r.win).Config, nil, false).Release(context.Background(), &request.Request{ID: "x", Op: "run", File: "/x.enc"})
	if err != nil || g.PasskeyName != "Pixel" {
		t.Fatalf("%+v %v", g, err)
	}
}

// T277 (doc 06 §49.3): the person's own relay is gone together with the
// phone: the change goes on through the common one, and keeps it.
func TestT277LostPhoneAndRelay(t *testing.T) {
	r := newLostRig(t)
	setConfig(t, r.win, func(c *keystore.Config) { c.PhoneRelay = "https://127.0.0.1:1" })
	if _, err := r.win.lostPhone(context.Background()); err == nil || !strings.Contains(err.Error(), "não respondeu") {
		t.Fatal(err)
	}
	phone.CommonRelay = r.relay.URL()
	defer func() { phone.CommonRelay = "" }()
	pages := r.person(string(r.rec))
	if msg, err := r.win.lostPhone(context.Background()); err != nil || !strings.Contains(msg, "Pixel aprova os pedidos") {
		t.Fatalf("%q %v", msg, err)
	}
	pages()
	if c := setConfig(t, r.win, nil); c.PhoneRelay != r.relay.URL() || len(c.Phones) != 1 || c.Phones[0].Name != "Pixel" {
		t.Fatalf("%+v", c)
	}
}

// T278: a wrong key, the key of a computer (this one included) or one that
// does not open everything changes nothing, and three end it.
func TestT278LostPhoneWrongKey(t *testing.T) {
	r := newLostRig(t)
	other, _ := age.GenerateX25519Identity()
	named, _ := age.GenerateX25519Identity()
	r.win.setComputerName(r.win.vaultRepo(r.old), named.Recipient().String(), "Outro")
	before := map[string]string{}
	for _, f := range r.files() {
		b, _ := os.ReadFile(f)
		before[f] = string(b)
	}
	pages := r.person(other.String(), r.old.Identity, named.String())
	if _, err := r.win.lostPhone(context.Background()); err == nil {
		t.Fatal("trocou sem a chave de recuperação")
	}
	all := strings.Join(pages(), "\n")
	for _, want := range []string{"não abre os seus segredos", "chave de um computador"} {
		if !strings.Contains(all, want) {
			t.Errorf("as páginas não dizem %q:\n%s", want, all)
		}
	}
	for f, b := range before {
		if now, _ := os.ReadFile(f); string(now) != b {
			t.Errorf("%s mudou", filepath.Base(f))
		}
	}
	r.whole("chave errada", false)

	// One file without the recovery key: named, and nothing changes.
	ssh := r.win.homeVault().vaultFiles()
	path := ssh[slices.IndexFunc(ssh, func(p string) bool { return strings.Contains(filepath.ToSlash(p), "/ssh/") })]
	data, _ := os.ReadFile(path)
	enc, _ := envfile.ParseEnc(data)
	id, _ := r.old.AgeIdentity()
	if err := enc.Reencrypt(id, []string{r.old.Recipient()}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path, enc.MarshalEnc(), 0o644)
	pages = r.person(string(r.rec))
	if _, err := r.win.lostPhone(context.Background()); err == nil {
		t.Fatal("trocou com um arquivo que não abre")
	}
	if all := strings.Join(pages(), "\n"); !strings.Contains(all, "não abre chave SSH homelab") {
		t.Errorf("a página não diz qual arquivo:\n%s", all)
	}
	if d := r.device(r.win); d.Recipient() != r.old.Recipient() || d.Replacing != "" {
		t.Fatal("a configuração mudou")
	}

	// An empty vault proves nothing: only the key on record is accepted.
	empty := passkeyApp(t, keystore.Config{Method: keystore.MethodPhone, Phones: r.old.Config.Phones, RecoveryRecipient: r.recPub})
	dev := empty.loadDeviceQuiet()
	if _, err := empty.planPhoneSwap(dev, keystore.Phone{}, []byte(other.String())); err == nil {
		t.Error("cofre vazio aceitou uma chave qualquer")
	}
	if _, err := empty.planPhoneSwap(dev, keystore.Phone{}, slices.Clone(r.rec)); err != nil {
		t.Errorf("cofre vazio: %v", err)
	}
}

// T279: interrupted at any point, this computer is never without access, and
// the next start ends the change, or undoes it.
func TestT279LostPhoneInterrupted(t *testing.T) {
	// One computer, put back as it was before each point: making it takes
	// dozens of git calls, slow on Windows.
	r := newLostRig(t)
	restore := r.snapshot()
	for point, wantNew := range map[string]bool{
		"marcado": false, "arquivo": false, "arquivos": false,
		"trocado": true, "fechado": true, "registro": true, "nomes": true,
	} {
		t.Run(point, func(t *testing.T) {
			r.t = t
			restore()
			swap, err := r.win.planPhoneSwap(r.old, keystore.Phone{Name: "Pixel", Passkey: keystore.Passkey{ID: []byte("nova")}}, slices.Clone(r.rec))
			if err != nil {
				t.Fatal(err)
			}
			func() {
				swapPoint = func(p string) {
					if p == point {
						panic("queda")
					}
				}
				defer func() { swapPoint = nil; _ = recover() }()
				_ = r.win.applyPhoneSwap(swap, func(map[string]any) {})
				t.Error("não passou pelo ponto")
			}()
			dev := r.device(r.win)
			for _, f := range r.files() {
				if !opens(t, f, dev) {
					t.Errorf("depois da queda, %s não abre", filepath.Base(f))
				}
			}
			again := *r.win // a new process: nothing in memory
			again.reg = nil
			next := &again
			r.win = next
			next.settlePhoneSwap()
			r.whole(point, wantNew)
		})
	}

	// A file that could not be written keeps the mark until it can.
	r.t = t
	restore()
	b := r
	swap, err := b.win.planPhoneSwap(b.old, keystore.Phone{Name: "Pixel", Passkey: keystore.Passkey{ID: []byte("nova")}}, slices.Clone(b.rec))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.win.applyPhoneSwap(swap, func(map[string]any) {}); err != nil {
		t.Fatal(err)
	}
	file := b.win.homeVault().vaultFiles()[0]
	for _, f := range swap.files {
		if f.path == file {
			_ = os.WriteFile(file, f.both, 0o644)
		}
	}
	b.win.commitPhoneSwap()
	if b.device(b.win).Replaced == "" {
		t.Error("a marca saiu com a chave antiga ainda num arquivo")
	}
	b.win.settlePhoneSwap()
	if slices.Contains(fileRecipients(t, file), b.old.Recipient()) {
		t.Error("a chave antiga ficou no arquivo")
	}
	b.whole("arquivo que não gravou", true)

	// While another process makes the change, a start leaves it alone.
	restore()
	dev := r.device(r.win)
	dev.Replacing = "age1nova"
	if err := keystore.Update(r.win.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	unlock, err := r.win.swapLock()
	if err != nil {
		t.Fatal(err)
	}
	r.win.settlePhoneSwap()
	if r.device(r.win).Replacing == "" {
		t.Error("desfez uma troca em andamento")
	}
	unlock()
	r.win.settlePhoneSwap()
	if r.device(r.win).Replacing != "" {
		t.Error("a marca ficou")
	}
}

// T280: Perdi o celular exists only where the phones are the only method; on
// the page that waits for the phone, it ends the request and changes the
// phone.
func TestT280LostPhoneOnlyWithoutOther(t *testing.T) {
	phones := []keystore.Phone{{Name: "iPhone da Ana"}}
	for name, c := range map[string]struct {
		dev  keystore.Device
		want bool
	}{
		"só o celular": {keystore.Device{Config: keystore.Config{Method: keystore.MethodPhone, Phones: phones}}, true},
		"código":       {keystore.Device{Config: keystore.Config{Method: keystore.MethodTOTP, Phones: phones}}, false},
		"login":        {keystore.Device{Config: keystore.Config{Method: keystore.MethodOIDC, Phones: phones}}, false},
		"passkey":      {keystore.Device{Config: keystore.Config{Method: keystore.MethodPhone, Phones: phones, Passkeys: []keystore.Passkey{{}}}}, false},
		"WSL":          {keystore.Device{Annex: &keystore.Annex{}, Config: keystore.Config{Method: keystore.MethodPhone, Phones: phones}}, false},
	} {
		if got := phonesOnly(&c.dev); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}

	r := newLostRig(t)
	r.win.PhoneSend = func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error { return nil }
	r.person(string(r.rec))
	steps := r.win.OpenBrowser
	first := true
	r.win.OpenBrowser = func(u string) error {
		if !first {
			return steps(u)
		}
		first = false
		go func() {
			page, _ := httpBody(noFollow().Get(u))
			if !strings.Contains(page, "metodo=perdi") {
				t.Errorf("sem o Perdi o celular:\n%s", page)
			}
			page, _ = httpBody(noFollow().Get(u + "?metodo=perdi"))
			if d := os.Getenv("EG_TELAS"); d != "" {
				_ = os.WriteFile(filepath.Join(d, "perdi-explica.html"), []byte(page), 0o600)
			}
			if !strings.Contains(page, "Tenha à mão") || !strings.Contains(page, "iPhone da Ana") {
				t.Errorf("explicação:\n%s", page)
			}
			if _, resp := httpBody(noFollow().PostForm(u+"/perdi", url.Values{"csrf": {"errado"}})); resp.StatusCode != 403 {
				t.Errorf("sem o csrf: %d", resp.StatusCode)
			}
			httpBody(noFollow().PostForm(u+"/perdi", url.Values{"csrf": {csrfRE.FindStringSubmatch(page)[1]}}))
		}()
		return nil
	}
	_, err := r.win.baseReleaser(r.old.Config, nil, false).Release(context.Background(), &request.Request{ID: "x", Op: "run", File: "/x.enc"})
	if d, ok := err.(*release.DenyError); !ok || !strings.Contains(d.Reason, "faça o pedido de novo") {
		t.Fatalf("%v", err)
	}
	r.whole("pela página do celular", true)

	setConfig(t, r.win, func(c *keystore.Config) { c.Passkeys = []keystore.Passkey{{ID: []byte("a")}} })
	if r.win.lostPhoneHook() != nil {
		t.Error("com passkey, a página não deveria oferecer")
	}
	if _, err := r.win.lostPhone(context.Background()); err == nil {
		t.Error("com passkey, a troca não é por aqui")
	}
}

// T283: the WSL gets the new phone without an approval of its own; without an
// answer it stays pending, and gets it later.
func TestT283LostPhoneWSL(t *testing.T) {
	r := newLostRig(t)
	r.use()
	r.old = r.device(r.win)
	file := r.win.homeVault().vaultFiles()[0]
	r.down = annexApply
	r.person(string(r.rec))
	msg, err := r.win.lostPhone(context.Background())
	if err != nil || !strings.Contains(msg, "O WSL ainda não recebeu") {
		t.Fatalf("%q %v", msg, err)
	}
	if v := r.win.wslView(); !v.Distros[0].Pending || v.Distros[0].NoAccess {
		t.Fatalf("deveria estar pendente: %+v", v)
	}
	r.down = ""
	if _, err := r.win.retryWSL(); err != nil {
		t.Fatal(err)
	}
	wsl := r.device(r.wsl)
	if len(wsl.Config.Phones) != 1 || wsl.Config.Phones[0].Name != "Pixel" || r.askedWSL != 0 {
		t.Fatalf("WSL: %+v", wsl.Config.Phones)
	}
	if wsl.Annex.Recipient != r.device(r.win).Recipient() || !opens(t, file, wsl) {
		t.Error("o WSL não segue a chave nova do Windows")
	}
}

// Only what the old signature proves moves to the new key.
func TestRegistryMoveTampered(t *testing.T) {
	r := newLostRig(t)
	key, _ := r.old.SignPrivate()
	from := registry.Signer{Recipient: r.old.Recipient(), Key: key}
	to := registry.Signer{Recipient: "age1nova", Key: key}
	reg, _, err := registry.Load(r.win.vaultDir())
	if err != nil {
		t.Fatal(err)
	}
	reg.Machines[from.Recipient].Folders["/outra"] = "0123456789abcdef"
	if reg.Move(from, to) || reg.Machines[to.Recipient] != nil {
		t.Fatal("uma parte alterada por fora foi assinada de novo")
	}
}

// Incluir em todos (doc 06 §29.2) opens with one approval every file to the
// recovery key; it used to be refused as if that key were a computer's.
func TestIncludeRecoveryInVault(t *testing.T) {
	r := newAnnexRig(t)
	pub, err := r.win.approvedRecovery(r.device(r.win), filepath.Join(t.TempDir(), "recuperacao-envguard.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.win.completeDoors(nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range r.win.homeVault().vaultFiles() {
		if !slices.Contains(fileRecipients(t, f), pub) {
			t.Errorf("%s não abre com a chave de recuperação", filepath.Base(f))
		}
	}
}

// T362 (doc 06 §58.8): Perdi o celular with the previous recovery key, which
// still opens the vault, does not put it back in the place of the new one.
func TestT362LostPhoneWithPreviousKey(t *testing.T) {
	r := newLostRig(t)
	reqs := r.win.Releaser
	approveAll(r.win)
	if _, err := r.win.newRecoveryKey(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	r.win.Releaser = reqs
	neu := r.device(r.win).Config.RecoveryRecipient
	wait := r.person(string(r.rec))
	if _, err := r.win.lostPhone(t.Context()); err != nil {
		t.Fatal(err)
	}
	wait()
	dev := r.device(r.win)
	if dev.Config.RecoveryRecipient != neu || !slices.Contains(oldRecoveries(dev), r.recPub) || dev.Recipient() == r.old.Recipient() {
		t.Fatalf("a anterior tomou o lugar da nova: %v", oldRecoveries(dev))
	}
}
