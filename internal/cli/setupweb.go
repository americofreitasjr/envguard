package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/setup"
	"github.com/americofreitasjr/envguard/internal/vault"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

// setupWeb runs `envguard setup` without flags: the whole configuration happens on
// a local page (Google login or authenticator app, then the recovery key).
// detached is the setup apart from the terminal (setup --janela, doc 06
// §29.7): it goes on to the home in the same process and window.
func (a *App) setupWeb(detached bool) int {
	stderr := a.stderr()
	path := a.devicePath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível achar a pasta de configuração deste computador")
		return 1
	}
	if _, err := os.Stat(path); err == nil {
		fmt.Fprintf(stderr, "erro: este computador já está configurado (%s)\n", path)
		fmt.Fprintln(stderr, "Para o cofre, abra o EnvGuard (envguard) → Cofre.")
		return 1
	}
	if !detached && a.givesTerminalBack() {
		return a.startDetachedSetup()
	}
	if detached {
		a.apart = true
	}
	if detached && !a.Window {
		// Apart from the terminal, what would go there goes to home.log.
		out := winmode.Open(a.auditPath())
		a.Stdout, a.Stderr = out, out
		code := a.setupWebHere(path, true)
		out.Finish(code)
		return code
	}
	return a.setupWebHere(path, detached)
}

// setupWebHere is the setup served by this process, then its home.
func (a *App) setupWebHere(path string, detached bool) int {
	stderr, stdout := a.stderr(), a.stdout()
	open := a.openAppPage
	inst := install.Current()
	// The fixed port is held from here to the end of the home (doc 06
	// §29.7): the setup and then the home answer on it, never free between
	// them. Taken by another process: the setup asks it as before.
	ho := &setupHandoff{ready: make(chan struct{}), gone: make(chan struct{}), assumeWindow: detached && a.tracksWindow()}
	defer close(ho.gone)
	single := a.homePort()
	if single > 0 {
		if f, err := instance.ListenFixed(single, inst.ID); err == nil {
			ho.fixed = f
			defer f.Close()
			single = 0
		}
	}
	var dev *keystore.Device
	un := newHomeUninstall(a)
	srv := &setup.Server{
		Uninstall:    &setup.Uninstall{View: un.setupView, Run: un.setupRun},
		ClientID:     DefaultClientID,
		ClientSecret: DefaultClientSecret,
		OpenBrowser:  open,
		Out:          stderr,
		Now:          a.Now,
		Account:      inst.Name(),
		AppIssuer:    instance.Display(),
		Hostname:     inst.Name(),
		SameVault:    a.sameVault(),
		SinglePort:   single,
		Fixed:        ho.fixed,
		Next:         ho.next,
		Ended:        ho.gone,
		// The phone as the method, first and recommended (doc 06 §40.3).
		Phone:         &setup.PhoneSetup{HTTP: a.PhoneHTTP, Page: a.PhonePage, Computer: inst.Name(), Poll: a.PhonePoll},
		Install:       inst.ID,
		HomeNext:      true,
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
		TestNewVault: func(remote string) error {
			var kind vault.RemoteState
			var err error
			// One git at a time, apart from the page's handling (doc 06
			// §25.8, §30.4).
			setupGit(func() { kind, err = vault.RemoteKind(context.Background(), remote) })
			switch {
			case err != nil:
				return err
			case kind == vault.RemoteVault:
				return setup.ErrRepoHasVault
			case kind == vault.RemoteContent:
				return setup.ErrRepoHasContent
			}
			return nil
		},
		TestVault: func(remote string) error {
			if _, err := exec.LookPath("git"); err != nil {
				return vault.ErrNoGit
			}
			var empty bool
			var err error
			setupGit(func() { empty, err = vault.LsRemote(context.Background(), remote) })
			if err != nil {
				return err
			}
			if empty {
				return setup.ErrVaultEmpty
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
		// Abrir a pasta and Já guardei: apagar daqui (doc 06 §30.9): only
		// the file this setup created, checked against its public key.
		OpenFolder: func(dir string) error { return openFolder(dir) },
		DeleteRecovery: func(p string) error {
			if dev == nil {
				return errors.New("a configuração deste computador ainda não foi salva")
			}
			return removeRecoveryFile(p, dev.Config.RecoveryRecipient)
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
			dev.Config.RecoveryTrusted = dev.Config.RecoveryRecipient
			if err := keystore.Update(path, dev); err != nil {
				return "", err
			}
			return p, nil
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	res, err := srv.Run(ctx)
	stop()
	if err != nil {
		switch {
		case errors.Is(err, setup.ErrUninstalled):
			fmt.Fprintln(stderr, "O EnvGuard foi removido deste computador.")
			un.finishProfile(15 * time.Second)
			return 0
		case setup.IsCanceled(err):
			fmt.Fprintln(stderr, "Configuração cancelada; nada foi salvo.")
			return 1
		case errors.Is(err, setup.ErrAlreadyOpen):
			// The setup already said it opened the other window again.
			return 0
		case errors.Is(err, setup.ErrConfiguredElsewhere):
			fmt.Fprintln(stderr, "Este computador foi configurado em outra janela; nada foi salvo nesta.")
			return 1
		}
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	// The key pasted in "Perdi meu computador" never outlives this setup and
	// its home (doc 06 §33.6), whatever path is taken below.
	defer wipeBytes(res.RecoverKey)
	fmt.Fprintf(stdout, "Computador configurado (%s).\n", path)
	fmt.Fprintf(stdout, "Chave deste computador (pública, não é segredo): %s\n", res.PublicKey)
	if dev != nil && res.Name != "" {
		if repo := a.vaultRepo(dev); repo.Exists() {
			a.setComputerName(repo, dev.Recipient(), res.Name)
		}
	}
	if res.Follows {
		a.handoff = ho
		defer func() { a.handoff = nil }()
	}
	switch {
	case res.VaultError != "":
		fmt.Fprintf(stderr, "aviso: o cofre não foi preparado: %s\n", res.VaultError)
	case (res.RecoverWith != "" || len(res.RecoverKey) > 0) && res.Follows:
		// The window goes from the setup to a one-time address of the home
		// that starts the opening of the vault there (doc 06 §29.7). A key
		// pasted stays in memory until that action ends, or the home closes
		// without it (doc 06 §33.6).
		with, rotate := res.RecoverWith, res.Rotate
		key := newHeldKey(res.RecoverKey)
		defer key.wipe()
		ho.first = &homepage.FirstAction{
			Page:  "/cofre",
			What:  "abrir o cofre com a chave de recuperação",
			Later: "A aprovação para abrir o cofre abriu numa nova janela.",
			Run: func(w *homepage.Window) (string, error) {
				return a.recoverFromHome(w, with, key, rotate)
			},
		}
		return a.openHomeAt("/cofre", "Abrindo o EnvGuard no Cofre: aprove a abertura do cofre com a chave de recuperação.")
	case res.RecoverWith != "" || len(res.RecoverKey) > 0:
		key := newHeldKey(res.RecoverKey)
		code := 0
		if k := key.bytes(); len(k) > 0 {
			code = a.recoverVaultKey(k, res.Rotate)
		} else {
			code = a.recoverVault(res.RecoverWith, res.Rotate)
		}
		key.wipe()
		if code != 0 {
			return code
		}
		// The next step is on the Cofre page: take the access of the lost
		// computer (novo 21 da terceira rodada de QA).
		return a.openHomeAt("/cofre", "Abrindo o EnvGuard no Cofre: em Computadores com acesso, tire o acesso do computador perdido.")
	case res.SameVault && res.AccessError == "" && srv.SameVault != nil:
		// The home of this process opens on the Cofre and waits for the
		// access, syncing by itself (doc 06 §35.2, decision 78).
		fmt.Fprintf(stdout, "Cofre trazido de %s (%d arquivos). O EnvGuard do %s abriu em Cofre → Dar acesso: confira o final da chave e aprove; o EnvGuard deste lado espera o acesso.\n", res.VaultRemote, res.VaultFiles, srv.SameVault.Side)
		a.accessWait = &accessWait{side: srv.SameVault.Side, where: srv.SameVault.Where}
		return a.openHomeAt("/cofre", "Abrindo o EnvGuard no Cofre: ele espera o acesso e continua sozinha.")
	case res.VaultRemote != "":
		fmt.Fprintf(stdout, "Cofre trazido de %s (%d arquivos). Falta dar acesso a este computador: no outro, EnvGuard → Cofre → Dar acesso.\n", res.VaultRemote, res.VaultFiles)
	}
	if res.ConnectTo != "" && res.VaultError == "" {
		fmt.Fprintf(stdout, "Cofre novo, com a cópia em %s; se o envio falhar, o EnvGuard mostra Tentar de novo.\n", res.ConnectTo)
	}
	if res.RecoveryPath != "" && !res.RecoveryDeleted {
		fmt.Fprintf(stdout, "Chave de recuperação em %s: copie para fora deste computador e apague daqui.\n", res.RecoveryPath)
	}
	return a.openHomeAfterSetup()
}

// setupJobs is the setup's single git worker (doc 06 §25.8, §30.4): the
// page's handler hands git over and waits, and two pages never run git at
// the same time.
var (
	setupJobs     chan func()
	setupJobsOnce sync.Once
)

func setupGit(job func()) {
	setupJobsOnce.Do(func() {
		setupJobs = make(chan func())
		go func() {
			for j := range setupJobs {
				j()
			}
		}()
	})
	done := make(chan struct{})
	setupJobs <- func() { defer close(done); job() }
	<-done
}

// openHomeAfterSetup opens the home in this same process when the setup ends
// well (achado 15 da bateria de QA): the setup page says so (HomeNext), and
// whoever started from the shortcut has no terminal to type envguard in. The
// fixed port is free again: the setup closed it before returning.
func (a *App) openHomeAfterSetup() int {
	return a.openHomeAt("", "Abrindo o EnvGuard (lá, Proteger um projeto).")
}

// openHomeAt is openHomeAfterSetup starting at the page start.
func (a *App) openHomeAt(start, msg string) int {
	if a.homeAfterSetup != nil {
		a.homeStart = start
		return a.homeAfterSetup()
	}
	fmt.Fprintln(a.stdout(), msg)
	if h := a.handoff; h != nil {
		// The home of this process, on the fixed port the setup held and in
		// the setup's window: neither asked of another home nor opened anew.
		h.start = start
		return a.serveHome(nil, start, h.assumeWindow)
	}
	return a.runHome(nil, start)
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
