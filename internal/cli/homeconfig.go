package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Configuração na home (doc 06 §13.2-3): changes that decide who can release
// the secrets ask for the code or the login; the page only starts them.

// setWindowFromHome changes the window without new code (approval in a new window).
func (a *App) setWindowFromHome(sec int) {
	if code := a.setReauthWindow(sec); code != 0 {
		fmt.Fprintln(a.stderr(), "EnvGuard: o intervalo não foi mudado.")
	}
}

// newRecoveryKey creates a recovery key in Downloads and, with one approval,
// re-encrypts every vault file for it, dropping the previous one. Only then
// the configuration points to the new key: a denied approval changes nothing
// but leaves the unused file, which the message names. The result, for the
// page, says where the new key is and asks to delete the previous one
// (achado 89 da bateria de QA).
func (a *App) newRecoveryKey() (string, error) {
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	path, err := recoveryPath()
	if err != nil {
		return "", err
	}
	pub, err := writeRecoveryFile(path)
	if err != nil {
		return "", err
	}
	old := dev.Config.RecoveryRecipient
	repo := &vault.Repo{Dir: a.vaultDir()}
	var files []string
	for _, rel := range repo.Files() {
		files = append(files, filepath.Join(repo.Dir, filepath.FromSlash(rel)))
	}
	if len(files) > 0 {
		code := a.reencrypt(dev, nil, "recovery-new", []string{"recuperacao", "nova"}, files,
			map[string]any{"action": "recovery", "recipient": pub, "previous": old},
			func(cur []string) []string {
				var out []string
				for _, r := range cur {
					if r != old && r != pub {
						out = append(out, r)
					}
				}
				return append(out, pub)
			})
		if code != 0 {
			return "", fmt.Errorf("a chave nova não foi aplicada (a aprovação não foi concluída); apague %s", path)
		}
	}
	dev.Config.RecoveryRecipient = pub
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return "", fmt.Errorf("atualizar a configuração deste computador: %w", err)
	}
	_ = audit.Open(a.auditPath()).Append("recovery_created", "", map[string]any{"recipient": pub, "previous": old})
	if len(files) > 0 {
		a.setVaultRecovery(a.vaultRepo(dev), pub)
	}
	msg := recoveryCreatedText(path, otherRecoveryFiles(path), old != "")
	fmt.Fprintln(a.stderr(), "EnvGuard: "+msg)
	return msg, nil
}

// recoveryCreatedText is the result of Criar outra chave de recuperação.
// The previous key no longer opens the files of now, but the history of the
// vault keeps versions encrypted for it too: it must go as well.
func recoveryCreatedText(path string, old []string, hadOld bool) string {
	msg := "Chave de recuperação nova em " + path + ". Guarde-a fora do computador e apague o arquivo daqui."
	const history = "ela não abre os arquivos de agora, mas ainda abre as versões antigas guardadas no histórico do cofre"
	switch {
	case len(old) > 0:
		msg += " Apague também a chave anterior (" + strings.Join(old, ", ") + "): " + history + "."
	case hadOld:
		msg += " Se você guardou uma cópia da chave anterior, apague: " + history + "."
	}
	return msg
}

// otherRecoveryFiles are the recovery keys left on this computer (Downloads
// and the home folder) other than the new one at path. Only names are
// checked; no file is read.
func otherRecoveryFiles(path string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var out []string
	for _, dir := range []string{filepath.Join(home, "Downloads"), home} {
		matches, _ := filepath.Glob(filepath.Join(dir, "recuperacao-envguard*.txt"))
		for _, m := range matches {
			if !samePath(m, path) {
				out = append(out, m)
			}
		}
	}
	return out
}

// includeRecovery adds the recovery key to vault files that do not open with
// it (one approval).
func (a *App) includeRecovery() {
	dev := a.loadDevice()
	if dev == nil || dev.Config.RecoveryRecipient == "" {
		return
	}
	if code := a.cmdRecipients([]string{"add", dev.Config.RecoveryRecipient, "--cofre"}); code != 0 {
		fmt.Fprintln(a.stderr(), "EnvGuard: a chave de recuperação não foi incluída.")
	}
}
