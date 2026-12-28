package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
)

// knownDoor makes the computer of key one that already opened EnvGuard: its
// signing key is known here.
func knownDoor(t *testing.T, app *App, key string) {
	t.Helper()
	dev := mustDevice(t, app)
	d := findDoor(dev, key)
	if d == nil {
		t.Fatal("a chave não foi aprovada aqui")
	}
	d.Signer = "conhecida"
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
}

// building is a vault with a recovery key, this computer and another one.
type building struct {
	app      *App
	tmp      string
	recFile  string
	rec      string
	other    *age.X25519Identity
	otherPub string
}

func newBuilding(t *testing.T) *building {
	t.Helper()
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-predio-1\n")
	approveAll(app)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = os.MkdirAll(filepath.Join(home, "Downloads"), 0o700)
	b := &building{app: app, tmp: tmp, recFile: filepath.Join(t.TempDir(), "rec.txt")}
	mustRun(t, app, 0, "recovery", "create", "--out", b.recFile)
	mustRun(t, app, 0, "init", "--yes")
	b.rec = mustDevice(t, app).Config.RecoveryRecipient
	b.other, b.otherPub = newKey(t)
	mustRun(t, app, 0, "recipients", "add", b.otherPub, "--cofre")
	return b
}

// opensEvery fails unless id reads every value of the vault.
func opensEvery(t *testing.T, app *App, who string, id age.Identity) {
	t.Helper()
	for _, p := range app.homeVault().vaultFiles() {
		enc, _, err := readEnc(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := enc.DecryptAll(id); err != nil {
			t.Errorf("%s não abre %s: %v", who, app.labelOf(p), err)
		}
	}
}

func showCopy(t *testing.T, app *App, path string) error {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return app.recoveryCheckFromHome(data)
}

// T355 (doc 06 §58.8): what is created after a computer has access opens on
// it too: a project, a file sent and an SSH key. One whose access was taken
// stays out.
func TestT355NewRoomsOpenOnEveryDoor(t *testing.T) {
	b := newBuilding(t)
	create := func(name string) {
		t.Helper()
		if _, _, err := b.app.uploadStore(name+".env", []byte("A=EGCAN-355\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := b.app.sshAddKey(mustSSHKey(t), "chave "+name, false); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(t.TempDir(), name)
		_ = os.MkdirAll(dir, 0o700)
		gitT(t, dir, "init", "-q")
		gitT(t, dir, "remote", "add", "origin", "https://github.com/voce/"+name+".git")
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("B=EGCAN-355b\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		chdirTemp(t, dir)
		mustRun(t, b.app, 0, "init", "--yes")
	}
	create("um")
	rec, _ := loadIdentityFile(b.recFile)
	opensEvery(t, b.app, "o outro computador", b.other)
	opensEvery(t, b.app, "a recuperação", rec)

	mustRun(t, b.app, 0, "recipients", "remove", b.otherPub, "--cofre")
	create("dois")
	if n := countWith(b.app.homeVault().vaultFiles(), b.otherPub); n != 0 {
		t.Fatalf("quem perdeu o acesso abre %d arquivos novos", n)
	}
	// Taken out by a version that does not write the decision: the key is
	// still approved here, but it opens nothing any more.
	dev := mustDevice(t, b.app)
	openDoor(dev, b.otherPub, "", 1<<60)
	if err := keystore.Update(b.app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	create("tres")
	if n := countWith(b.app.homeVault().vaultFiles(), b.otherPub); n != 0 {
		t.Fatalf("voltou em %d arquivos novos", n)
	}
}

// T356: files made by a version that left the others out are completed with
// one approval, that says who and which.
func TestT356CompleteTheAccess(t *testing.T) {
	b := newBuilding(t)
	dev := mustDevice(t, b.app)
	seal, err := mustSSHKey(t).Seal([]string{dev.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(b.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile("antiga")))
	_ = os.MkdirAll(filepath.Dir(f), 0o700)
	if err := os.WriteFile(f, seal, 0o600); err != nil {
		t.Fatal(err)
	}
	v := b.app.homeVault().view(nil, nil)
	if len(v.Half) != 2 || v.Half[0].Missing != 1 {
		t.Fatalf("tela: %+v", v.Half)
	}
	reqs := recordRequests(b.app, nil, errors.New("negado"))
	if _, err := b.app.completeDoors(nil); err == nil || countWith([]string{f}, b.otherPub) != 0 {
		t.Fatalf("negado, mudou: %v", err)
	}
	reqs = recordRequests(b.app, testGrant, nil)
	if _, err := b.app.completeDoors(nil); err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 1 || len((*reqs)[0].Access.Add) != 2 || len((*reqs)[0].Files) != 1 {
		t.Fatalf("pedido: %+v", (*reqs)[0].Access)
	}
	opensEvery(t, b.app, "o outro computador", b.other)
	if v := b.app.homeVault().view(nil, nil); len(v.Half) != 0 {
		t.Fatalf("ainda falta: %+v", v.Half)
	}
}

// T357: Criar outra chave only opens a door. The previous one goes on until
// the new copy is shown and opens every file; only then it can be closed.
func TestT357OldRecoveryStaysUntilTested(t *testing.T) {
	b := newBuilding(t)
	old, _ := loadIdentityFile(b.recFile)
	reqs := recordRequests(b.app, testGrant, nil)
	if _, err := b.app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	if acc := (*reqs)[0].Access; len(acc.Leave) != 0 || len(acc.Add) != 1 || len(acc.Stay) != 3 {
		t.Fatalf("aprovação: %+v", acc)
	}
	dev := mustDevice(t, b.app)
	neuFile := dev.Config.RecoveryFile
	neu, _ := loadIdentityFile(neuFile)
	opensEvery(t, b.app, "a anterior", old)
	opensEvery(t, b.app, "a nova", neu)
	if !b.app.homeStatus().OldRecoveryOpens {
		t.Fatal("a tela não diz que a anterior ainda abre")
	}
	if v := b.app.homeVault().view(nil, nil); len(v.Computers) != 2 || len(v.Strangers) != 0 {
		t.Fatalf("a anterior apareceu como computador: %+v", v.Computers)
	}

	n := len(*reqs)
	if _, err := b.app.closeOldRecovery(nil); err == nil || len(*reqs) != n {
		t.Fatalf("fechou, ou pediu aprovação, sem conferir a nova: %v", err)
	}
	if err := showCopy(t, b.app, b.recFile); err == nil {
		t.Fatal("a anterior passou por nova")
	}
	// The new one is right, but a file does not open with it: not tested.
	seal, _ := mustSSHKey(t).Seal([]string{dev.Recipient(), b.rec, b.otherPub})
	f := filepath.Join(b.app.vaultDir(), filepath.FromSlash(sshkeys.EncFile("fora")))
	_ = os.MkdirAll(filepath.Dir(f), 0o700)
	_ = os.WriteFile(f, seal, 0o600)
	if err := showCopy(t, b.app, neuFile); err == nil || !strings.Contains(err.Error(), "Completar") {
		t.Fatalf("conferiu sem abrir tudo: %v", err)
	}
	if _, err := b.app.completeDoors(nil); err != nil {
		t.Fatal(err)
	}
	if err := showCopy(t, b.app, neuFile); err != nil {
		t.Fatal(err)
	}
	if _, err := b.app.closeOldRecovery(nil); err != nil {
		t.Fatal(err)
	}
	if countWith(b.app.homeVault().vaultFiles(), b.rec) != 0 || b.app.homeStatus().OldRecoveryOpens {
		t.Fatal("a anterior ainda abre")
	}
	opensEvery(t, b.app, "a nova", neu)
	opensEvery(t, b.app, "o outro computador", b.other)
	if d := findDoor(mustDevice(t, b.app), b.rec); d == nil || !d.Closed {
		t.Fatal("a decisão não foi guardada")
	}
}

// T358: a failure in the middle leaves the files as they were, and the
// configuration too; before the files change, the new key is already known.
func TestT358FailureInTheMiddle(t *testing.T) {
	dir := t.TempDir()
	a, c := filepath.Join(dir, "a"), filepath.Join(dir, "a", "c") // inside a file
	_ = os.WriteFile(a, []byte("antes"), 0o600)
	if err := writeAll([]string{a, c}, [][]byte{[]byte("antes"), nil}, [][]byte{[]byte("depois"), []byte("x")}); err == nil {
		t.Fatal("não falhou")
	}
	if got, _ := os.ReadFile(a); string(got) != "antes" {
		t.Fatalf("ficou pela metade: %s", got)
	}

	b := newBuilding(t)
	dev := mustDevice(t, b.app)
	files := b.app.homeVault().vaultFiles()
	before := vaultBytes(t, b.app)
	_, k := newKey(t)
	add := func(cur []string) []string { return append(slices.Clone(cur), k) }
	acc := b.app.holders(dev, k)
	seen := false
	code := b.app.reencrypt(dev, nil, "recipients-add", []string{"recipients", "add", k}, files, nil, add,
		accessAdd(acc), func() error {
			seen = vaultBytes(t, b.app) == before
			openDoor(dev, k, "", 1)
			return errors.New("sem espaço")
		})
	if code == 0 || !seen || vaultBytes(t, b.app) != before || findDoor(dev, k) != nil {
		t.Fatalf("código %d, antes dos arquivos %v", code, seen)
	}
	mustRun(t, b.app, 0, "recipients", "add", k, "--cofre")
	if !approvedKey(mustDevice(t, b.app), k) {
		t.Fatal("a chave não ficou guardada")
	}
}

// T359: the last door known to work never closes: neither taking the access
// of this computer nor Remover tudo, unless the person says it is on purpose.
func TestT359LastDoor(t *testing.T) {
	b := newBuilding(t)
	self := mustDevice(t, b.app).Recipient()
	reqs := recordRequests(b.app, testGrant, nil)
	refuse := func(when string) {
		t.Helper()
		mustRun(t, b.app, 1, "recipients", "remove", self, "--cofre")
		if _, err := b.app.planRevoke(mustDevice(t, b.app), false); !errors.Is(err, errLastDoor) {
			t.Fatalf("%s: tirar ao desinstalar: %v", when, err)
		}
		u := newHomeUninstall(b.app)
		if err := u.run(nil, true, false, false); !errors.Is(err, errLastDoor) || !fileExists(b.app.devicePath()) {
			t.Fatalf("%s: remover tudo: %v", when, err)
		}
		if !u.view(nil).LastDoor || len(*reqs) != 0 {
			t.Fatalf("%s: a página não avisa, ou pediu aprovação", when)
		}
	}
	// A recovery key nobody checked, and a computer never seen working.
	refuse("nada conferido")

	knownDoor(t, b.app, b.otherPub)
	if b.app.lastDoor(mustDevice(t, b.app)) {
		t.Fatal("o outro computador já funciona")
	}
	dev := mustDevice(t, b.app)
	findDoor(dev, b.otherPub).Signer = ""
	_ = keystore.Update(b.app.devicePath(), dev)
	refuse("de novo")

	if err := showCopy(t, b.app, b.recFile); err != nil {
		t.Fatal(err)
	}
	if b.app.lastDoor(mustDevice(t, b.app)) {
		t.Fatal("a chave de recuperação foi conferida")
	}
	mustRun(t, b.app, 0, "recipients", "remove", self, "--cofre")
	rec, _ := loadIdentityFile(b.recFile)
	opensEvery(t, b.app, "a recuperação", rec)
}

// T360: the recovery key given in Perdi meu computador goes on opening after
// a new one is made, and is closed as any other.
func TestT360RecoveredKeepsTheKeyGiven(t *testing.T) {
	b := newBuilding(t)
	appB, _, _ := newTestApp(t, t.TempDir())
	appB.VaultPath = b.app.VaultPath
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	approveAll(appB)
	if code := appB.recoverVault(b.recFile, true, b.otherPub); code != 0 {
		t.Fatal("não recuperou")
	}
	given, _ := loadIdentityFile(b.recFile)
	opensEvery(t, appB, "a chave dada", given)
	dev := mustDevice(t, appB)
	if dev.Config.RecoveryRecipient == b.rec || !slices.Equal(oldRecoveries(dev), []string{b.rec}) {
		t.Fatalf("anteriores: %v", oldRecoveries(dev))
	}
	if err := showCopy(t, appB, dev.Config.RecoveryFile); err != nil {
		t.Fatal(err)
	}
	if _, err := appB.closeOldRecovery(nil); err != nil {
		t.Fatal(err)
	}
	if countWith(appB.homeVault().vaultFiles(), b.rec) != 0 {
		t.Fatal("a chave dada ainda abre")
	}
}

func accessAdd(h []request.Holder) *request.Access { return &request.Access{Add: h} }
