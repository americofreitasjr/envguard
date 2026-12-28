package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keyplace"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/setup"
)

// Onde guardar e conferir a chave de recuperação (doc 06 §56).

// errOnWindows answers, in the WSL that follows the Windows, what only the
// Windows does with the recovery key.
var errOnWindows = errors.New("neste WSL, quem cuida da chave de recuperação é o Windows; abra o EnvGuard no Windows")

// recoveryChecked records that the copy of the current key was seen.
func recoveryChecked(c *keystore.Config) {
	c.RecoveryChecked, c.RecoveryCheckedAt = c.RecoveryRecipient, time.Now().Format(time.DateOnly)
}

// keptIn records where the current key was just written and read back. On a
// pendrive it counts as checked: it leaves the computer with the pendrive.
func keptIn(dev *keystore.Device, path string) (removable bool) {
	removable = keyPlaces(dev).KindOf(path) == keyplace.Removable
	dev.Config.RecoveryFile = path
	if removable {
		recoveryChecked(&dev.Config)
	}
	return removable
}

// recoveryPath is a new file for a key in dir, or in Downloads (or the
// personal folder, when there is no Downloads) with an empty dir.
func recoveryPath(dir string) (string, error) {
	if dir == "" {
		if dir = keySystem().Downloads(); dir == "" {
			return "", errors.New("não foi possível achar a sua pasta pessoal")
		}
	}
	return keyplace.NewFile(dir)
}

// copyRecovery writes the key of the file from in a new file of dir and reads
// it back; the file from stays.
func copyRecovery(from, dir, want string) (string, error) {
	if inDirs(from, []string{dir}) {
		return "", errors.New("a chave já está nessa pasta; escolha outra")
	}
	data, err := os.ReadFile(from)
	defer wipeBytes(data)
	if err != nil || !recoveryKeyOf(from, want) {
		return "", errors.New("a chave de recuperação não está mais em " + from)
	}
	to, err := recoveryPath(dir)
	if err != nil {
		return "", err
	}
	if err := writeKeyFile(to, data); err != nil {
		return "", err
	}
	if !recoveryKeyOf(to, want) {
		os.Remove(to)
		return "", fmt.Errorf("a chave gravada em %s não foi lida de volta; escolha outro lugar", to)
	}
	return to, nil
}

// writeKeyFile creates path (0600, never over an existing file) and makes
// sure it reached the disk: a pendrive may be taken out right after.
func writeKeyFile(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("criar %s: %w", path, err)
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return fmt.Errorf("gravar %s: %w", path, err)
	}
	return nil
}

// recoveryMoveFromHome is Mudar de lugar: the key is copied to dir and read
// back; only then the file found here is removed.
func (a *App) recoveryMoveFromHome(dir string) (string, error) {
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if dev.Annex != nil {
		return "", errOnWindows
	}
	from := currentRecoveryFileOf(dev)
	if from == "" {
		return "", errors.New("a chave de recuperação não está mais neste computador")
	}
	to, err := copyRecovery(from, dir, dev.Config.RecoveryRecipient)
	if err != nil {
		return "", err
	}
	before := *dev
	removable := keptIn(dev, to)
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		os.Remove(to)
		return "", fmt.Errorf("a configuração não foi gravada, e a chave continua em %s: %w", from, err)
	}
	msg := "Chave guardada e conferida em " + to + "."
	if err := removeKept(&before, from); err != nil {
		return msg + " O arquivo antigo continua em " + from + ": apague pelo gerenciador de arquivos.", nil
	}
	if removable {
		msg += " Agora tire o pendrive."
	}
	return msg, nil
}

// recoveryCheckFromHome is Conferir a chave: it only compares the key given
// with the current one. The key is not kept, recorded or shown.
func (a *App) recoveryCheckFromHome(text []byte) error {
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	if dev.Annex != nil {
		return errOnWindows
	}
	key, err := setup.ParseRecoveryKey(text)
	defer wipeBytes(key)
	if err != nil {
		return errors.New("isto não é uma chave de recuperação do EnvGuard; escolha o arquivo inteiro ou cole a linha que começa com AGE-SECRET-KEY-")
	}
	id, err := age.ParseX25519Identity(string(bytes.TrimSpace(key)))
	if err != nil {
		return errors.New("isto não é uma chave de recuperação do EnvGuard")
	}
	pub := id.Recipient().String()
	switch {
	case pub == dev.Config.RecoveryRecipient && pub != "":
		if err := a.testRecovery(id); err != nil {
			return err
		}
	case slices.Contains(oldRecoveries(dev), pub):
		return homepage.ErrPreviousRecovery
	case pub == dev.Recipient():
		return errors.New("esta é a chave do próprio computador, não a de recuperação")
	case a.registeredRecoveries()[pub]:
		return homepage.ErrOldRecovery
	default:
		return homepage.ErrOtherRecovery
	}
	recoveryChecked(&dev.Config)
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return fmt.Errorf("a chave é a certa, mas a configuração não foi gravada: %w", err)
	}
	return nil
}

// recoveryPlaces are the places offered on the page.
func (a *App) recoveryPlaces() []keyplace.Place { return keyPlaces(a.loadDeviceQuiet()).Places() }

// setupRecovery creates the key of the setup in dir or, when it already
// exists, keeps another copy of it there.
func (a *App) setupRecovery(dev *keystore.Device, dir string) (path string, removable bool, err error) {
	if dev == nil {
		return "", false, errors.New("a configuração deste computador ainda não foi salva")
	}
	if dev.Config.RecoveryRecipient != "" {
		from := currentRecoveryFileOf(dev)
		if from == "" {
			return "", false, errors.New("a chave que você guardou não está ligada a este computador agora; ligue o pendrive de novo")
		}
		if path, err = copyRecovery(from, dir, dev.Config.RecoveryRecipient); err != nil {
			return "", false, err
		}
		if removable = keptIn(dev, path); removable && keyPlaces(dev).KindOf(from) != keyplace.Removable {
			dev.Config.RecoveryFile = from // the one to take out of here
		}
	} else {
		if path, err = recoveryPath(dir); err != nil {
			return "", false, err
		}
		if _, err = a.writeRecovery(dev, path); err != nil {
			return "", false, err
		}
		dev.Config.RecoveryTrusted = dev.Config.RecoveryRecipient
		removable = keptIn(dev, path)
	}
	return path, removable, keystore.Update(a.devicePath(), dev)
}
