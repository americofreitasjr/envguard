package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/setup"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// setupWeb runs `envguard setup` without flags: the whole configuration happens on
// a local page (Google login or authenticator app, then the recovery key).
func (a *App) setupWeb() int {
	stderr, stdout := a.stderr(), a.stdout()
	path := a.devicePath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível achar a pasta de configuração deste computador")
		return 1
	}
	if _, err := os.Stat(path); err == nil {
		fmt.Fprintf(stderr, "erro: este computador já está configurado (%s)\n", path)
		fmt.Fprintln(stderr, "Para o cofre, abra a home (envguard) → Cofre.")
		return 1
	}
	open := a.OpenBrowser
	if open == nil {
		open = release.DefaultOpenBrowser
	}
	inst := install.Current()
	var dev *keystore.Device
	srv := &setup.Server{
		ClientID:      DefaultClientID,
		ClientSecret:  DefaultClientSecret,
		OpenBrowser:   open,
		Out:           stderr,
		Now:           a.Now,
		Account:       inst.Host,
		Hostname:      inst.Name(),
		SameVault:     a.sameVault(),
		CheckRecovery: checkRecoveryFile,
		Save: func(cfg keystore.Config) (string, error) {
			d, err := keystore.New(cfg)
			if err != nil {
				return "", err
			}
			if err := keystore.Save(path, d); err != nil {
				return "", err
			}
			dev = d
			fields := map[string]any{"method": cfg.Method, "recipient": d.Recipient()}
			if len(cfg.AllowedEmails) > 0 {
				fields["emails"] = cfg.AllowedEmails
			}
			_ = audit.Open(a.auditPath()).Append("setup", "", fields)
			return d.Recipient(), nil
		},
		TestVault: func(remote string) error {
			if _, err := exec.LookPath("git"); err != nil {
				return vault.ErrNoGit
			}
			empty, err := vault.LsRemote(context.Background(), remote)
			if err != nil {
				return err
			}
			if empty {
				return errors.New("o remote está vazio; num primeiro computador, escolha começar um cofre novo e conecte o remote depois")
			}
			return nil
		},
		PrepareVault: func(remote string) (int, error) {
			repo := &vault.Repo{Dir: a.vaultDir(), Remote: remote}
			if remote == "" {
				if _, err := exec.LookPath("git"); err != nil {
					return 0, nil // the vault is created by the first init, which explains
				}
				return 0, repo.Ensure()
			}
			if err := vault.Clone(context.Background(), remote, repo.Dir); err != nil {
				return 0, err
			}
			return len(repo.Files()), nil
		},
		CreateRecovery: func() (string, error) {
			if dev == nil {
				return "", errors.New("a configuração deste computador ainda não foi salva")
			}
			p, err := recoveryPath()
			if err != nil {
				return "", err
			}
			if _, err := a.writeRecovery(dev, p); err != nil {
				return "", err
			}
			return p, nil
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := srv.Run(ctx)
	if err != nil {
		if setup.IsCanceled(err) {
			fmt.Fprintln(stderr, "Configuração cancelada; nada foi salvo.")
			return 1
		}
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Computador configurado (%s).\n", path)
	fmt.Fprintf(stdout, "Chave deste computador (pública, não é segredo): %s\n", res.PublicKey)
	if dev != nil && res.Name != "" {
		if repo := a.vaultRepo(dev); repo.Exists() {
			a.setComputerName(repo, dev.Recipient(), res.Name)
		}
	}
	switch {
	case res.VaultError != "":
		fmt.Fprintf(stderr, "aviso: o cofre não foi preparado: %s\n", res.VaultError)
	case res.RecoverWith != "":
		return a.recoverVault(res.RecoverWith, res.Rotate)
	case res.SameVault && res.AccessError == "":
		fmt.Fprintf(stdout, "Cofre trazido de %s (%d arquivos). A home do Windows abriu em Cofre → Dar acesso: confira o final da chave, aprove e depois, aqui, home → Cofre → Sincronizar.\n", res.VaultRemote, res.VaultFiles)
	case res.VaultRemote != "":
		fmt.Fprintf(stdout, "Cofre trazido de %s (%d arquivos). Falta dar acesso a este computador: no outro, home → Cofre → Dar acesso.\n", res.VaultRemote, res.VaultFiles)
	}
	if res.RecoveryPath != "" {
		fmt.Fprintf(stdout, "Chave de recuperação em %s: copie para fora deste computador e apague daqui.\n", res.RecoveryPath)
	}
	fmt.Fprintln(stdout, "Próximo passo: envguard (abre a home; lá, Proteger um projeto).")
	return 0
}

// recoveryPath picks a new file in Downloads (or the home folder when there is
// none), never an existing one. The home checks there whether it is still on
// this computer (doc 06 §13.2-18).
func recoveryPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(filepath.Join(home, "Downloads")); err == nil && info.IsDir() {
		home = filepath.Join(home, "Downloads")
	}
	for i := 1; i < 100; i++ {
		name := "recuperacao-envguard.txt"
		if i > 1 {
			name = fmt.Sprintf("recuperacao-envguard-%d.txt", i)
		}
		p := filepath.Join(home, name)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p, nil
		}
	}
	return "", errors.New("não foi possível escolher um nome para a chave de recuperação")
}
