package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/appwindow"
)

// Chave de recuperação ainda neste computador (doc 06 §30.9): "Abrir a pasta"
// and "Já guardei: apagar daqui". The home only touches a regular file (no
// link) named like the key, in Downloads or in the personal folder, whose
// public key, derived from the secret key inside it (never from the
// comment), is the current recovery key. The path never comes from a form.

// maxRecoveryFile bounds what is read of a candidate file.
const maxRecoveryFile = 64 << 10

// recoveryDirs are the folders where the setup and the home write the key.
func recoveryDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return []string{filepath.Join(home, "Downloads"), home}
}

// isRecoveryName: recuperacao-envguard.txt, recuperacao-envguard-2.txt…
func isRecoveryName(name string) bool {
	ok, _ := filepath.Match("recuperacao-envguard*.txt", name)
	return ok
}

// recoveryKeyOf reports whether path is a regular file (not a link) holding
// the secret key of the recovery recipient want. The bytes read are zeroed.
func recoveryKeyOf(path, want string) bool {
	if want == "" {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRecoveryFile {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRecoveryFile+1))
	f.Close()
	defer wipeBytes(data)
	if err != nil || len(data) > maxRecoveryFile {
		return false
	}
	ids, err := age.ParseIdentities(bytes.NewReader(data))
	if err != nil {
		return false
	}
	for _, id := range ids {
		if x, ok := id.(*age.X25519Identity); ok && x.Recipient().String() == want {
			return true
		}
	}
	return false
}

func wipeBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// currentRecoveryFile is the file of the current recovery key still on this
// computer, in Downloads or in the personal folder; "" when there is none.
func currentRecoveryFile(want string) string {
	for _, dir := range recoveryDirs() {
		matches, _ := filepath.Glob(filepath.Join(dir, "recuperacao-envguard*.txt"))
		for _, m := range matches {
			if recoveryKeyOf(m, want) {
				return m
			}
		}
	}
	return ""
}

// inRecoveryDir: path is directly in Downloads or in the personal folder.
func inRecoveryDir(path string) bool {
	dir := filepath.Clean(filepath.Dir(path))
	for _, d := range recoveryDirs() {
		if dir == filepath.Clean(d) || (runtime.GOOS == "windows" && strings.EqualFold(dir, filepath.Clean(d))) {
			return true
		}
	}
	return false
}

// removeRecoveryFile removes path after checking, again, everything the
// home requires of it (doc 06 §30.9). Removing does not overwrite the disk.
func removeRecoveryFile(path, want string) error {
	if !isRecoveryName(filepath.Base(path)) || !inRecoveryDir(path) || !recoveryKeyOf(path, want) {
		return errors.New("o arquivo não é a chave de recuperação atual deste computador; nada foi apagado")
	}
	if err := os.Remove(path); err != nil {
		return errors.New("não foi possível apagar o arquivo; apague pelo gerenciador de arquivos")
	}
	return nil
}

// openFolder opens a folder in the file manager; replaced in tests.
var openFolder = appwindow.OpenFolder

// recoveryFolderFromHome is Abrir a pasta on the home.
func (a *App) recoveryFolderFromHome() error {
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	p := currentRecoveryFile(dev.Config.RecoveryRecipient)
	if p == "" {
		return errors.New("a chave de recuperação não está mais neste computador")
	}
	return openFolder(filepath.Dir(p))
}

// recoveryDeleteFromHome is Já guardei: apagar daqui on the home: the file
// is the one the home found and checked, never one given by the page.
func (a *App) recoveryDeleteFromHome() (string, error) {
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	p := currentRecoveryFile(dev.Config.RecoveryRecipient)
	if p == "" {
		return "", errors.New("a chave de recuperação não está mais neste computador")
	}
	if err := removeRecoveryFile(p, dev.Config.RecoveryRecipient); err != nil {
		return "", err
	}
	return "Chave de recuperação apagada de " + p + ". Guarde bem a cópia que você fez; apagar remove o arquivo, mas não limpa o disco.", nil
}
