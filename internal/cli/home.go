package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// cmdHome serves the local home page (doc 04 §4.2). The page never decrypts:
// editing and exporting start their own request, approved in a new window.
// On a computer not yet configured it opens the setup instead, like
// `envguard` alone: the Start menu shortcut runs `home`.
func (a *App) cmdHome(args []string) int {
	if len(args) == 0 {
		return a.start()
	}
	return a.runHome(args, "")
}

// start is `envguard` without arguments: the setup on a computer not yet
// configured, otherwise the home (doc 06, decision 5).
func (a *App) start() int {
	if p := a.devicePath(); p != "" {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return a.setupWeb()
		}
	}
	return a.runHome(nil, "")
}

// initFromHome is `envguard init` without options: the home opens "Proteger
// um projeto" for the current folder (doc 06 §13.1); nothing is done here.
func (a *App) initFromHome() int {
	if a.loadDeviceQuiet() == nil {
		fmt.Fprintln(a.stderr(), "erro: este computador ainda não foi configurado. Comece com: envguard (num terminal fora do agente de IA)")
		return 1
	}
	return a.runHome(nil, homepage.ProtectStart(a.cwd()))
}

func (a *App) runHome(args []string, startPath string) int {
	stderr := a.stderr()
	fs := a.flagSet("home")
	var scan stringList
	fs.Var(&scan, "scan", "pasta para procurar arquivos .env.enc (pode repetir)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: argumentos inesperados")
		return 2
	}
	for _, d := range scan {
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			fmt.Fprintf(stderr, "erro: %s não é uma pasta\n", d)
			return 2
		}
	}
	path := a.auditPath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível determinar o arquivo de auditoria")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	open := a.openPage
	a.send = newVaultSender(a)
	defer func() {
		// Closing the home waits for the sending in progress (doc 06 §25.2).
		a.send.wait(2 * vault.GitTimeout)
		a.send = nil
	}()
	hv := &homeVault{a: a}
	hv.startSync()
	hu := newHomeUpdate(a)
	hu.checkOnOpen()
	un := newHomeUninstall(a)
	aw := &homeAppWindow{a: a, stop: ctx.Done()}
	closeHome := make(chan struct{})
	go func() {
		select {
		case <-hu.done:
		case <-un.stopped:
		}
		close(closeHome)
	}()
	inst := install.Current()
	srv := &homepage.Server{
		Notice:         a.send.takeAlert,
		Vault:          hv.view,
		VaultSync:      hv.sync,
		VaultTest:      hv.test,
		VaultConnect:   hv.connect,
		VaultCreate:    hv.create,
		VaultCheckKey:  hv.checkKey,
		VaultGrant:     hv.grant,
		VaultRevoke:    hv.revoke,
		VaultRemove:    hv.removeEntry,
		VaultLink:      hv.link,
		VaultMove:      hv.move,
		LinkCandidates: hv.linkCandidates,
		ProtectPlan:    a.protectPlan,
		SetWindow:      a.setWindowFromHome,
		PasskeyAdd: func(kind, name string) {
			if err := a.addPasskey(kind, name); err != nil {
				fmt.Fprintf(stderr, "EnvGuard: a passkey não foi cadastrada: %v\n", err)
			}
		},
		PasskeyRemove: func(id string) {
			if err := a.removePasskey(id); err != nil {
				fmt.Fprintf(stderr, "EnvGuard: a passkey não foi removida: %v\n", err)
			}
		},
		PasskeyPreferred: a.setPreferredPasskey,
		PasskeyHintOff:   a.hidePasskeyHint,
		Update:           hu.view,
		UpdateCheck:      hu.check,
		UpdateInstall:    hu.install,
		UpdateAuto:       hu.setCheckOnOpen,
		AppWindow:        aw.view,
		AppWindowSet:     aw.set,
		AppWindowClear:   aw.clear,
		Notices:          a.noticesView,
		NoticesSet:       a.setNotices,
		NoticesTest:      a.testNotice,
		NoticesRegister:  a.registerWSLNotices,
		Uninstall:        un.view,
		UninstallRun:     un.run,
		RemoveHook:       un.removeHook,
		Uninstalled:      un.finished,
		Stop:             closeHome,
		StartPath:        startPath,
		SinglePort:       a.homePort(),
		Install:          inst.ID,
		InstallName:      inst.Name(),
		InstallSide:      inst.Side,
		TitleSide:        a.HomePort >= 0 && inst.OtherSide(), // tests (HomePort -1) never look at /mnt/c
		NewRecovery:      a.newRecoveryKey,
		IncludeRecovery:  a.includeRecovery,
		Protect:          a.protect,
		UploadStore:      a.uploadStore,
		Organize:         a.organizeList,
		OrganizeLink:     a.organizeLink,
		OrganizeTag:      a.organizeTag,
		SetTag:           a.setTag,
		FolderDefault:    a.homeDefault,
		SetDefault:       a.setDefault,
		Delete:           a.deleteFiles,
		DeleteInfo:       a.deleteInfo,
		VaultMap:         a.vaultMap,
		Registry:         a.homeRegistry,
		RenameProject:    a.renameProject,
		JoinProject:      a.joinProjects,
		AddFolder:        a.addProjectFolder,
		RemoveFolder:     a.removeProjectFolder,
		Migrate:          a.migrate,
		Resign:           a.resignRegistry,
		AuditPath:        path,
		Status:           a.homeStatus,
		Scan:             scan,
		OpenBrowser:      open,
		Out:              stderr,
		Summary:          shortField,
		Export: func(files []string) error {
			msg, err := a.exportFiles(ctx, opExportAll, files, "envguard home")
			if err != nil {
				fmt.Fprintf(stderr, "exportação: %v\n", err)
				return err
			}
			fmt.Fprintf(stderr, "EnvGuard: %s\n", msg)
			return nil
		},
		Edit: func(file string) error { return a.editFromHome(file) },
	}
	if err := srv.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	select {
	case <-hu.done:
		hu.mu.Lock()
		exe := hu.installed
		hu.mu.Unlock()
		return a.reopenHome(exe, args)
	default:
	}
	return 0
}

func (a *App) homePort() int {
	switch {
	case a.HomePort < 0:
		return 0
	case a.HomePort > 0:
		return a.HomePort
	}
	// ENVGUARD_HOME_PORT moves the home of an isolated environment (tests,
	// spikes) away from the real one, like ENVGUARD_DEVICE.
	if p, err := strconv.Atoi(os.Getenv("ENVGUARD_HOME_PORT")); err == nil && p > 0 && p < 65536 {
		return p
	}
	// One port per installation (doc 06 §20.5): Windows 47613, WSL 47614.
	return install.Current().HomePort()
}

// reopenHome starts the home of the executable just installed at exe, in this
// terminal. Never os.Executable here: after the swap it may name the old file.
func (a *App) reopenHome(exe string, args []string) int {
	if exe == "" {
		fmt.Fprintln(a.stderr(), "EnvGuard: atualizado. Abra a home de novo: envguard")
		return 0
	}
	cmd := exec.Command(exe, append([]string{"home"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(a.stderr(), "EnvGuard: atualizado, mas a home nova não abriu (%v). Rode: envguard\n", err)
		return 1
	}
	return 0
}

// homeStatus reads the device on every page load; it exposes no secret.
func (a *App) homeStatus() homepage.Status {
	st := homepage.Status{DevicePath: a.devicePath()}
	if st.DevicePath == "" {
		return st
	}
	dev, err := keystore.Load(st.DevicePath)
	if err != nil {
		if !os.IsNotExist(err) {
			st.Error = err.Error()
		}
		return st
	}
	a.adoptVaultRecovery(dev)
	cfg := dev.Config
	st.Configured = true
	st.TOTP = cfg.Method == keystore.MethodTOTP
	st.Method = "login Google"
	if st.TOTP {
		st.Method = "app autenticador"
	} else {
		st.Emails = cfg.AllowedEmails
	}
	st.Window = formatWindow(cfg.ReauthWindowSec)
	st.WindowSec = cfg.ReauthWindowSec
	st.Windows = runtime.GOOS == "windows"
	st.Passkeys = passkeyViews(cfg)
	st.PasskeyHint = len(cfg.Passkeys) == 0 && !cfg.NoPasskeyHint
	st.PasskeyComputer = release.ComputerPasskeyName()
	st.RecoveryRecipient = cfg.RecoveryRecipient
	st.DeviceRecipient = dev.Recipient()
	if st.RecoveryRecipient != "" {
		st.RecoveryFile = findRecoveryFile()
	}
	return st
}

// findRecoveryFile looks for a recovery key the setup left on this computer:
// Downloads first (where the setup writes it), then the home folder (older
// versions). Only names are checked; the file is never read.
func findRecoveryFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, dir := range []string{filepath.Join(home, "Downloads"), home} {
		matches, _ := filepath.Glob(filepath.Join(dir, "recuperacao-envguard*.txt"))
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

// editFromHome is Editar on the home: the edit prints its errors, as in the
// terminal; the home also shows the last one, so a click never ends in silence.
// target may carry the variable the editor opens at, when the click was on a
// name in "▸ nomes" (doc 06 §27.4; homepage.EditTarget).
func (a *App) editFromHome(target string) error {
	file, key := homepage.SplitEditTarget(target)
	var buf bytes.Buffer
	b := *a
	b.Stderr = io.MultiWriter(a.stderr(), &buf)
	if b.editWith(file, "envguard home", false, key) == 0 {
		return nil
	}
	return errors.New(lastError(buf.String(), "a edição não foi concluída"))
}

// lastError is the last "erro: …" line of out, without the prefix.
func lastError(out, fallback string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "erro") {
			if m := strings.TrimSpace(strings.TrimPrefix(l, "erro:")); m != "" {
				return m
			}
		}
	}
	return fallback
}
