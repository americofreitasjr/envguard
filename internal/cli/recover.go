package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Perdi meu computador (doc 06 J5, §13.2-2): on a new computer whose vault came
// from the remote, the recovery key opens the vault for this computer's key. The
// recovery key was exposed (the pendrive met a new computer), so by default a new
// one replaces it in the same approval.

// checkRecoveryFile validates a recovery key file without keeping it.
// Its messages go to the terminal as they are (the setup page has its own),
// without the error of the system or of age (achado 5 da bateria de QA).
func checkRecoveryFile(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("não achei a chave de recuperação em %s; confira o caminho (por exemplo, se o pendrive está conectado)", path)
	case err != nil:
		return fmt.Errorf("não foi possível abrir %s; confira se este usuário pode ler o arquivo", path)
	case info.IsDir():
		return fmt.Errorf("%s é uma pasta; informe o arquivo da chave de recuperação (por exemplo, recuperacao-envguard.txt)", path)
	}
	id, err := loadIdentityFile(path)
	if err != nil {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			return fmt.Errorf("não foi possível abrir %s; confira se este usuário pode ler o arquivo", path)
		}
		return fmt.Errorf("%s não é uma chave de recuperação do EnvGuard", path)
	}
	if _, ok := id.(*age.X25519Identity); !ok {
		return fmt.Errorf("%s não é uma chave de recuperação do EnvGuard", path)
	}
	return nil
}

// recoverVault gives this computer access to every vault file using the recovery
// key, with one approval; with rotate, a new recovery key (in Downloads) replaces
// the old one in the same re-encryption.
func (a *App) recoverVault(identityPath string, rotate bool) int {
	stderr, stdout := a.stderr(), a.stdout()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	if err := checkRecoveryFile(identityPath); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	id, _ := loadIdentityFile(identityPath)
	oldRec := id.(*age.X25519Identity).Recipient().String()
	repo := &vault.Repo{Dir: a.vaultDir()}
	var files []string
	for _, rel := range repo.Files() {
		files = append(files, filepath.Join(repo.Dir, filepath.FromSlash(rel)))
	}
	if len(files) == 0 {
		fmt.Fprintln(stdout, "O cofre não tem arquivos para abrir.")
		return 0
	}
	newRec, newPath := "", ""
	if rotate {
		p, err := recoveryPath()
		if err != nil {
			fmt.Fprintf(stderr, "erro: %v\n", err)
			return 1
		}
		pub, err := writeRecoveryFile(p)
		if err != nil {
			fmt.Fprintf(stderr, "erro: %v\n", err)
			return 1
		}
		newRec, newPath = pub, p
	}
	self := dev.Recipient()
	fmt.Fprintln(stdout, "Abrindo o cofre para este computador com a chave de recuperação (pede aprovação).")
	code := a.reencrypt(dev, id, "recipients-recover", []string{"recovery", "restore"}, files,
		map[string]any{"action": "recover", "recipient": self, "new_recovery": newRec},
		func(cur []string) []string {
			var out []string
			hasSelf, hasNew := false, newRec == ""
			for _, r := range cur {
				if newRec != "" && r == oldRec {
					continue
				}
				hasSelf = hasSelf || r == self
				hasNew = hasNew || r == newRec
				out = append(out, r)
			}
			if !hasSelf {
				out = append(out, self)
			}
			if !hasNew {
				out = append(out, newRec)
			}
			return out
		})
	if code != 0 {
		if newPath != "" {
			fmt.Fprintf(stderr, "aviso: o cofre não mudou e a chave antiga continua valendo; apague o arquivo não usado %s\n", newPath)
		}
		return code
	}
	// The key given here (a pendrive, or pasted) is never kept as a path of
	// this computer, nor registered as a key this installation created
	// (doc 06 §33.5): "Apagar a chave anterior" never reaches it.
	dev.Config.RecoveryRecipient, dev.Config.RecoveryFile = oldRec, ""
	if newRec != "" {
		dev.Config.RecoveryRecipient, dev.Config.RecoveryFile = newRec, newPath
	}
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar a configuração deste computador: %v\n", err)
		return 1
	}
	if newRec != "" {
		_ = audit.Open(a.auditPath()).Append("recovery_created", "", map[string]any{"recipient": newRec})
	}
	a.setVaultRecovery(a.vaultRepo(dev), dev.Config.RecoveryRecipient)
	fmt.Fprintln(stdout, "Seus segredos voltaram: este computador abre o cofre.")
	if newPath != "" {
		fmt.Fprintf(stdout, "Nova chave de recuperação em %s; a antiga deixou de abrir o cofre. Copie a nova para fora deste computador e apague daqui.\n", newPath)
	}
	fmt.Fprintln(stdout, "Agora tire o acesso do computador perdido: home → Cofre → Computadores com acesso → Tirar acesso. E troque as senhas e chaves dos projetos na origem.")
	return 0
}
