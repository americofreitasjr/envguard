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
	acc := &request.Access{Add: []request.Holder{{Name: recoveryKeyName + " nova", Key: pub}}, Stay: a.whoOpens(dev, files)}
	// The previous one goes on opening until the person checks the new one and
	// closes it (doc 06 §58.8). Only one nobody approved leaves now.
	stays := old != "" && approvedKey(dev, old)
	if old != "" && !stays {
		acc.Leave = []request.Holder{{Name: recoveryKeyName + " não conferida", Key: old}}
	}
	removable := false
	save := func() error {
		newRecovery(dev, pub, path)
		removable = keptIn(dev, path)
		if old != "" && !stays {
			closeDoor(dev, old, time.Now().UnixMilli())
		}
		return keystore.Update(a.devicePath(), dev)
	}
	argv := []string{"recuperacao", "nova"}
	code := 0
	if len(files) == 0 {
		// What is protected from now on opens with it (doc 06 §58).
		code = a.approveAccess(dev, "recovery-new", argv, acc, save)
	} else {
		code = a.reencrypt(dev, nil, "recovery-new", argv, files,
			map[string]any{"action": "recovery", "recipient": pub, "previous": old},
			func(cur []string) []string {
				out := slices.DeleteFunc(slices.Clone(cur), func(r string) bool { return r == pub || r == old && !stays })
				return append(out, pub)
			}, acc, save)
	}
	if code != 0 {
		return "", fmt.Errorf("a chave nova não foi aplicada (a aprovação não foi concluída); apague %s", path)
	}
	_ = audit.Open(a.auditPath()).Append("recovery_created", "", map[string]any{"recipient": pub, "previous": old})
	if len(files) > 0 {
		a.setVaultRecovery(a.vaultRepo(dev), pub)
	}
	if err := a.saveDoors(dev, pub, old); err != nil {
		return "", err
	}
	if id, err := recoveryFrom(path); err != nil || a.testRecovery(id) != nil {
		return "", fmt.Errorf("a chave nova em %s não abriu o cofre no teste; crie outra. As que você já tinha continuam abrindo", path)
	}
	// Only a previous key of this installation, by the key inside the file
	// (doc 06 §33.5): never another file with the same name.
	msg := recoveryCreatedText(path, stays, removable)
	fmt.Fprintln(a.stderr(), "EnvGuard: "+msg)
	return msg, nil
}

// recoveryCreatedText is the result of Criar outra chave de recuperação.
func recoveryCreatedText(path string, oldStays, removable bool) string {
	msg := "Chave de recuperação nova em " + path + ". Guarde-a fora do computador e apague o arquivo daqui."
	if removable {
		msg = "Chave de recuperação nova guardada e conferida em " + path + ". Agora tire o pendrive."
	}
	switch {
	case oldStays && removable:
		msg += " A anterior continua abrindo o cofre. Quando quiser, feche em Configuração → Fechar a chave anterior."
	case oldStays:
		msg += " A anterior continua abrindo o cofre até você conferir a nova e fechar a anterior em Configuração."
	}
	return msg
}
