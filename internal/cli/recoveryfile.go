package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keyplace"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// Chave de recuperação ao alcance deste computador (doc 06 §30.9, §56):
// "Abrir a pasta", "Mudar de lugar" and "Já guardei: apagar daqui". The home
// only touches a regular file (no link) named like the key, in the folders of
// keyplace or where the person chose to keep it, whose public key, derived
// from the secret key inside it (never from the comment), is the current
// recovery key. The path of that file never comes from a form.

// maxRecoveryFile bounds what is read of a candidate file.
const maxRecoveryFile = 64 << 10

// keySystem is the machine as keyplace sees it; replaced in tests.
var keySystem = keyplace.Current

// keyPlaces is keySystem for this installation: the WSL that follows the
// Windows does not look at the folders of Windows.
func keyPlaces(dev *keystore.Device) keyplace.System {
	if dev != nil && dev.Annex != nil {
		return keySystem().OnlyHere()
	}
	return keySystem()
}

// recoveryDirs are the folders where every version until v0.6.0-rc.2 wrote
// the key; "Apagar a chave anterior" stays in them.
func recoveryDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	return []string{filepath.Join(home, "Downloads"), home}
}

// isRecoveryName: the names of every version (keyplace.IsName).
func isRecoveryName(name string) bool { return keyplace.IsName(name) }

// recoveryKeyOf reports whether path is a regular file (not a link) holding
// the secret key of the recovery recipient want. The bytes read are zeroed.
func recoveryKeyOf(path, want string) bool {
	if want == "" {
		return false
	}
	for _, pub := range recoveryPubsOf(path) {
		if pub == want {
			return true
		}
	}
	return false
}

// recoveryPubsOf are the public keys derived from the secret keys in path,
// a regular file (not a link) of at most maxRecoveryFile bytes; nil
// otherwise. The comment of the file is never read as a key. The bytes read
// are zeroed.
func recoveryPubsOf(path string) []string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRecoveryFile {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// The file opened is the one checked: not swapped for a link meanwhile.
	if st, err := f.Stat(); err != nil || !os.SameFile(info, st) {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRecoveryFile+1))
	defer wipeBytes(data)
	if err != nil || len(data) > maxRecoveryFile {
		return nil
	}
	ids, err := age.ParseIdentities(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var out []string
	for _, id := range ids {
		if x, ok := id.(*age.X25519Identity); ok {
			out = append(out, x.Recipient().String())
		}
	}
	return out
}

func wipeBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// currentRecoveryFileOf is currentRecoveryFile starting at the path the
// device keeps (doc 06 §33.5), checked by the key inside it.
func currentRecoveryFileOf(dev *keystore.Device) string {
	cfg := dev.Config
	if p := cfg.RecoveryFile; p != "" && isRecoveryName(filepath.Base(p)) && recoveryKeyOf(p, cfg.RecoveryRecipient) {
		return p
	}
	return findRecoveryFile(keyPlaces(dev), cfg.RecoveryRecipient)
}

// currentRecoveryFile is the file of the recovery key want still within reach
// of this computer; "" when there is none.
func currentRecoveryFile(want string) string { return findRecoveryFile(keySystem(), want) }

func findRecoveryFile(s keyplace.System, want string) string {
	for _, dir := range s.Search() {
		for _, m := range keyplace.Glob(dir) {
			if recoveryKeyOf(m, want) {
				return m
			}
		}
	}
	return ""
}

// inDirs: path is directly in one of dirs.
func inDirs(path string, dirs []string) bool {
	dir := filepath.Clean(filepath.Dir(path))
	for _, d := range dirs {
		if dir == filepath.Clean(d) || (runtime.GOOS == "windows" && strings.EqualFold(dir, filepath.Clean(d))) {
			return true
		}
	}
	return false
}

// removeRecoveryFile removes path after checking, again, everything the
// home requires of it (doc 06 §30.9). Removing does not overwrite the disk.
func removeRecoveryFile(path, want string) error {
	return removeRecoveryFrom(path, want, keySystem().Search())
}

// removeKept is removeRecoveryFile for the file of dev, which may also be in
// the folder the person chose (doc 06 §56).
func removeKept(dev *keystore.Device, path string) error {
	dirs := keyPlaces(dev).Search()
	if p := dev.Config.RecoveryFile; p != "" && p == path {
		dirs = append(dirs, filepath.Dir(p))
	}
	return removeRecoveryFrom(path, dev.Config.RecoveryRecipient, dirs)
}

func removeRecoveryFrom(path, want string, dirs []string) error {
	if !isRecoveryName(filepath.Base(path)) || !inDirs(path, dirs) || !recoveryKeyOf(path, want) {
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
	p := currentRecoveryFileOf(dev)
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
	p := currentRecoveryFileOf(dev)
	if p == "" {
		return "", errors.New("a chave de recuperação não está mais neste computador")
	}
	if err := removeKept(dev, p); err != nil {
		return "", err
	}
	// The copy checked before may have been this very file.
	dev.Config.RecoveryChecked, dev.Config.RecoveryCheckedAt = "", ""
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return "", fmt.Errorf("a chave foi apagada, mas a configuração não foi gravada: %w", err)
	}
	return "Chave de recuperação apagada de " + p + ". Agora confira a cópia que você guardou. Apagar remove o arquivo, mas não limpa o disco.", nil
}

// Chave de recuperação anterior (doc 06 §33.5, T194). "Anterior" is only a
// public key that this installation registered as its recovery key (the
// recovery_created events of its audit) and that is not the current one:
// the key of the test installation (§23), of another vault, or the one
// given in "Perdi meu computador", is never touched.

// registeredRecoveries are the recovery keys this installation created.
func (a *App) registeredRecoveries() map[string]bool {
	out := map[string]bool{}
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return out
	}
	for _, ev := range events {
		if ev.Type != "recovery_created" {
			continue
		}
		// Only the key created ("recipient"), never "previous": that one
		// may be the key given in "Perdi meu computador" (a pendrive, or
		// pasted), which this installation did not create (doc 06 §33.5).
		if v, ok := ev.Fields["recipient"].(string); ok && v != "" {
			out[v] = true
		}
	}
	return out
}

// previousRecoveryFiles are the files in Downloads or in the personal
// folder, regular and named like the key, that hold a previous recovery key
// of this installation.
func (a *App) previousRecoveryFiles(cfg keystore.Config) []string {
	prev := a.registeredRecoveries()
	delete(prev, cfg.RecoveryRecipient)
	if len(prev) == 0 {
		return nil
	}
	var out []string
	for _, dir := range recoveryDirs() {
		matches, _ := filepath.Glob(filepath.Join(dir, "recuperacao-envguard*.txt"))
		for _, m := range matches {
			if isPreviousKey(m, prev, cfg.RecoveryRecipient) {
				out = append(out, m)
			}
		}
	}
	return out
}

// isPreviousKey: every key in path is one of prev, and none is current.
func isPreviousKey(path string, prev map[string]bool, current string) bool {
	if !isRecoveryName(filepath.Base(path)) || !inDirs(path, recoveryDirs()) {
		return false
	}
	pubs := recoveryPubsOf(path)
	if len(pubs) == 0 {
		return false
	}
	for _, p := range pubs {
		if p == current || !prev[p] {
			return false
		}
	}
	return true
}

// recoveryPreviousDeleteFromHome is "Apagar a chave anterior" on the home:
// the files are the ones the home finds and checks again, never a path of
// the page.
func (a *App) recoveryPreviousDeleteFromHome() (string, error) {
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if len(oldRecoveries(dev)) > 0 {
		return "", errors.New("a chave anterior ainda abre o cofre; confira a nova e feche a anterior antes de apagar")
	}
	prev := a.registeredRecoveries()
	delete(prev, dev.Config.RecoveryRecipient)
	files := a.previousRecoveryFiles(dev.Config)
	if len(files) == 0 {
		return "", errors.New("não há chave de recuperação anterior neste computador")
	}
	var gone []string
	for _, p := range files {
		if !isPreviousKey(p, prev, dev.Config.RecoveryRecipient) {
			continue
		}
		if err := os.Remove(p); err != nil {
			return "", errors.New("não foi possível apagar " + p + "; apague pelo gerenciador de arquivos")
		}
		gone = append(gone, p)
	}
	if len(gone) == 0 {
		return "", errors.New("não há chave de recuperação anterior neste computador")
	}
	return "Chave anterior apagada de " + strings.Join(gone, ", ") + ". Apagar remove o arquivo, mas não limpa o disco.", nil
}
