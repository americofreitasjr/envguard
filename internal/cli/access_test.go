package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// twoComputers is a vault with two computers that know each other: A, who
// made the recovery key rec, and B. Both see the same folder, as after a sync.
func twoComputers(t *testing.T) (a, b *App, rec string) {
	t.Helper()
	x := newBuilding(t)
	a = x.app
	b, _, _ = newTestApp(t, t.TempDir())
	b.VaultPath = a.VaultPath
	approveAll(b)
	mustRun(t, b, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, a, 0, "recipients", "add", mustDevice(t, b).Recipient(), "--cofre")
	a.publishRecovery(mustDevice(t, a))
	b.homeVault().view(nil, nil)
	if _, err := b.confer(nil, []string{x.rec, x.otherPub, mustDevice(t, a).Recipient()}); err != nil {
		t.Fatal(err)
	}
	signs := func(app *App) string {
		k, ok := mustDevice(t, app).SignPrivate()
		if !ok {
			t.Fatal("sem chave de assinatura")
		}
		return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
	}
	for _, p := range [][2]*App{{a, b}, {b, a}} { // what the project registry tells
		dev := mustDevice(t, p[0])
		findDoor(dev, mustDevice(t, p[1]).Recipient()).Signer = signs(p[1])
		if err := keystore.Update(p[0].devicePath(), dev); err != nil {
			t.Fatal(err)
		}
	}
	return a, b, x.rec
}

func listed(v homepage.VaultView, key string) *homepage.Computer {
	for i := range v.Computers {
		if v.Computers[i].Key == key {
			return &v.Computers[i]
		}
	}
	return nil
}

// T456 (doc 06 §70): the other computer learns which key is the recovery key,
// and the previous one: neither is listed as a computer, neither can be taken
// out as one, and only the previous one is closed.
func TestT456RecoveryToldToTheOther(t *testing.T) {
	a, b, old := twoComputers(t)
	if _, err := a.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	neu := mustDevice(t, a).Config.RecoveryRecipient
	v := b.homeVault().view(nil, nil)
	if listed(v, neu) != nil || listed(v, old) != nil || len(v.Strangers) != 0 {
		t.Fatalf("recuperação na lista de computadores: %+v %+v", v.Computers, v.Strangers)
	}
	dev := mustDevice(t, b)
	if dev.Config.RecoveryRecipient != neu || !slices.Equal(oldRecoveries(dev), []string{old}) {
		t.Fatalf("atual %s, anteriores %v", dev.Config.RecoveryRecipient, oldRecoveries(dev))
	}
	if !v.OldRecovery || v.RecoveryHere {
		t.Fatal("o Cofre não diz que a anterior ainda abre")
	}
	// Pairing another phone with the new one waits for the person here.
	if dev.Config.RecoveryTrusted == neu || dev.Config.RecoveryChecked == neu {
		t.Fatal("a chave nova passou por conferida neste computador")
	}
	// A computer that is behind does not bring the previous one back, nor
	// speaks of a key it only heard of.
	said := loadComputerNames(b.VaultPath)[recoveryNoteEntry]
	if err := b.saveDoors(mustDevice(t, b), neu); err != nil || loadComputerNames(b.VaultPath)[recoveryNoteEntry] != said {
		t.Fatalf("quem só soube da chave assinou por cima: %v", err)
	}
	devA := mustDevice(t, a)
	late := recoveryNote{Key: old, At: time.Now().UnixMilli() + 1000, By: mustDevice(t, b).Recipient()}
	k, _ := mustDevice(t, b).SignPrivate()
	late.Sig = ed25519.Sign(k, late.message())
	s, _ := json.Marshal(late)
	if learnRecovery(devA, map[string]string{recoveryNoteEntry: string(s)}, late.At+1) || devA.Config.RecoveryRecipient != neu {
		t.Fatal("um computador atrasado trouxe a chave anterior de volta")
	}
	n := recordRequests(b, testGrant, nil)
	if _, err := b.homeVault().revoke(nil, neu); !errors.Is(err, errRecoveryKey) {
		t.Errorf("tirou a nova: %v", err)
	}
	if _, err := b.homeVault().revoke(nil, old); !errors.Is(err, errOldRecovery) {
		t.Errorf("tirou a anterior: %v", err)
	}
	mustRun(t, b, 1, "recipients", "remove", old, "--cofre")
	if _, err := b.closeOldRecovery(nil); err == nil || len(*n) != 0 {
		t.Errorf("fechou sem conferir: %v, %d pedidos", err, len(*n))
	}

	file := mustDevice(t, a).Config.RecoveryFile
	if v := a.homeVault().view(nil, nil); !v.OldRecovery || !v.RecoveryHere {
		t.Error("quem criou a nova não vê o aviso")
	}
	if err := showCopy(t, a, file); err != nil {
		t.Fatal(err)
	}
	if _, err := a.closeOldRecovery(nil); err != nil {
		t.Fatal(err)
	}
	v = b.homeVault().view(nil, nil)
	if v.OldRecovery || listed(v, neu) != nil || mustDevice(t, b).Config.RecoveryRecipient != neu {
		t.Fatalf("depois de fechar: %+v", v)
	}
}

// T457 (doc 06 §70, R60): the note is believed only from a computer approved
// here, whole, and not older than a decision of this one; it approves no key,
// and never hides a computer. Without proof, the key stays on the list.
func TestT457RecoveryNoteRules(t *testing.T) {
	a, b, old := twoComputers(t)
	repo := &vault.Repo{Dir: b.VaultPath}
	put := func(text string) {
		b.updateNames(repo, func(n map[string]string) { n[recoveryNoteEntry] = text })
	}
	note := func(by *keystore.Device, key string, olds ...string) recoveryNote {
		k, _ := by.SignPrivate()
		n := recoveryNote{Key: key, Old: olds, At: time.Now().UnixMilli() + 1000, By: by.Recipient()}
		n.Sig = ed25519.Sign(k, n.message())
		return n
	}
	text := func(n recoveryNote) string { s, _ := json.Marshal(n); return string(s) }
	current := func() string {
		b.learnDoors(mustDevice(t, b))
		return mustDevice(t, b).Config.RecoveryRecipient
	}
	devA := mustDevice(t, a)
	_, third := newKey(t)
	mustRun(t, a, 0, "recipients", "add", third, "--cofre") // open for B too

	eve, _ := keystore.New(keystore.Config{})
	put(text(note(eve, third)))
	if current() != old {
		t.Fatal("aceitou a nota de quem não foi aprovado")
	}
	n := note(eve, third)
	n.By = devA.Recipient()
	put(text(n))
	if current() != old {
		t.Fatal("aceitou a assinatura de outro")
	}
	for i, change := range []func(*recoveryNote){
		func(n *recoveryNote) { n.Key = third }, func(n *recoveryNote) { n.Old = []string{third} }, func(n *recoveryNote) { n.At++ },
	} {
		n := note(devA, old)
		change(&n)
		if by := findDoor(mustDevice(t, b), devA.Recipient()); signedBy(by.Signer, n.message(), n.Sig) {
			t.Errorf("mudança %d não quebra a assinatura", i)
		}
	}
	_, nobody := newKey(t)
	put(text(note(devA, nobody)))
	if current() != old || approvedKey(mustDevice(t, b), nobody) {
		t.Fatal("a nota aprovou uma chave")
	}
	put(text(note(devA, mustDevice(t, b).Recipient(), devA.Recipient())))
	if v := b.homeVault().view(nil, nil); current() != old || listed(v, devA.Recipient()) == nil {
		t.Fatal("a nota escondeu um computador")
	}
	future := recoveryNote{Key: third, At: time.Now().Add(48 * time.Hour).UnixMilli(), By: devA.Recipient()}
	k, _ := devA.SignPrivate()
	future.Sig = ed25519.Sign(k, future.message())
	put(text(future))
	if current() != old {
		t.Fatal("aceitou uma nota do futuro")
	}
	// No proof: listed, without a name, and the page warns.
	put("")
	c := listed(b.homeVault().view(nil, nil), third)
	if c == nil || !c.MaybeRecovery() {
		t.Fatalf("a chave sem nome não tem o aviso: %+v", c)
	}
	// A newer decision made here wins over the note.
	n = note(devA, third)
	n.At = 1
	n.Sig = ed25519.Sign(k, n.message())
	put(text(n))
	if current() != old {
		t.Fatal("uma nota antiga trocou a chave de recuperação")
	}
}

// T458 (doc 06 §70): without access, nothing is asked: the message says why,
// when proved, and what to do; never the text of the library.
func TestT458NoAccess(t *testing.T) {
	a, b, _ := twoComputers(t)
	pub := mustDevice(t, b).Recipient()
	reqs := recordRequests(b, testGrant, nil)
	file := b.homeVault().vaultFiles()[0]
	say := func(want ...string) {
		t.Helper()
		out := b.Stdout.(*bytes.Buffer)
		ops := map[string]func() string{
			"run":  func() string { out.Reset(); mustRun(t, b, 1, "run", "-f", file, "--", "node"); return out.String() },
			"edit": func() string { out.Reset(); mustRun(t, b, 1, "edit", "-f", file); return out.String() },
			"baixar": func() string {
				_, err := b.exportFiles(context.Background(), opExport, []string{file}, originHome)
				if err == nil {
					t.Fatal("baixou")
				}
				return err.Error()
			},
		}
		for op, do := range ops {
			s := do()
			for _, w := range append(want, "api · ", "Dar acesso a outro computador") {
				if !strings.Contains(s, w) {
					t.Errorf("%s: falta %q em %q", op, w, s)
				}
			}
			if strings.Contains(s, "identity") || strings.Contains(s, "falta conferir") {
				t.Errorf("%s: %q", op, s)
			}
		}
		if len(*reqs) != 0 {
			t.Fatalf("pediu %d aprovações", len(*reqs))
		}
	}
	b.Exec = func([]string, []string) (int, error) { t.Fatal("rodou"); return 0, nil }
	mustRun(t, a, 0, "recipients", "remove", pub, "--cofre")
	today := time.Now().Format("02/01/2006")
	say("não abre mais", "foi tirado em "+today)
	if v := b.homeVault().view(nil, nil); v.LostAt != today || v.NoAccess == 0 {
		t.Fatalf("Cofre: %q %d", v.LostAt, v.NoAccess)
	}
	// The note changed by someone else proves nothing.
	b.updateNames(&vault.Repo{Dir: b.VaultPath}, func(n map[string]string) {
		n[doorEntry+pub] = strings.Replace(n[doorEntry+pub], `"em":1`, `"em":2`, 1)
	})
	say("não tem acesso a", "sincronize aqui")
	if v := b.homeVault().view(nil, nil); v.LostAt != "" {
		t.Fatal("acreditou numa nota alterada")
	}
	// Access given again: nothing about the past.
	mustRun(t, a, 0, "recipients", "add", pub, "--cofre")
	if v := b.homeVault().view(nil, nil); v.LostAt != "" || v.NoAccess != 0 {
		t.Fatalf("depois de dar de novo: %+v", v)
	}
}

// T459 (doc 06 §70): the list says that this computer opens the file, but the
// values do not open: it was changed outside EnvGuard.
func TestT459ChangedOutside(t *testing.T) {
	x := newBuilding(t)
	app := x.app
	file := app.homeVault().vaultFiles()[0]
	enc, _, err := readEnc(file)
	if err != nil {
		t.Fatal(err)
	}
	list := enc.Recipients
	self, _ := mustDevice(t, app).AgeIdentity()
	if err := enc.Reencrypt(self, []string{x.otherPub}); err != nil {
		t.Fatal(err)
	}
	enc.Recipients = list
	if err := os.WriteFile(file, enc.MarshalEnc(), 0o600); err != nil {
		t.Fatal(err)
	}
	out := app.Stdout.(*bytes.Buffer)
	out.Reset()
	app.Exec = func([]string, []string) (int, error) { t.Fatal("rodou"); return 0, nil }
	mustRun(t, app, 1, "run", "-f", file, "--", "node")
	audited, _ := os.ReadFile(filepath.Clean(app.AuditPath))
	for name, s := range map[string]string{"terminal": out.String(), "auditoria": string(audited)} {
		if !strings.Contains(s, "alterado fora do EnvGuard") || strings.Contains(s, "identity did not") || strings.Contains(s, "EGCAN") {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// T460 (doc 06 §70): a computer that changes its own key signs the note
// again, so who did not see it yet still learns it.
func TestT460NoteFollowsTheKey(t *testing.T) {
	a, b, _ := twoComputers(t)
	if _, err := a.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, a)
	neu := dev.Config.RecoveryRecipient
	next, err := dev.Renew()
	if err != nil {
		t.Fatal(err)
	}
	next.SignKey, next.Replaced = dev.SignKey, dev.Recipient()
	a.finishPhoneSwap(next)
	b.learnDoors(mustDevice(t, b))
	if got := mustDevice(t, b); got.Config.RecoveryRecipient != neu || !approvedKey(got, next.Recipient()) {
		t.Fatal("a nota se perdeu com a troca da chave do computador")
	}
}
