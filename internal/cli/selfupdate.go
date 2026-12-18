package cli

import (
	"context"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/update"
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
	fmt.Fprintf(stderr, "EnvGuard: baixando a versão %s…\n", rel.Version)
	bin, err := update.Download(ctx, u.client, rel, Version)
	if err != nil {
		fmt.Fprintf(stderr, "EnvGuard: atualização cancelada: %v\n", err)
		u.fail(err)
		return
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintf(stderr, "EnvGuard: não foi possível achar o executável: %v\n", err)
		return
	}
	code := u.a.authorizeNoFile("update", "updated", []string{"update", rel.Tag}, func() (map[string]any, error) {
		old, err := update.Install(exe, bin)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(stderr, "EnvGuard: atualizado para %s (%s: %s). A versão anterior ficou em %s.\n", rel.Version, whichExecutable(), exe, old)
		return map[string]any{"from": Version, "to": rel.Version, "executable": exe}, nil
	})
	if code == 0 {
		u.mu.Lock()
		u.installed = exe
		u.mu.Unlock()
		u.once.Do(func() { close(u.done) })
	}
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
