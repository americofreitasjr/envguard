package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

// O prédio inteiro (doc 06 §58.8): every approved key opens the whole vault,
// none loses the access by itself, one is changed by opening the new one,
// testing it and only then closing the old one, and the last one never closes.

// doorsForNew are the keys of a new file of the vault: keys and everyone else
// the person approved. A key that opens no file any more was taken out by a
// version that does not write notes: it stays out.
func (a *App) doorsForNew(dev *keystore.Device, keys []string) []string {
	files := a.homeVault().vaultFiles()
	for _, k := range a.otherDoors(dev) {
		if len(files) == 0 || countWith(files, k) > 0 {
			keys = append(keys, k)
		}
	}
	return dedupeStrings(keys)
}

// otherDoors are the approved keys besides the one of this computer.
func (a *App) otherDoors(dev *keystore.Device) []string {
	a.learnDoors(dev)
	var out []string
	add := func(k string) {
		if k != "" && k != dev.Recipient() && k != dev.Replaced && approvedKey(dev, k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	add(dev.Config.RecoveryRecipient)
	for _, d := range dev.Doors {
		add(d.Key)
	}
	for _, e := range dev.WSL {
		add(e.Recipient)
	}
	if dev.Annex != nil {
		add(dev.Annex.Recipient)
	}
	return out
}

// halfDoors are the approved keys that open part of the vault, with how many
// files are missing. Only the files this computer opens count: it cannot give
// what it does not read.
func (a *App) halfDoors(dev *keystore.Device) (keys []string, missing map[string]int, files []string) {
	for _, f := range a.homeVault().vaultFiles() {
		if hasRecipient(f, dev.Recipient()) {
			files = append(files, f)
		}
	}
	missing = map[string]int{}
	for _, k := range a.otherDoors(dev) {
		n := countWith(files, k)
		if n == len(files) || n == 0 && k != dev.Config.RecoveryRecipient {
			continue
		}
		keys = append(keys, k)
		missing[k] = len(files) - n
	}
	return keys, missing, files
}

// completeDoors is Completar o acesso: with one approval, every approved key
// opens every file.
func (a *App) completeDoors(w *homepage.Window) (string, error) {
	return a.withHomeWindow(w, "Pronto: todas as chaves que você aprovou abrem o cofre inteiro.", "o acesso não foi completado", func(b *App) int {
		dev := b.loadDevice()
		if dev == nil {
			return 1
		}
		keys, _, files := b.halfDoors(dev)
		if len(keys) == 0 {
			fmt.Fprintln(b.stdout(), "Todas as chaves aprovadas já abrem o cofre inteiro.")
			return 0
		}
		code := b.reencrypt(dev, nil, "recipients-complete", []string{"recipients", "complete"}, files,
			map[string]any{"action": "complete", "recipients": keys},
			func(cur []string) []string {
				out := slices.Clone(cur)
				for _, k := range keys {
					if !slices.Contains(out, k) {
						out = append(out, k)
					}
				}
				return out
			}, &request.Access{Add: b.holders(dev, keys...), Stay: b.whoOpens(dev, files, keys...)}, nil)
		if code != 0 {
			fmt.Fprintln(a.stderr(), "EnvGuard: o acesso não foi completado.")
		}
		return code
	})
}

// ---------------------------------------------------------------- the old recovery key

// oldRecoveries are the previous recovery keys that still open the vault.
func oldRecoveries(dev *keystore.Device) []string {
	var out []string
	for _, d := range dev.Doors {
		if d.Recovery && !d.Closed && d.Key != dev.Config.RecoveryRecipient {
			out = append(out, d.Key)
		}
	}
	return out
}

// newRecovery makes key the recovery key of this computer; the previous one
// keeps opening the vault. The caller saves dev.
func newRecovery(dev *keystore.Device, key, file string) {
	now := time.Now().UnixMilli()
	c := &dev.Config
	if old := c.RecoveryRecipient; old != "" && old != key && approvedKey(dev, old) {
		openDoor(dev, old, "", now)
		findDoor(dev, old).Recovery = true
	}
	c.RecoveryRecipient, c.RecoveryTrusted, c.RecoveryFile = key, key, file
	openDoor(dev, key, "", now)
	findDoor(dev, key).Recovery = true
}

// testRecovery opens every file of the vault with the recovery key, in
// memory: it is what proves that the key works.
func (a *App) testRecovery(id age.Identity) error {
	for _, p := range a.homeVault().vaultFiles() {
		enc, _, err := readEnc(p)
		if err != nil {
			return fmt.Errorf("não foi possível ler %s", a.labelOf(p))
		}
		if _, err := enc.DecryptAll(id); err != nil {
			return fmt.Errorf("a chave é a certa, mas ainda não abre %s; use Completar o acesso em Cofre e confira de novo", a.labelOf(p))
		}
	}
	return nil
}

// closeOldRecovery is Fechar a chave anterior: only after the person showed
// the copy of the new one, and it opened every file.
func (a *App) closeOldRecovery(w *homepage.Window) (string, error) {
	return a.withHomeWindow(w, "A chave anterior não abre mais os arquivos de agora. Ela ainda abre as versões antigas do histórico: apague as cópias que você guardou.", "a chave anterior continua abrindo o cofre", func(b *App) int {
		dev := b.loadDevice()
		if dev == nil {
			return 1
		}
		fail := func(err error) int {
			fmt.Fprintf(b.stderr(), "erro: %v\n", err)
			return 1
		}
		if dev.Annex != nil {
			return fail(errOnWindows)
		}
		old := oldRecoveries(dev)
		if len(old) == 0 {
			return fail(errors.New("não há chave de recuperação anterior abrindo o cofre"))
		}
		files := b.homeVault().vaultFiles()
		rec := dev.Config.RecoveryRecipient
		if dev.Config.RecoveryChecked != rec || countWith(files, rec) != len(files) {
			return fail(errors.New("confira antes a chave nova, em Configuração → Recuperação → Conferir a chave; a anterior continua abrindo"))
		}
		if countWith(files, dev.Recipient()) != len(files) {
			return fail(errors.New("este computador não abre todos os arquivos do cofre; feche a chave anterior por outro que abra"))
		}
		acc := &request.Access{Leave: b.holders(dev, old...), Stay: b.whoOpens(dev, files, old...)}
		argv := []string{"recuperacao", "fechar-anterior"}
		done := func() error { return nil }
		code := 0
		if slices.ContainsFunc(old, func(k string) bool { return countWith(files, k) > 0 }) {
			code = b.reencrypt(dev, nil, "recovery-close", argv, files, map[string]any{"action": "recovery-close", "recipients": old},
				func(cur []string) []string {
					return slices.DeleteFunc(slices.Clone(cur), func(k string) bool { return slices.Contains(old, k) })
				}, acc, nil)
		} else {
			code = b.approveAccess(dev, "recovery-close", argv, acc, done)
		}
		if code != 0 {
			return code
		}
		now := time.Now().UnixMilli()
		for _, k := range old {
			closeDoor(dev, k, now)
		}
		if err := b.saveDoors(dev, old...); err != nil {
			return fail(err)
		}
		return 0
	})
}

// ---------------------------------------------------------------- the last door

var errLastDoor = errors.New("esta é a única porta conferida do cofre: sem ela, ninguém mais abre os seus segredos. Antes, crie e confira a chave de recuperação em Configuração → Recuperação, ou dê acesso a outro computador e abra o EnvGuard nele")

// otherDoorTested says whether, without this computer, some key still opens
// every one of files and is known to work: the recovery key the person
// checked, or another computer that already wrote in the project registry.
func (a *App) otherDoorTested(dev *keystore.Device, files []string) bool {
	for _, k := range a.otherDoors(dev) {
		if countWith(files, k) != len(files) || slices.ContainsFunc(dev.WSL, func(e keystore.WSLAnnex) bool { return e.Recipient == k }) {
			continue // the WSL goes with this computer
		}
		if k == dev.Config.RecoveryRecipient && k == dev.Config.RecoveryChecked || dev.Annex != nil && k == dev.Annex.Recipient {
			return true
		}
		if d := findDoor(dev, k); d != nil && d.Signer != "" || a.signerSeen(k) != "" {
			return true
		}
	}
	return false
}

// lastDoor says whether taking this computer out leaves the vault with no key
// known to work.
func (a *App) lastDoor(dev *keystore.Device) bool {
	if dev == nil {
		return false
	}
	var files []string
	for _, f := range a.homeVault().vaultFiles() {
		if hasRecipient(f, dev.Recipient()) {
			files = append(files, f)
		}
	}
	return len(files) > 0 && !a.otherDoorTested(dev, files)
}

// opensNow proves that this computer still opens what is about to be written.
func opensNow(dev *keystore.Device, enc *envfile.File) error {
	if !slices.Contains(enc.Recipients, dev.Recipient()) {
		return nil
	}
	id, err := dev.AgeIdentity()
	if err == nil {
		_, err = enc.DecryptAll(id)
	}
	return err
}

// writeAll writes every file, or puts back the ones already written.
func writeAll(paths []string, before, after [][]byte) error {
	for i, p := range paths {
		if err := writeFileAtomic(p, after[i], 0o644); err != nil {
			var stuck []string
			for j := range i {
				if writeFileAtomic(paths[j], before[j], 0o644) != nil {
					stuck = append(stuck, paths[j])
				}
			}
			if len(stuck) > 0 {
				return fmt.Errorf("%w; ficaram com a mudança: %s", err, strings.Join(stuck, ", "))
			}
			return fmt.Errorf("%w; nada mudou", err)
		}
	}
	return nil
}

// recoveryFrom reads the recovery key just written in path.
func recoveryFrom(path string) (*age.X25519Identity, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer wipeBytes(data)
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "AGE-SECRET-KEY-") {
			return age.ParseX25519Identity(l)
		}
	}
	return nil, errors.New("sem chave no arquivo")
}
