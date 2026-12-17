package cli

import (
	"errors"
	"fmt"
	"path/filepath"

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
// but leaves the unused file, which the message names.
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
	return path, nil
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
