package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/setup"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
)

// Perdi o celular (doc 06 §46): with the phones as the only method, whoever
// lost the key in them approves nothing. This computer gets a new age key,
// which only the recovery key can put in the vault files; the configuration
// goes on with that key and the new phone alone. The old key of the computer
// proves nothing here: without the recovery key, nothing changes (R53).
//
// The change survives an interruption at any point. Three steps, marked in
// the device file by public keys only:
//
//  1. Replacing = new key: the files get the new key, besides the old one.
//     Interrupted here, the old configuration is whole; the new key, which
//     existed only in memory, leaves the files (undoPhoneSwap).
//  2. The device file is replaced, atomically, by the new one, with
//     Replaced = old key.
//  3. The old key leaves the files, the registry and the names. Interrupted
//     here, the next start ends it (finishPhoneSwap).

// lostPhoneTime is how long the page waits for the recovery key: the person
// may still have to find it.
const lostPhoneTime = 10 * time.Minute

// phonesOnly: the phones are the only way to approve on this computer. In a
// WSL that follows Windows, the phones change there.
func phonesOnly(dev *keystore.Device) bool {
	c := dev.Config
	return dev.Annex == nil && c.Method == keystore.MethodPhone && len(c.Phones) > 0 && len(c.Passkeys) == 0
}

// lostPhoneFromHome is Perdi o celular on Configuração, in the home's window.
func (a *App) lostPhoneFromHome(w *homepage.Window) (string, error) {
	return a.withHomeWindow(w, "", "o celular não foi trocado", func(b *App) int {
		msg, err := b.lostPhone(b.baseCtx())
		if errors.Is(err, release.ErrPairingCanceled) {
			b.lend.setResult("Cancelado. Nada mudou.")
			return 0
		}
		if err != nil {
			fmt.Fprintf(b.stderr(), "erro: o celular não foi trocado: %v\n", err)
			return 1
		}
		b.lend.setResult(msg)
		return 0
	})
}

// lostPhoneHook is release.Passkey.Lost: Perdi o celular on the page that
// waits for the phone. The request ends either way: it was made with the key
// this computer had.
func (a *App) lostPhoneHook() func(context.Context) error {
	dev := a.loadDeviceQuiet()
	if dev == nil || !phonesOnly(dev) {
		return nil
	}
	return func(ctx context.Context) error {
		_, err := a.lostPhone(ctx)
		switch {
		case errors.Is(err, release.ErrPairingCanceled):
			return &release.DenyError{Reason: "a troca do celular foi cancelada"}
		case err != nil:
			return &release.DenyError{Reason: "o celular não foi trocado: " + strings.TrimSuffix(err.Error(), ".")}
		}
		return &release.DenyError{Reason: "o celular foi trocado e já aprova; faça o pedido de novo"}
	}
}

// lostPhone shows the QR, asks for the recovery key and makes the change. It
// returns the sentence of the result.
func (a *App) lostPhone(ctx context.Context) (string, error) {
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if !phonesOnly(dev) {
		return "", errors.New("este computador tem outro jeito de aprovar; use-o para remover o celular e parear outro")
	}
	a.settlePhoneSwap()
	if err := a.checkPhonePage(); err != nil {
		return "", err
	}
	a.lend.setDeadline(time.Now().Add(release.PairingTime))
	relay := dev.Config.PhoneRelay
	if err := (phone.Relay{Base: relay, HTTP: a.PhoneHTTP}).Check(ctx); err != nil {
		// The person's own relay is gone too: the common one, if there is.
		common := phone.CommonRelay
		if common == "" || relay == common || (phone.Relay{Base: common, HTTP: a.PhoneHTTP}).Check(ctx) != nil {
			return "", err
		}
		relay, dev.Config.PhoneRelay = common, common
	}
	var got *phone.Paired
	// No known phones: even the same phone makes a new key, since the one it
	// had may be gone.
	err := release.PhonePairing{
		Relay: relay, UserID: dev.Config.PasskeyUser, Lost: true, Computer: release.Machine(), Now: a.now,
		Out: a.stderr(), OpenBrowser: a.openPage, Back: a.backFor, HTTP: a.PhoneHTTP, Poll: a.PhonePoll,
		Save: func(p *phone.Paired) error { got, p.Later = p, true; return nil },
	}.Run(ctx)
	if err != nil {
		return "", err
	}
	a.lend.setDeadline(time.Now().Add(lostPhoneTime))
	msg, err := a.approveLostPhone(ctx, dev, got.Phone)
	got.Answer(err == nil)
	if err != nil {
		return "", err
	}
	return a.annexAfter(msg, nil)
}

func (a *App) approveLostPhone(ctx context.Context, dev *keystore.Device, p keystore.Phone) (string, error) {
	var old []string
	for _, x := range dev.Config.Phones {
		old = append(old, x.Name)
	}
	key := sha256.Sum256(p.Passkey.ID)
	req, err := a.pageReq(request.NewNoFile("phone-lost", []string{"celular", "perdi", dev.Config.PhoneRelay, p.Name, hex.EncodeToString(key[:]), strings.Join(old, ", ")}))
	if err != nil {
		return "", err
	}
	inVault, outside := a.swapPaths(dev, dev.Recipient())
	if left := a.strangersOf(dev, append(inVault, outside...)); len(left) > 0 {
		// They get nothing encrypted here; the page says so before the key
		// is pasted (doc 06 §58).
		req.Access = &request.Access{Leave: a.holders(dev, left...)}
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return "", err
	}
	left := a.withoutRecovery(dev)
	var swap *phoneSwap
	swapped := false
	_, err = (&release.Passkey{
		Config: keystore.Config{TimeoutSec: int(lostPhoneTime / time.Second)},
		Out:    a.stderr(), OpenBrowser: a.openPage, Back: a.backFor, Now: a.Now,
		Recovery: func(pasted []byte) (err error) {
			swap, err = a.planPhoneSwap(dev, p, pasted)
			return err
		},
		RecoveryNote: leftNote(left, "vão deixar"),
		Continue: release.LostDone(release.LostPhone{
			Name: p.Name, Old: strings.Join(old, ", "), Computer: release.Machine(), Reserve: release.ComputerPasskeyName(),
			Today: a.now().Local().Format("02/01/2006"), Left: leftNote(left, "deixaram"), Back: a.lend.handed,
		}, func(g *release.Grant) error {
			if err := log.Append("approved", req.ID, g.AuditFields()); err != nil {
				return err
			}
			return a.applyPhoneSwap(swap, func(fields map[string]any) {
				swapped = true
				fields["phone_swapped"], fields["phones_removed"] = p.Name, strings.Join(old, ", ")
				_ = log.Append("config", req.ID, fields)
			})
		}),
	}).Release(ctx, req)
	if err != nil && !swapped { // the last page not seen does not undo it
		a.releaseFailed(log, req.ID, err)
		return "", err
	}
	a.commitPhoneSwap()
	return "Pronto: " + p.Name + " aprova os pedidos deste computador. " + strings.Join(old, ", ") + " não aprova mais. Cadastre uma reserva em Como aprovar → Passkeys.", nil
}

func leftNote(left []string, verb string) string {
	if len(left) == 0 {
		return ""
	}
	return "Fora do cofre, sem a chave de recuperação, " + verb + " de abrir neste computador: " + strings.Join(left, ", ") + "."
}

// ---------------------------------------------------------------- the change

// swapFile is a protected file that opens with this computer's key.
type swapFile struct {
	path  string
	vault bool
	sum   string
	both  []byte // with the new key besides the old one
}

// phoneSwap is the change, checked and ready: only ciphertext and the new
// device.
type phoneSwap struct {
	old   string // public key of this computer until now
	dev   *keystore.Device
	phone keystore.Phone
	rec   string // public key of the recovery key
	relay string
	files []swapFile
}

// swapPaths are the files of the vault (SSH keys included) and the ones kept
// in the project folders of this computer, whose key is pub.
func (a *App) swapPaths(dev *keystore.Device, pub string) (inVault, outside []string) {
	inVault = a.homeVault().vaultFiles()
	key, ok := dev.SignPrivate()
	if !ok {
		return inVault, nil
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return inVault, nil
	}
	m, err := reg.Mine(registry.Signer{Recipient: pub, Key: key})
	if err != nil || m == nil {
		return inVault, nil
	}
	for dir := range m.Folders {
		for _, n := range encNames(dir) {
			outside = append(outside, filepath.Join(dir, n))
		}
	}
	for _, pl := range m.Files {
		for _, n := range encNames(pl.Folder) {
			outside = append(outside, filepath.Join(pl.Folder, n))
		}
	}
	slices.Sort(outside)
	return inVault, slices.Compact(outside)
}

// withoutRecovery are the files in project folders that open here and not
// with the recovery key: the change cannot take them along.
func (a *App) withoutRecovery(dev *keystore.Device) []string {
	rec := dev.Config.RecoveryRecipient
	if rec == "" {
		rec = vaultRecovery(a.vaultDir())
	}
	_, outside := a.swapPaths(dev, dev.Recipient())
	var left []string
	for _, p := range outside {
		if hasRecipient(p, dev.Recipient()) && !hasRecipient(p, rec) {
			left = append(left, p)
		}
	}
	return left
}

var errNotRecovery = errors.New("Esta chave não é a de recuperação. Nada mudou.")

// planPhoneSwap checks the key pasted and prepares the change in memory. The
// error is what the page says; nothing was written. The key is not kept: the
// caller wipes the bytes.
func (a *App) planPhoneSwap(dev *keystore.Device, p keystore.Phone, pasted []byte) (*phoneSwap, error) {
	key, err := setup.ParseRecoveryKey(pasted)
	if err != nil {
		return nil, errNotRecovery
	}
	defer wipeBytes(key)
	id, err := age.ParseX25519Identity(string(key))
	if err != nil {
		return nil, errNotRecovery
	}
	rec, old := id.Recipient().String(), dev.Recipient()
	if rec == old || isComputerKey(a.vaultDir(), rec) || slices.ContainsFunc(dev.WSL, func(e keystore.WSLAnnex) bool { return e.Recipient == rec }) {
		return nil, errors.New("Esta é a chave de um computador, não a de recuperação. Nada mudou.")
	}
	next, err := dev.Renew()
	if err != nil {
		return nil, err
	}
	s := &phoneSwap{old: old, dev: next, phone: p, rec: rec, relay: dev.Config.PhoneRelay}
	inVault, outside := a.swapPaths(dev, old)
	var closed []string
	for _, path := range inVault {
		f, err := a.openSwapFile(dev, path, id, old, next.Recipient())
		if err != nil {
			closed = append(closed, a.labelOf(path))
			continue
		}
		if f != nil {
			f.vault = true
			s.files = append(s.files, *f)
		}
	}
	switch {
	case len(inVault) > 0 && len(closed) == len(inVault):
		return nil, errors.New("Esta chave não abre os seus segredos. Nada mudou. Confira se é a chave mais recente.")
	case len(closed) > 0:
		more := ""
		if n := len(closed) - 3; n > 0 {
			closed, more = closed[:3], fmt.Sprintf(" e mais %d", n)
		}
		return nil, fmt.Errorf("Esta chave não abre %s%s. Nada mudou. Confira se é a chave mais recente.", strings.Join(closed, ", "), more)
	case len(inVault) == 0 && rec != dev.Config.RecoveryRecipient && rec != vaultRecovery(a.vaultDir()):
		return nil, errNotRecovery // no file to prove it: only the key on record
	}
	for _, path := range outside {
		// One that does not open was named before (withoutRecovery).
		if f, err := a.openSwapFile(dev, path, id, old, next.Recipient()); err == nil && f != nil {
			s.files = append(s.files, *f)
		}
	}
	return s, nil
}

// openSwapFile opens every value of the file with id and gives the key pub
// access to it; nil when this computer (old) had none. A key nobody approved
// does not get what is encrypted again here: without the phone there is no way
// to ask, and the person gives the access again later (doc 06 §58).
func (a *App) openSwapFile(dev *keystore.Device, path string, id *age.X25519Identity, old, pub string) (*swapFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(enc.Recipients, id.Recipient().String()) {
		return nil, errors.New("sem esta chave") // a file without values opens with any
	}
	had := slices.Contains(enc.Recipients, old)
	rec := id.Recipient().String()
	left := strangersIn(dev, enc.Recipients, rec)
	to := slices.DeleteFunc(slices.Clone(enc.Recipients), func(k string) bool { return slices.Contains(left, k) })
	if err := a.reencryptTo(dev, enc, id, append(to, pub), rec, pub); err != nil {
		return nil, err
	}
	if !had {
		return nil, nil
	}
	return &swapFile{path: path, sum: sha256Hex(data), both: enc.MarshalEnc()}, nil
}

// swapPoint is where a test interrupts the change; nil in the program.
var swapPoint func(point string)

func reached(point string) {
	if swapPoint != nil {
		swapPoint(point)
	}
}

func (a *App) swapLock() (func(), error) {
	release, ok, err := audit.TryLockFile(a.devicePath() + ".troca")
	if err == nil && !ok {
		err = errors.New("outra troca de celular está em andamento neste computador")
	}
	return release, err
}

// applyPhoneSwap makes the change. done records it in the audit, once the new
// configuration is in place.
func (a *App) applyPhoneSwap(s *phoneSwap, done func(fields map[string]any)) error {
	unlockSwap, err := a.swapLock()
	if err != nil {
		return err
	}
	defer unlockSwap()
	defer a.lockVault()()
	cur := a.loadDeviceQuiet()
	if cur == nil || cur.Recipient() != s.old || !phonesOnly(cur) {
		return errors.New("a configuração deste computador mudou; tente de novo")
	}
	inVault, _ := a.swapPaths(cur, s.old)
	for _, p := range inVault {
		if hasRecipient(p, s.old) && !slices.ContainsFunc(s.files, func(f swapFile) bool { return f.path == p }) {
			return errors.New("o cofre mudou; tente de novo")
		}
	}
	for _, f := range s.files {
		if data, err := os.ReadFile(f.path); err != nil || sha256Hex(data) != f.sum {
			return fmt.Errorf("%s mudou; tente de novo", a.labelOf(f.path))
		}
	}
	cur.Replacing = s.dev.Recipient()
	if err := keystore.Update(a.devicePath(), cur); err != nil {
		return err
	}
	reached("marcado")
	// The new key is tested before anything is written.
	for _, f := range s.files {
		if enc, err := envfile.ParseEnc(f.both); err != nil || opensNow(s.dev, enc) != nil {
			a.undoPhoneSwap(cur)
			return fmt.Errorf("a chave nova não abriu %s no teste; nada mudou", a.labelOf(f.path))
		}
	}
	paths := make([]string, len(s.files))
	for i, f := range s.files {
		if err := writeFileAtomic(f.path, f.both, 0o644); err != nil {
			a.undoPhoneSwap(cur)
			return fmt.Errorf("não foi possível gravar %s; nada mudou", a.labelOf(f.path))
		}
		paths[i] = f.path
		reached("arquivo")
	}
	reached("arquivos")

	next := *cur // the configuration as it is now, with the new key
	next.Identity, next.Replacing, next.Replaced = s.dev.Identity, "", s.old
	c := &next.Config
	c.Phones, c.DefaultMethod, c.PhoneRelay = []keystore.Phone{s.phone}, keystore.DefaultPhone, s.relay
	if !slices.Contains(oldRecoveries(cur), s.rec) { // the previous one does not take the place of the new one
		if c.RecoveryRecipient != s.rec {
			c.RecoveryRecipient, c.RecoveryFile = s.rec, ""
		}
		c.RecoveryTrusted = s.rec // whoever has it just proved it
		recoveryChecked(c)
	}
	a.rekeyRotation(cur, s.dev.Recipient()) // the list of Trocar todas as chaves (doc 06 §57)
	if err := keystore.Update(a.devicePath(), &next); err != nil {
		a.undoPhoneSwap(cur)
		return errors.New("não foi possível gravar a configuração; nada mudou")
	}
	a.forgetSigner()
	reached("trocado")
	done(map[string]any{"recipient": next.Recipient(), "previous": s.old, "files": paths})
	a.finishPhoneSwap(&next)
	return nil
}

// undoPhoneSwap takes the key that never came to be used out of the files.
func (a *App) undoPhoneSwap(dev *keystore.Device) {
	id, err := dev.AgeIdentity()
	if err != nil {
		return
	}
	if !a.dropKey(dev, dev.Recipient(), id, dev.Replacing) {
		return // the mark stays: tried again at the next start
	}
	dev.Replacing = ""
	_ = keystore.Update(a.devicePath(), dev)
}

// finishPhoneSwap takes the previous key of this computer out of the files,
// the registry, the SSH signatures and the names. The mark stays until
// commitPhoneSwap: what is not committed yet counts as not finished.
func (a *App) finishPhoneSwap(dev *keystore.Device) {
	id, err := dev.AgeIdentity()
	key, ok := dev.SignPrivate()
	if err != nil || !ok {
		return
	}
	a.dropKey(dev, dev.Replaced, id, dev.Replaced)
	reached("fechado")
	from, to := registry.Signer{Recipient: dev.Replaced, Key: key}, registry.Signer{Recipient: dev.Recipient(), Key: key}
	if reg, exists, err := a.loadRegistry(); err == nil && exists && reg.Move(from, to) {
		_ = reg.Save(a.vaultDir())
		a.regInvalidate()
	}
	reached("registro")
	if st, err := sshkeys.Load(a.vaultDir()); err == nil && st.Move(from, to) {
		if data, err := st.Marshal(); err == nil {
			_ = writeFileAtomic(filepath.Join(a.vaultDir(), sshkeys.File), data, 0o644)
		}
	}
	names := loadComputerNames(a.vaultDir())
	if n, ok := names[dev.Replaced]; ok || vaultRecovery(a.vaultDir()) != "" || len(dev.Doors) > 0 {
		if ok {
			delete(names, dev.Replaced)
			names[dev.Recipient()] = n
		}
		names[recoveryEntry] = dev.Config.RecoveryRecipient
		noteKeyChange(names, dev, dev.Replaced)
		var rec recoveryNote
		if json.Unmarshal([]byte(names[recoveryNoteEntry]), &rec) == nil && rec.By == dev.Replaced {
			putRecoveryNote(dev, names) // the old key, which signed it, is closing
		}
		data, _ := json.MarshalIndent(names, "", "  ")
		_ = writeFileAtomic(filepath.Join(a.vaultDir(), computersFile), append(data, '\n'), 0o644)
	}
	reached("nomes")
}

// dropKey re-encrypts, with id, the files that have the key pub, without it.
// A file id does not open, or that would be left without a key, stays as it
// is. It reports whether every file could be written.
func (a *App) dropKey(dev *keystore.Device, section string, id age.Identity, pub string) bool {
	inVault, outside := a.swapPaths(dev, section)
	ok := true
	for _, p := range append(inVault, outside...) {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil || !slices.Contains(enc.Recipients, pub) {
			continue
		}
		rec := dev.Config.RecoveryRecipient
		left := strangersIn(dev, enc.Recipients, rec)
		keep := slices.DeleteFunc(slices.Clone(enc.Recipients), func(r string) bool { return r == pub || slices.Contains(left, r) })
		if len(keep) == 0 || a.reencryptTo(dev, enc, id, keep, rec) != nil {
			continue
		}
		if writeFileAtomic(p, enc.MarshalEnc(), 0o644) != nil {
			ok = false
		}
	}
	return ok
}

// commitPhoneSwap commits the change and takes the mark away. The sending
// goes by the git queue, or here, after the page already said it is done.
func (a *App) commitPhoneSwap() {
	dev := a.loadDeviceQuiet()
	if dev == nil || dev.Replaced == "" {
		return
	}
	a.commitSwapped(dev)
	inVault, outside := a.swapPaths(dev, dev.Recipient())
	for _, p := range append(inVault, outside...) {
		if hasRecipient(p, dev.Replaced) && hasRecipient(p, dev.Recipient()) {
			return // it could not be written: tried again at the next start
		}
	}
	if dev = a.loadDeviceQuiet(); dev != nil {
		dev.Replaced = ""
		_ = keystore.Update(a.devicePath(), dev)
	}
}

func (a *App) commitSwapped(dev *keystore.Device) {
	repo := a.vaultRepo(dev)
	if !repo.Exists() {
		return
	}
	rels := repo.Files()
	for _, f := range []string{registry.File, sshkeys.File, computersFile} {
		if _, err := os.Stat(filepath.Join(repo.Dir, f)); err == nil {
			rels = append(rels, f)
		}
	}
	if len(rels) > 0 {
		a.commitRels(repo, "chave deste computador trocada", rels)
	}
}

// settlePhoneSwap ends, or undoes, a change that was interrupted. Nothing to
// do in every other start.
func (a *App) settlePhoneSwap() {
	dev := a.loadDeviceQuiet()
	if dev == nil || dev.Replacing == "" && dev.Replaced == "" {
		return
	}
	unlockSwap, err := a.swapLock()
	if err != nil {
		return // being made now, by another process
	}
	defer unlockSwap()
	if dev = a.loadDeviceQuiet(); dev == nil {
		return
	}
	switch {
	case dev.Replacing != "":
		unlock := a.lockVault()
		a.undoPhoneSwap(dev)
		unlock()
		a.commitSwapped(dev)
	case dev.Replaced != "":
		unlock := a.lockVault()
		a.finishPhoneSwap(dev)
		unlock()
		a.commitPhoneSwap()
	}
}
