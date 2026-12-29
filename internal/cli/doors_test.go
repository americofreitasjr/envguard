package cli

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// approvedRecovery is writeRecovery as the setup does it: the key is approved.
func (a *App) approvedRecovery(dev *keystore.Device, path string) (string, error) {
	pub, err := a.writeRecovery(dev, path)
	if err != nil {
		return "", err
	}
	dev.Config.RecoveryTrusted = pub
	return pub, keystore.Update(a.devicePath(), dev)
}

// intrude writes key in the list of every vault file, as whoever can write to
// the repository does: the values stay as they were.
func intrude(t *testing.T, app *App, keys ...string) {
	t.Helper()
	for _, p := range app.homeVault().vaultFiles() {
		enc, _, err := readEnc(p)
		if err != nil {
			t.Fatal(err)
		}
		enc.Recipients = append(enc.Recipients, keys...)
		if err := os.WriteFile(p, enc.MarshalEnc(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := app.vaultRepo(app.loadDeviceQuiet())
	if err := repo.Commit("de fora", repo.Files()); err != nil {
		t.Fatal(err)
	}
}

func newKey(t *testing.T) (*age.X25519Identity, string) {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id, id.Recipient().String()
}

// opensValue says whether id reads some value of the files.
func opensValue(t *testing.T, files []string, id age.Identity) bool {
	t.Helper()
	for _, p := range files {
		enc, _, err := readEnc(p)
		if err != nil {
			t.Fatal(err)
		}
		if kvs, err := enc.DecryptAll(id); err == nil && len(kvs) > 0 {
			return true
		}
	}
	return false
}

func vaultBytes(t *testing.T, app *App) string {
	t.Helper()
	var b bytes.Buffer
	for _, p := range app.homeVault().vaultFiles() {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
	}
	return b.String()
}

// T343 (R60, doc 06 §58): a key written in the list of the files by someone
// else receives nothing, whatever the operation; none asks for an approval,
// and running a command goes on.
func TestT343StrangerGetsNothing(t *testing.T) {
	const canary = "EGCAN-343a00bb11cc22dd"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	mustRun(t, app, 0, "recovery", "create", "--out", filepath.Join(t.TempDir(), "rec.txt"))
	mustRun(t, app, 0, "init", "--yes")
	_, other := newKey(t)
	mustRun(t, app, 0, "recipients", "add", other, "--cofre")
	h := app.homeVault()
	if v := h.view(nil, nil); len(v.Strangers) != 0 || !v.Checked {
		t.Fatalf("antes: %+v", v.Strangers)
	}
	if _, err := h.a.sshAddKey(mustSSHKey(t), "homelab", false); err != nil {
		t.Fatal(err)
	}

	id, pub := newKey(t)
	intrude(t, app, pub)
	files := h.vaultFiles()
	env := files[slices.IndexFunc(files, func(p string) bool { return strings.HasSuffix(p, ".env.enc") })]
	before := vaultBytes(t, app)
	reqs := recordRequests(app, testGrant, nil)
	_, third := newKey(t)

	refused := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "não aprovou") || !strings.Contains(err.Error(), "Ver e resolver") {
			t.Errorf("%s: %v", name, err)
		}
	}
	out := func() error { return errors.New(app.Stdout.(*bytes.Buffer).String()) }
	run := func(name string, args ...string) {
		t.Helper()
		app.Stdout.(*bytes.Buffer).Reset()
		if code := app.Main(args); code == 0 {
			t.Errorf("%s passou", name)
		}
		refused(name, out())
	}
	run("editar", "edit")
	run("dar acesso", "recipients", "add", third, "--cofre")
	run("tirar outro", "recipients", "remove", other, "--cofre")
	_ = os.WriteFile(filepath.Join(tmp, ".env"), []byte("OUTRA=EGCAN-343b\n"), 0o600)
	run("juntar", "encrypt", "--yes")
	_ = os.Remove(filepath.Join(tmp, ".env"))

	t.Setenv("HOME", t.TempDir())
	app.Stdout.(*bytes.Buffer).Reset()
	if _, err := app.newRecoveryKey(t.TempDir()); err == nil {
		t.Error("criar outra chave passou")
	}
	refused("criar outra", out())
	_, err := h.grant(nil, third, "Outro")
	refused("dar acesso pela janela", err)
	_, err = app.rotateFiles(t.Context(), []string{env})
	refused("trocar as chaves", err)
	_, err = app.planRevoke(mustDevice(t, app), false)
	refused("desinstalar", err)
	refused("WSL", app.grantToForTest(third, files))
	if len(*reqs) != 0 {
		t.Errorf("pediu %d aprovações", len(*reqs))
	}
	if vaultBytes(t, app) != before {
		t.Error("um arquivo mudou")
	}
	if opensValue(t, files, id) {
		t.Fatal("a chave de fora abriu um valor")
	}

	var got []string
	app.Exec = func(_, e []string) (int, error) { got = e; return 0, nil }
	mustRun(t, app, 0, "run", "--", "node")
	if !envContains(got, "SECRET", canary) {
		t.Fatal("usar os segredos parou")
	}
}

func mustSSHKey(t *testing.T) *sshkeys.Private {
	t.Helper()
	k, err := sshkeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// grantToForTest is the grant of the WSL, with files already approved.
func (a *App) grantToForTest(pub string, files []string) error {
	dev := a.loadDeviceQuiet()
	enc, _, err := readEnc(files[0])
	if err != nil {
		return err
	}
	id, _ := dev.AgeIdentity()
	return a.reencryptTo(dev, enc, id, append(slices.Clone(enc.Recipients), pub), pub)
}

// T344: the only functions that turn a list of keys into an encrypted file are
// the ones that check who was approved.
func TestT344EveryEncryptionPassesTheDoors(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	raw := regexp.MustCompile(`envfile\.ParseRecipients\(|\.Reencrypt\(|age\.Encrypt\(|\.EncryptAll\(`)
	allowed := map[string]int{"doors.go": 2}
	found := map[string]int{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range raw.FindAllString(string(data), -1) {
			if m == ".EncryptAll(" || m == "age.Encrypt(" {
				// It takes recipients already checked by recipientsOf.
				if !strings.Contains(string(data), "a.recipientsOf(") {
					t.Errorf("%s cifra sem recipientsOf", f)
				}
				continue
			}
			found[f]++
		}
		if strings.Contains(string(data), "safefiles.Seal(") {
			// A secure file goes to the keys of newFileKeys, checked there.
			if !strings.Contains(string(data), "a.newFileKeys(") {
				t.Errorf("%s: safefiles.Seal sem newFileKeys", f)
			}
			continue
		}
		if n := strings.Count(string(data), ".Seal("); n > 0 && strings.Count(string(data), "checkDoors(") < 1 {
			t.Errorf("%s: Seal sem checkDoors", f)
		}
	}
	for f, n := range found {
		if n > allowed[f] {
			t.Errorf("%s cifra por fora de doors.go (%d)", f, n)
		}
	}
	if found["doors.go"] != 2 {
		t.Errorf("doors.go: %v", found)
	}
}

// T345: a computer from before this version checks once who has access: what
// the person marks is approved, nothing changes in the files, and the rest is
// shown to be taken out. "É meu" takes only a key that is waiting.
func TestT345Confer(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-345a\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	_, mine := newKey(t)
	_, bad := newKey(t)
	intrude(t, app, mine, bad)
	app.updateNames(&vault.Repo{Dir: app.VaultPath}, func(n map[string]string) { n[bad] = "NOTE-ANA" }) // a false name
	h := app.homeVault()
	v := h.view(nil, nil)
	if len(v.Strangers) != 2 || v.Checked {
		t.Fatalf("%+v", v)
	}
	app.Stdout.(*bytes.Buffer).Reset()
	mustRun(t, app, 1, "edit")
	if s := app.Stdout.(*bytes.Buffer).String(); !strings.Contains(s, "Conferir quem tem acesso") {
		t.Fatalf("editar sem conferir: %s", s)
	}
	reqs := recordRequests(app, testGrant, nil)
	before := vaultBytes(t, app)
	_, unknown := newKey(t)
	if _, err := app.confer(nil, []string{unknown}); err == nil || len(*reqs) != 0 {
		t.Fatalf("aceitou uma chave que não esperava: %v", err)
	}
	if _, err := app.confer(nil, []string{mine}); err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 1 || len((*reqs)[0].Access.Stay) != 1 || (*reqs)[0].Access.Stay[0].Key != mine {
		t.Fatalf("a aprovação não mostra a chave: %+v", (*reqs)[0].Access)
	}
	if vaultBytes(t, app) != before {
		t.Fatal("conferir mudou um arquivo")
	}
	v = h.view(nil, nil)
	if len(v.Strangers) != 1 || v.Strangers[0].Key != bad || !v.Checked {
		t.Fatalf("depois: %+v", v.Strangers)
	}
	// Dar acesso, with the key named as the person typed it.
	if _, err := h.revoke(nil, bad); err != nil {
		t.Fatal(err)
	}
	if v = h.view(nil, nil); len(v.Strangers) != 0 || countWith(h.vaultFiles(), mine) != 1 {
		t.Fatalf("sobrou: %+v", v.Strangers)
	}
	mustRun(t, app, 0, "recipients", "add", unknown, "--cofre", "--nome", "Notebook")
	acc := (*reqs)[len(*reqs)-1].Access
	if len(acc.Add) != 1 || acc.Add[0].Name != "Notebook" || acc.Add[0].Key != unknown || len(acc.Stay) != 2 {
		t.Fatalf("dar acesso: %+v", acc)
	}

	// Denied: nothing is approved.
	_, late := newKey(t)
	intrude(t, app, late)
	app.Releaser = countingReleaser(new(int), errors.New("negado"))
	_, _ = app.confer(nil, []string{late})
	if approvedKey(mustDevice(t, app), late) {
		t.Fatal("aprovou uma conferência negada")
	}
}

// T346: taking a strange key out takes all of them out at once, says which
// files they could open, and does not let them come back.
func TestT346RemoveAllStrangers(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-346a\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	h := app.homeVault()
	h.view(nil, nil)
	_, a := newKey(t)
	_, b := newKey(t)
	intrude(t, app, a, b)
	reqs := recordRequests(app, testGrant, nil)
	msg, err := h.revoke(nil, a)
	if err != nil || !strings.Contains(msg, "api") || !strings.Contains(msg, "quem pode escrever") {
		t.Fatalf("%q %v", msg, err)
	}
	if len(*reqs) != 1 || len((*reqs)[0].Access.Leave) != 2 {
		t.Fatalf("aprovação: %+v", (*reqs)[0].Access)
	}
	if n := countWith(h.vaultFiles(), a) + countWith(h.vaultFiles(), b); n != 0 {
		t.Fatalf("%d ficaram", n)
	}
	intrude(t, app, a)
	if v := h.view(nil, nil); len(v.Strangers) != 1 {
		t.Fatal("a chave tirada voltou sem aviso")
	}
}

// T347: what another computer signs is believed only when the person approved
// that computer here and its signing key is known; a newer decision wins.
func TestT347SignedNotes(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-347a\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	b, _ := keystore.New(keystore.Config{})
	eve, _ := keystore.New(keystore.Config{})
	_, c := newKey(t)
	repo := &vault.Repo{Dir: app.VaultPath}
	signer := func(d *keystore.Device) string {
		k, _ := d.SignPrivate()
		return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
	}
	write := func(by *keystore.Device, n doorNote) {
		t.Helper()
		s, ok := signNote(by, n)
		if !ok {
			t.Fatal("sem assinatura")
		}
		app.updateNames(repo, func(names map[string]string) { names[doorEntry+n.Key] = s })
	}
	known := func(key string) bool {
		dev := mustDevice(t, app)
		app.learnDoors(dev)
		return approvedKey(mustDevice(t, app), key)
	}
	dev := mustDevice(t, app)
	openDoor(dev, b.Recipient(), signer(b), 1000)
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}

	write(eve, doorNote{Act: noteOpen, Key: c, At: 2000})
	if known(c) {
		t.Fatal("aceitou a nota de quem não foi aprovado")
	}
	write(eve, doorNote{Act: noteOpen, Key: c, At: 2000, By: b.Recipient()})
	if known(c) {
		t.Fatal("aceitou a nota com a assinatura errada")
	}
	write(b, doorNote{Act: noteOpen, Key: c, At: 2000})
	if !known(c) {
		t.Fatal("não aceitou a nota de um computador aprovado")
	}
	// The signature covers every field.
	var n doorNote
	_ = json.Unmarshal([]byte(loadComputerNames(app.VaultPath)[doorEntry+c]), &n)
	for i, change := range []func(*doorNote){
		func(n *doorNote) { n.Act = noteClose }, func(n *doorNote) { n.Key = b.Recipient() },
		func(n *doorNote) { n.At++ }, func(n *doorNote) { n.From = c }, func(n *doorNote) { n.By = eve.Recipient() },
	} {
		x := n
		change(&x)
		if noteOK(signer(b), &x) {
			t.Errorf("mudança %d não quebra a assinatura", i)
		}
	}
	old := loadComputerNames(app.VaultPath)[doorEntry+c]
	write(b, doorNote{Act: noteClose, Key: c, At: 3000})
	if known(c) {
		t.Fatal("a saída não valeu")
	}
	app.updateNames(repo, func(names map[string]string) { names[doorEntry+c] = old })
	if known(c) {
		t.Fatal("uma nota antiga trouxe a chave de volta")
	}
	// Perdi o celular on the other computer: the same signature, another key.
	b2, _ := b.Renew()
	b2.SignKey = b.SignKey
	write(b, doorNote{Act: noteChange, Key: b2.Recipient(), From: b.Recipient(), At: 4000})
	if !known(b2.Recipient()) || known(b.Recipient()) {
		t.Fatal("a troca de chave do outro computador não valeu")
	}
	if d := findDoor(mustDevice(t, app), b2.Recipient()); d.Signer != signer(b) {
		t.Fatal("a chave nova ficou sem a assinatura")
	}
	// Nor from the future, nor from a computer already taken out.
	_, f := newKey(t)
	write(b2, doorNote{Act: noteOpen, Key: f, At: time.Now().Add(48 * time.Hour).UnixMilli()})
	if known(f) {
		t.Fatal("aceitou uma nota do futuro")
	}
	dev = mustDevice(t, app)
	closeDoor(dev, b2.Recipient(), 6000)
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	write(b2, doorNote{Act: noteOpen, Key: f, At: 7000})
	if known(f) {
		t.Fatal("aceitou a nota de um computador que perdeu o acesso")
	}
	openDoor(dev, b2.Recipient(), "", 8000)
	_ = keystore.Update(app.devicePath(), dev)
	// A note never closes this computer's own access.
	self := mustDevice(t, app).Recipient()
	write(b2, doorNote{Act: noteClose, Key: self, At: time.Now().UnixMilli()})
	if !known(self) {
		t.Fatal("outro computador fechou este")
	}
}

// T348: "Perdi meu computador": the ones the person marked stay; the lost one
// and any other stop opening the files, and the approval shows both lists.
func TestT348RecoveryKeepsTheChosen(t *testing.T) {
	for _, rotate := range []bool{false, true} {
		app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-348a\n")
		approveAll(app)
		rec := filepath.Join(t.TempDir(), "rec.txt")
		mustRun(t, app, 0, "recovery", "create", "--out", rec)
		mustRun(t, app, 0, "init", "--yes")
		lost := mustDevice(t, app).Recipient()
		kept, keptPub := newKey(t)
		mustRun(t, app, 0, "recipients", "add", keptPub, "--cofre")

		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		_ = os.MkdirAll(filepath.Join(home, "Downloads"), 0o700)
		appB, _, _ := newTestApp(t, t.TempDir())
		appB.VaultPath = app.VaultPath
		mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
		reqs := recordRequests(appB, testGrant, nil)
		if code := appB.recoverVault(rec, rotate, keptPub); code != 0 {
			t.Fatal("não recuperou")
		}
		acc := (*reqs)[0].Access
		if acc.Leave[0].Key != lost || acc.Stay[0].Key != keptPub {
			t.Fatalf("aprovação: %+v", acc)
		}
		files := app.homeVault().vaultFiles()
		if countWith(files, lost) != 0 || !opensValue(t, files, kept) {
			t.Fatal("ficou quem devia sair ou saiu quem devia ficar")
		}
		if v := appB.homeVault().view(nil, nil); len(v.Strangers) != 0 || !v.Checked {
			t.Fatalf("pede conferência depois de recuperar: %+v", v.Strangers)
		}
	}
}

// T349: the WSL uses the list of Windows, and does not decide by itself.
func TestT349WSLUsesWindowsList(t *testing.T) {
	dev, _ := keystore.New(keystore.Config{})
	_, a := newKey(t)
	_, rec := newKey(t)
	openDoor(dev, a, "assinatura", 10)
	dev.DoorsSeen = true
	dev.Config.RecoveryRecipient = rec
	x := annexConfigOf(dev)
	if len(x.Doors) != 1 || x.Doors[0].Key != a || x.Doors[0].Signer != "" || !x.DoorsSeen {
		t.Fatalf("%+v", x.Doors)
	}
	if x.RecoveryRecipient != "" {
		t.Fatal("mandou ao WSL uma chave de recuperação não conferida")
	}
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-349a\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	d := mustDevice(t, app)
	d.Annex, d.DoorsSeen = &keystore.Annex{}, true
	if err := keystore.Save(app.devicePath()+"-w", d); err != nil {
		t.Fatal(err)
	}
	app.DevicePath += "-w"
	intrude(t, app, a)
	if _, err := app.confer(nil, []string{a}); err == nil {
		t.Fatal("conferiu no WSL")
	}
	if _, err := app.homeVault().revoke(nil, a); err == nil || !strings.Contains(err.Error(), "Windows") {
		t.Fatalf("tirou no WSL: %v", err)
	}
}

// T350: a recovery key is only made with the approval: a program could make
// one for itself, and everything protected later would open with it.
func TestT350RecoveryAsksApproval(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-350a\n")
	t.Setenv("HOME", t.TempDir())
	app.Releaser = countingReleaser(new(int), errors.New("negado"))
	f := filepath.Join(t.TempDir(), "rec.txt")
	if code := app.Main([]string{"recovery", "create", "--out", f}); code == 0 || fileExists(f) {
		t.Fatal("criou sem aprovação")
	}
	if _, err := app.newRecoveryKey(t.TempDir()); err == nil {
		t.Fatal("criou pela janela sem aprovação")
	}
	if rec := mustDevice(t, app).Config.RecoveryRecipient; rec != "" {
		t.Fatal("a chave ficou registrada")
	}
	// One made by an older version, without approval, waits to be checked.
	dev := mustDevice(t, app)
	if _, err := app.writeRecovery(dev, f); err != nil {
		t.Fatal(err)
	}
	approveAll(app)
	if code := app.Main([]string{"init", "--yes"}); code == 0 || !fileExists(".env") {
		t.Fatal("protegeu também para uma chave não conferida")
	}
	h := app.homeVault()
	_ = app.vaultRepo(dev).Ensure()
	if v := h.view(nil, nil); len(v.Strangers) != 1 || !v.Strangers[0].Recovery {
		t.Fatalf("%+v", v.Strangers)
	}
	if _, err := h.revoke(nil, dev.Config.RecoveryRecipient); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--yes")
	if n := len(fileRecipients(t, h.vaultFiles()[0])); n != 1 {
		t.Fatalf("%d chaves", n)
	}
}

// T351: Perdi o celular leaves the key nobody approved out, and says so before
// the recovery key is pasted.
func TestT351LostPhoneLeavesStrangerOut(t *testing.T) {
	r := newLostRig(t)
	dev := r.device(r.win)
	id, pub := newKey(t)
	intrude(t, r.win, pub)
	seen := r.person(string(r.rec))
	if _, err := r.win.lostPhoneFromHome(nil); err != nil {
		t.Fatal(err)
	}
	if page := strings.Join(seen(), "\n"); !strings.Contains(page, "Perde o acesso") || !strings.Contains(page, pub[len(pub)-6:]) {
		t.Fatal("a página não diz quem perde o acesso")
	}
	files := r.win.homeVault().vaultFiles()
	if countWith(files, pub) != 0 || opensValue(t, files, id) {
		t.Fatal("a chave de fora ficou")
	}
	// The others learn the new key from the signed note.
	now := r.device(r.win)
	var n doorNote
	if err := json.Unmarshal([]byte(loadComputerNames(r.win.VaultPath)[doorEntry+now.Recipient()]), &n); err != nil {
		t.Fatal(err)
	}
	k, _ := dev.SignPrivate()
	if n.Act != noteChange || n.From != dev.Recipient() || !noteOK(base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)), &n) {
		t.Fatalf("nota da troca: %+v", n)
	}
}

// The list survives the merge of the vault by an older version, which knows
// only names: every entry is text.
func TestT352NotesAreText(t *testing.T) {
	dev, _ := keystore.New(keystore.Config{})
	_, a := newKey(t)
	openDoor(dev, a, "", 5)
	names := map[string]string{}
	putNote(dev, names, a)
	data, _ := json.Marshal(names)
	var old map[string]string
	if err := json.Unmarshal(data, &old); err != nil || len(old) != 1 {
		t.Fatalf("%v %v", old, err)
	}
	if bytes.Contains(data, []byte(dev.Identity)) || bytes.Contains(data, []byte(dev.SignKey)) {
		t.Fatal("chave secreta na lista")
	}
}
