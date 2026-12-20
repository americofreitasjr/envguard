package cli

import (
	"context"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/update"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

// homeUpdate is the state of "Verificar atualização" while the home is open.
// Nothing is written to disk: the next home checks again (doc 06 §10).
type homeUpdate struct {
	a       *App
	client  *http.Client
	mu      sync.Mutex
	checked bool
	busy    bool
	rel     *update.Release
	err     string
	done    chan struct{} // closed after a successful install: the home reopens
	once    sync.Once
	// installed is the path the new version was written to. The home reopens
	// from it: after the swap, os.Executable on Linux names the old file
	// (envguard.old), which would reopen the previous version.
	installed string
	// own is the home's OwnWindow: the approval of the update opens in a
	// window of its own (the home is replaced by the new version), and the
	// home offers the way back to it (doc 06 §29.2).
	own func(url string)
}

func newHomeUpdate(a *App) *homeUpdate {
	return &homeUpdate{a: a, client: &http.Client{Timeout: 60 * time.Second}, done: make(chan struct{})}
}

// checkOnOpen runs one check in the background unless turned off.
func (u *homeUpdate) checkOnOpen() {
	if dev := u.a.loadDeviceQuiet(); dev != nil && dev.Config.NoUpdateCheck {
		return
	}
	if strings.Contains(Version, "dev") {
		return
	}
	go u.check()
}

func (u *homeUpdate) check() {
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		return
	}
	u.busy = true
	u.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rel, err := update.Latest(ctx, u.client, Version)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.busy, u.checked, u.rel, u.err = false, true, rel, ""
	if err != nil {
		u.err = err.Error()
	}
}

func (u *homeUpdate) view() homepage.UpdateView {
	u.mu.Lock()
	defer u.mu.Unlock()
	v := homepage.UpdateView{Current: Version, Checking: u.busy, Checked: u.checked, Error: u.err,
		CanInstall: update.CanInstall(), Which: whichExecutable(), CheckOnOpen: true}
	if dev := u.a.loadDeviceQuiet(); dev != nil {
		v.CheckOnOpen = !dev.Config.NoUpdateCheck
	}
	if u.rel != nil {
		v.Latest = u.rel.Version
		v.Command = installCommand(u.rel.Tag)
	}
	return v
}

// setCheckOnOpen changes only whether the home looks for updates when it opens:
// it does not decide who can release the secrets, so it needs no approval.
func (u *homeUpdate) setCheckOnOpen(on bool) error {
	dev := u.a.loadDevice()
	if dev == nil {
		return fmt.Errorf("este computador ainda não foi configurado")
	}
	dev.Config.NoUpdateCheck = !on
	return keystore.Update(u.a.devicePath(), dev)
}

// install downloads and verifies the new binary, asks for the code or the
// login, swaps the executable and asks the home to reopen.
func (u *homeUpdate) install() {
	stderr := u.a.stderr()
	u.mu.Lock()
	rel := u.rel
	u.mu.Unlock()
	if rel == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintf(stderr, "EnvGuard: não foi possível achar o executável: %v\n", err)
		return
	}
	names, paths := updateTargets(runtime.GOOS, exe, winmode.On(), rel)
	fmt.Fprintf(stderr, "EnvGuard: baixando a versão %s…\n", rel.Version)
	files, err := update.DownloadFiles(ctx, u.client, rel, Version, names)
	if err != nil {
		fmt.Fprintf(stderr, "EnvGuard: atualização cancelada: %v\n", err)
		u.fail(err)
		return
	}
	b := *u.a
	b.ownWindow = u.own
	code := b.authorizeNoFile("update", "updated", []string{"update", rel.Tag}, func() (map[string]any, error) {
		targets := make([]update.Target, len(names))
		for i, n := range names {
			targets[i] = update.Target{Path: paths[i], Data: files[n]}
		}
		olds, err := update.InstallAll(targets)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(stderr, "EnvGuard: atualizado para %s (%s: %s). A versão anterior ficou em %s.\n", rel.Version, whichExecutable(), strings.Join(paths, ", "), strings.Join(olds, ", "))
		return map[string]any{"from": Version, "to": rel.Version, "executable": exe}, nil
	})
	if code == 0 {
		if runtime.GOOS == "windows" {
			refreshWindowsRegistration(paths[0], stderr)
		} else if notify.IsWSL() {
			refreshWSLRegistration(paths[0], stderr)
		}
		u.mu.Lock()
		u.installed = exe
		u.mu.Unlock()
		u.once.Do(func() { close(u.done) })
	}
}

// updateTargets are the release files to download and where each goes. On
// Windows, envguard.exe and envguardw.exe are updated together (doc 06
// §27.6), whichever of the two runs the home; envguardw.exe is added to an
// installation made before it existed, so that the shortcut can call it.
// Elsewhere, and for an executable with a name of its own, only exe.
func updateTargets(goos, exe string, window bool, rel *update.Release) (names, paths []string) {
	cliName, winName := update.AssetNameFor(goos, runtime.GOARCH), update.WindowAssetNameFor(goos, runtime.GOARCH)
	cli, win, ok := instance.Executables(exe)
	if goos != "windows" || !ok || winName == "" {
		if window && winName != "" {
			return []string{winName}, []string{exe}
		}
		return []string{cliName}, []string{exe}
	}
	names, paths = []string{cliName}, []string{cli}
	if rel.Assets[winName] != "" {
		names, paths = append(names, winName), append(paths, win)
	}
	return names, paths
}

// refreshWindowsRegistration points the Start menu shortcut and the
// envguard: link to envguardw.exe after an update that brought it (doc 06
// §27.6). Only when install.ps1 registered them; a failure only warns.
func refreshWindowsRegistration(cli string, stderr io.Writer) {
	f, err := notify.FindWindowsFolders()
	if err != nil || !fileExists(f.StartMenuShortcut()) {
		return
	}
	reg := notify.WindowsRegistration(cli)
	if !fileExists(reg.Icon) {
		return
	}
	if err := notify.RunPowerShell(context.Background(), reg.Script()); err != nil {
		fmt.Fprintf(stderr, "EnvGuard: o atalho não foi atualizado: %v\n", err)
	}
}

// refreshWSLRegistration rewrites the shortcut and the envguard: link that
// "Ligar avisos do Windows" made, so that a registration from before §27.12
// (through cmd.exe and wsl.exe, with a terminal) goes through wslg.exe, with
// no terminal. Only when this WSL made them; a failure only warns.
func refreshWSLRegistration(exe string, stderr io.Writer) {
	f, err := notify.FindWindowsFolders()
	if err != nil || !notify.StateOf(f).FromWSL {
		return
	}
	if err := notify.RegisterFromWSL(context.Background(), f, os.Getenv("WSL_DISTRO_NAME"), exe); err != nil {
		fmt.Fprintf(stderr, "EnvGuard: o atalho não foi atualizado: %v\n", err)
	}
}

// healShortcut, when the home opens, rewrites a Start menu or desktop
// shortcut that still opens the home through a terminal (cmd.exe) when this
// installation can open it without one (doc 06 §27.12): envguardw.exe next to
// envguard.exe on Windows, wslg.exe for a registration this WSL made. An
// update only does it when the program that updates already knows how, so a
// shortcut made before would keep the terminal until the next update. It
// reads the shortcut files and runs PowerShell only to rewrite.
func (a *App) healShortcut() {
	exe, err := currentExecutable()
	if err != nil {
		return
	}
	switch {
	case runtime.GOOS == "windows":
		cli, win, ok := instance.Executables(exe)
		if !ok || !fileExists(win) {
			return
		}
		f, err := notify.FindWindowsFolders()
		if err != nil {
			return
		}
		if notify.ShortcutUsesTerminal(f.StartMenuShortcut()) || notify.ShortcutUsesTerminal(desktopShortcut()) {
			refreshWindowsRegistration(cli, a.stderr())
		}
	case notify.IsWSL():
		f, err := notify.FindWindowsFolders()
		if err != nil || !notify.ShortcutUsesTerminal(f.StartMenuShortcut()) || notify.FindWSLG() == "" {
			return
		}
		refreshWSLRegistration(exe, a.stderr())
	}
}

// desktopShortcut is the desktop shortcut that install.ps1 makes on request.
func desktopShortcut() string {
	home := os.Getenv("USERPROFILE")
	if home == "" {
		return ""
	}
	name := notify.Shortcut() + ".lnk"
	for _, d := range []string{filepath.Join(home, "Desktop"), filepath.Join(home, "OneDrive", "Desktop")} {
		if p := filepath.Join(d, name); fileExists(p) {
			return p
		}
	}
	return ""
}

func (u *homeUpdate) fail(err error) {
	u.mu.Lock()
	u.err = err.Error()
	u.mu.Unlock()
}

// whichExecutable says which of the two installs this home updates (doc 06 §10).
func whichExecutable() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "linux":
		if b, err := os.ReadFile("/proc/version"); err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft") {
			return "WSL"
		}
		return "Linux"
	}
	return runtime.GOOS
}

// installCommand is the installer one-liner for tag, shown when this binary
// cannot verify a release itself.
func installCommand(tag string) string {
	base := "https://github.com/americofreitasjr/envguard/releases/download/" + tag
	if runtime.GOOS == "windows" {
		return "$env:ENVGUARD_VERSION='" + tag + "'; irm " + base + "/" + installerName("ps1") + " | iex"
	}
	return "curl -fsSL " + base + "/" + installerName("sh") + " | ENVGUARD_VERSION=" + tag + " sh"
}

// installerName is install.<ext>, or install-rc.<ext> for the test
// installation (doc 06 §23).
func installerName(ext string) string {
	if instance.Test() {
		return "install-rc." + ext
	}
	return "install." + ext
}
