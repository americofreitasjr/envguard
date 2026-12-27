package cli

import (
	"context"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/appwindow"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/request"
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
	// done is closed once the new version took the home's window (or nobody
	// followed it in time): this home closes (doc 06 §29.2, handOver).
	done chan struct{}
	once sync.Once
	// installed is the version installed, said when this home closes.
	installed string
	// handed: the window was handed to the new version (handOver).
	handed bool
	// hand is how this home hands itself over to the new version; set by
	// serveHome (nil in tests of install alone).
	hand *homeHand
}

func newHomeUpdate(a *App) *homeUpdate {
	return &homeUpdate{a: a, client: &http.Client{Timeout: 60 * time.Second}, done: make(chan struct{})}
}

// updateEvery is how often an open home looks again (doc 06 §51).
var updateEvery = 6 * time.Hour

// watch looks for a new version when the home opens and every updateEvery,
// until stop closes. The option of Configuração is read each time: turned
// off, nothing goes to GitHub.
func (u *homeUpdate) watch(stop <-chan struct{}) {
	if strings.Contains(Version, "dev") {
		return
	}
	t := time.NewTicker(updateEvery)
	defer t.Stop()
	for {
		if dev := u.a.loadDeviceQuiet(); dev == nil || !dev.Config.NoUpdateCheck {
			u.check()
		}
		select {
		case <-t.C:
		case <-stop:
			return
		}
	}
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
	rel, err := latestRelease(ctx, u.client, Version)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.busy, u.checked, u.err = false, true, ""
	if err != nil {
		u.err = err.Error() // the version already found stays (doc 06 §51)
		return
	}
	u.rel = rel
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

// latestRelease is update.Latest; replaced in tests.
var latestRelease = update.Latest

// swapUpdate is (*homeUpdate).swap; replaced in tests.
var swapUpdate = (*homeUpdate).swap

// install swaps the executables (swap) and hands the home's window over to
// the new version (handOver, doc 06 §29.2). Its result is the home's.
func (u *homeUpdate) install() (string, error) {
	version, exe, err := swapUpdate(u)
	if err != nil {
		return "", err
	}
	return u.handOver(version, exe)
}

// swap downloads and verifies the new binary and swaps the executable. It
// asks for no approval (doc 06 §50): what protects the swap is the signature
// of the project over a newer version (R26), not who clicked.
func (u *homeUpdate) swap() (version, exe string, err error) {
	stderr := u.a.stderr()
	u.mu.Lock()
	rel := u.rel
	u.mu.Unlock()
	if rel == nil {
		return "", "", fmt.Errorf("nenhuma versão nova conhecida; clique em Verificar atualização")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	exe, err = os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintf(stderr, "EnvGuard: não foi possível achar o executável: %v\n", err)
		return "", "", fmt.Errorf("não foi possível achar o executável: %v", err)
	}
	names, paths := updateTargets(runtime.GOOS, exe, winmode.On(), rel)
	names, paths = withWindowProgram(runtime.GOOS, notify.IsWSL(), exe, rel, names, paths)
	fmt.Fprintf(stderr, "EnvGuard: baixando a versão %s…\n", rel.Version)
	files, err := update.DownloadFiles(ctx, u.client, rel, Version, names)
	if err != nil {
		fmt.Fprintf(stderr, "EnvGuard: atualização cancelada: %v\n", err)
		u.fail(err)
		return "", "", fmt.Errorf("atualização cancelada: %v", err)
	}
	targets := make([]update.Target, len(names))
	for i, n := range names {
		targets[i] = update.Target{Path: paths[i], Data: files[n]}
	}
	if err := u.a.installUpdate(rel, exe, withShortcut(targets)); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return "", "", err
	}
	if runtime.GOOS == "windows" {
		refreshWindowsRegistration(paths[0], stderr)
	} else if notify.IsWSL() {
		refreshWSLRegistration(paths[0], stderr)
	}
	return rel.Version, exe, nil
}

// installUpdate writes the verified files in place, with the request and the
// result in the audit: if the audit cannot be written, nothing is swapped.
func (a *App) installUpdate(rel *update.Release, exe string, targets []update.Target) error {
	stderr := a.stderr()
	req, err := request.NewNoFile("update", []string{"update", rel.Tag})
	if err != nil {
		return fmt.Errorf("a atualização não foi concluída: %v", err)
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return fmt.Errorf("a atualização não foi feita: não foi possível gravar na auditoria: %v", err)
	}
	olds, err := update.InstallAll(targets)
	if err != nil {
		_ = log.Append("error", req.ID, map[string]any{"error": err.Error()})
		return fmt.Errorf("a atualização não foi concluída: %v", err)
	}
	fmt.Fprintf(stderr, "EnvGuard: atualizado para %s (%s: %s). A versão anterior ficou em %s.\n", rel.Version, whichExecutable(), exe, strings.Join(olds, ", "))
	if err := log.Append("updated", req.ID, map[string]any{"from": Version, "to": rel.Version, "executable": exe}); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	return nil
}

// withShortcut keeps eg.exe at the version of envguard.exe (doc 06 §42): on
// Windows the short command is a copy. Elsewhere it is a link, and follows by
// itself. Only EnvGuard's own copy, compared before the swap.
func withShortcut(targets []update.Target) []update.Target {
	for _, t := range targets {
		cli, _, ok := instance.Executables(t.Path)
		if !ok || cli != t.Path || strings.ToLower(filepath.Ext(cli)) != ".exe" {
			continue
		}
		if s := ownShortcut(cli); s != "" {
			return append(targets, update.Target{Path: s, Data: t.Data})
		}
	}
	return targets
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

// withWindowProgram adds the window program (envguard-janela, doc 06
// §39.2) to an update that has it, next to envguard; it is added to an
// installation made before it existed. Not on the WSL, whose window is the
// Windows app's (§39.3), nor for an executable with a name of its own.
func withWindowProgram(goos string, wsl bool, exe string, rel *update.Release, names, paths []string) ([]string, []string) {
	name := update.JanelaAssetNameFor(goos, runtime.GOARCH)
	cli, _, ok := instance.Executables(exe)
	if wsl || !ok || rel.Assets[name] == "" {
		return names, paths
	}
	return append(names, name), append(paths, appwindow.WindowProgramFor(cli))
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
		if notify.ShortcutUsesTerminal(f.StartMenuShortcut()) || notify.ShortcutUsesTerminal(desktopShortcut()) ||
			notify.ShortcutRunsHome(f.StartMenuShortcut()) || notify.ShortcutRunsHome(desktopShortcut()) {
			refreshWindowsRegistration(cli, a.stderr())
		}
	case notify.IsWSL():
		f, err := notify.FindWindowsFolders()
		if err != nil || notify.FindWSLG() == "" {
			return
		}
		if !notify.ShortcutUsesTerminal(f.StartMenuShortcut()) && !notify.ShortcutRunsHome(f.StartMenuShortcut()) {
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
