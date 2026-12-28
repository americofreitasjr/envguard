package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Configuração no EnvGuard (doc 06 §13.2-3): changes that decide who can release
// the secrets ask for the code or the login; the page only starts them.

// setWindowFromHome changes the window without new code, approved in the
// home's window (doc 06 §29.2). The home writes the result from the
// configuration; "Negado." when the approval was denied.
func (a *App) setWindowFromHome(w *homepage.Window, sec int) (string, error) {
	return a.annexAfter(a.withHomeWindow(w, "", "o intervalo não foi mudado", func(b *App) int {
		code := b.setReauthWindow(sec)
		if code != 0 {
			fmt.Fprintln(a.stderr(), "EnvGuard: o intervalo não foi mudado.")
		}
		return code
	}))
}

// newRecoveryFromHome is Criar outra chave de recuperação on the home: the
// approval, when the vault has files, comes in the home's window (doc 06
// §29.2). Its error says which unused file to delete, so it is kept even
// when the approval was denied.
func (a *App) newRecoveryFromHome(w *homepage.Window, dir string) (string, error) {
	var msg string
	var err error
	denied, _ := a.withHomeWindow(w, "", "", func(b *App) int {
		msg, err = b.newRecoveryKey(dir)
		return 0
	})
	if err != nil {
		if strings.HasPrefix(denied, "Negado") {
			return "", fmt.Errorf("negado: %w", err)
		}
		return "", err
	}
	return a.annexAfter(msg, nil)
}

// newRecoveryKey creates a recovery key in dir (Downloads, when empty; doc 06
// §56) and, with one approval,
// re-encrypts every vault file for it, dropping the previous one. Only then
// the configuration points to the new key: a denied approval changes nothing
// but leaves the unused file, which the message names. The result, for the
// page, says where the new key is and asks to delete the previous one
// (achado 89 da bateria de QA).
func (a *App) newRecoveryKey(dir string) (string, error) {
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if dev.Annex != nil {
		return "", errOnWindows
	}
	path, err := recoveryPath(dir)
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
	acc := &request.Access{Add: []request.Holder{{Name: recoveryKeyName + " nova", Key: pub}}, Stay: a.whoOpens(dev, files, old)}
	if old != "" {
		acc.Leave = []request.Holder{{Name: recoveryKeyName + " antiga", Key: old}}
	}
	if len(files) == 0 {
		// What is protected from now on opens with it (doc 06 §58).
		if code := a.approveAccess(dev, "recovery-new", []string{"recuperacao", "nova"}, acc, func() error { return nil }); code != 0 {
			return "", fmt.Errorf("a chave nova não foi aplicada (a aprovação não foi concluída); apague %s", path)
		}
	} else {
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
			}, acc)
		if code != 0 {
			return "", fmt.Errorf("a chave nova não foi aplicada (a aprovação não foi concluída); apague %s", path)
		}
	}
	dev.Config.RecoveryRecipient = pub
	removable := keptIn(dev, path)
	dev.Config.RecoveryTrusted = pub // approved above
	now := time.Now().UnixMilli()
	openDoor(dev, pub, "", now)
	if old != "" {
		closeDoor(dev, old, now)
	}
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return "", fmt.Errorf("atualizar a configuração deste computador: %w", err)
	}
	_ = audit.Open(a.auditPath()).Append("recovery_created", "", map[string]any{"recipient": pub, "previous": old})
	if len(files) > 0 {
		a.setVaultRecovery(a.vaultRepo(dev), pub)
		if err := a.saveDoors(dev, pub, old); err != nil {
			return "", err
		}
	}
	// Only a previous key of this installation, by the key inside the file
	// (doc 06 §33.5): never another file with the same name.
	msg := recoveryCreatedText(path, a.previousRecoveryFiles(dev.Config), old != "", removable)
	fmt.Fprintln(a.stderr(), "EnvGuard: "+msg)
	return msg, nil
}

// recoveryCreatedText is the result of Criar outra chave de recuperação.
// The previous key no longer opens the files of now, but the history of the
// vault keeps versions encrypted for it too: it must go as well.
func recoveryCreatedText(path string, old []string, hadOld, removable bool) string {
	msg := "Chave de recuperação nova em " + path + ". Guarde-a fora do computador e apague o arquivo daqui."
	if removable {
		msg = "Chave de recuperação nova guardada e conferida em " + path + ". Agora tire o pendrive."
	}
	const history = "ela não abre os arquivos de agora, mas ainda abre as versões antigas guardadas no histórico do repositório"
	switch {
	case len(old) > 0:
		msg += " Chave anterior em " + strings.Join(old, ", ") + ": " + history + ". Apague em Configuração → Apagar a chave anterior."
	case hadOld:
		msg += " Se você guardou uma cópia da chave anterior, apague: " + history + "."
	}
	return msg
}

// includeRecovery adds the recovery key to vault files that do not open with
// it (one approval, in the home's window, doc 06 §29.2).
func (a *App) includeRecovery(w *homepage.Window) (string, error) {
	return a.withHomeWindow(w, "Pronto: todos os arquivos do cofre abrem com a chave de recuperação.", "a chave de recuperação não foi incluída", func(b *App) int {
		dev := b.loadDevice()
		if dev == nil || dev.Config.RecoveryRecipient == "" {
			fmt.Fprintln(b.stderr(), "erro: este computador não tem chave de recuperação")
			return 1
		}
		// Not by `recipients add`, which refuses the recovery key as the key of
		// a computer.
		pub := dev.Config.RecoveryRecipient
		code := b.reencrypt(dev, nil, "recipients-add", []string{"recipients", "add", pub}, b.homeVault().vaultFiles(),
			map[string]any{"action": "add", "recipient": pub},
			func(cur []string) []string {
				if slices.Contains(cur, pub) {
					return cur
				}
				return append(slices.Clone(cur), pub)
			}, &request.Access{Add: b.holders(dev, pub), Stay: b.whoOpens(dev, b.homeVault().vaultFiles(), pub)})
		if code != 0 {
			fmt.Fprintln(a.stderr(), "EnvGuard: a chave de recuperação não foi incluída.")
		}
		return code
	})
}
