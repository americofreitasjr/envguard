package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/setup"
)

// setupWeb runs `envguard setup` without flags: the whole configuration happens on
// a local page (Google login or authenticator app, then the recovery key).
func (a *App) setupWeb() int {
	stderr, stdout := a.stderr(), a.stdout()
	path := a.devicePath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível determinar o arquivo do dispositivo")
		return 1
	}
	if _, err := os.Stat(path); err == nil {
		fmt.Fprintf(stderr, "erro: dispositivo já configurado em %s\n", path)
		return 1
	}
	open := a.OpenBrowser
	if open == nil {
		open = release.DefaultOpenBrowser
	}
	host, _ := os.Hostname()
	var dev *keystore.Device
	srv := &setup.Server{
		ClientID:     DefaultClientID,
		ClientSecret: DefaultClientSecret,
		OpenBrowser:  open,
		Out:          stderr,
		Now:          a.Now,
		Account:      host,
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
		CreateRecovery: func() (string, error) {
			if dev == nil {
				return "", errors.New("dispositivo ainda não salvo")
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
	fmt.Fprintf(stdout, "Dispositivo configurado em %s\n", path)
	fmt.Fprintf(stdout, "Chave pública deste dispositivo: %s\n", res.PublicKey)
	if res.RecoveryPath != "" {
		fmt.Fprintf(stdout, "Chave de recuperação gravada em %s\n", res.RecoveryPath)
		fmt.Fprintln(stderr, "aviso: leve a chave de recuperação para fora da máquina e apague-a daqui")
	} else {
		fmt.Fprintln(stderr, "aviso: sem chave de recuperação; crie com: envguard recovery create --out <arquivo>")
	}
	return 0
}

// recoveryPath picks a new file in the home directory, never an existing one.
func recoveryPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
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
