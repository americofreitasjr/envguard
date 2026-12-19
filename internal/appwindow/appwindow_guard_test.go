package appwindow

import (
	"bytes"
	"errors"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// When the profile folder cannot be found, the page still opens, in the
// default browser, with the notice; the browser is never started without
// its own profile (it would open the everyday profile).
func TestProfileErrors(t *testing.T) {
	boom := errors.New("sem interop")
	cases := map[string]system{}
	s := fake("linux", true)
	s.winLocalAppData = func() (string, error) { return "", boom }
	cases["wsl sem LOCALAPPDATA"] = s
	s = fake("linux", true)
	s.toUnix = func(string) (string, error) { return "", boom }
	cases["wsl sem wslpath"] = s
	s = fake("windows", false)
	s.getenv = func(string) string { return "" }
	cases["windows sem LOCALAPPDATA"] = s
	s = fake("linux", false)
	s.home = func() (string, error) { return "", boom }
	cases["linux sem home"] = s
	for name, s := range cases {
		if _, _, err := s.profile(); err == nil {
			t.Errorf("%s: sem erro", name)
		}
	}
	if _, _, err := cases["windows sem LOCALAPPDATA"].profile(); err == nil || err.Error() != "pasta LOCALAPPDATA não encontrada" {
		t.Errorf("mensagem: %v", err)
	}

	t.Setenv(ProfileEnv, "")
	s = fake("linux", false, "google-chrome")
	s.home = func() (string, error) { return "", boom }
	started := false
	var defaulted string
	var warn bytes.Buffer
	err := s.open("http://127.0.0.1:1/p", Options{Warn: &warn},
		func(string, []string, func()) error { started = true; return nil },
		func(u string) error { defaulted = u; return nil })
	if err != nil || started || defaulted != "http://127.0.0.1:1/p" || warn.String() != "EnvGuard: "+FallbackNotice+"\n" || !FellBack() {
		t.Errorf("sem perfil: iniciou=%v padrão=%q aviso=%q err=%v", started, defaulted, warn.String(), err)
	}
	// The error of the default browser reaches the caller.
	if err := fake("linux", false).open("u", Options{}, nil, func(string) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("erro do navegador padrão: %v", err)
	}
}

// ENVGUARD_BROWSER_PROFILE replaces the folder; on WSL the browser gets it
// as a Windows path.
func TestProfileFromEnv(t *testing.T) {
	s := fake("linux", false)
	s.getenv = func(k string) string { return map[string]string{ProfileEnv: "/tmp/perfil"}[k] }
	if arg, local, err := s.profile(); err != nil || arg != "/tmp/perfil" || local != "/tmp/perfil" {
		t.Errorf("linux: %q %q %v", arg, local, err)
	}
	s.wsl = true
	s.getenv = func(k string) string { return map[string]string{ProfileEnv: "/mnt/c/perfil"}[k] }
	if arg, local, err := s.profile(); err != nil || arg != `C:\perfil` || local != "/mnt/c/perfil" {
		t.Errorf("wsl: %q %q %v", arg, local, err)
	}
	s.toWin = func(string) (string, error) { return "", errors.New("wslpath falhou") }
	if _, _, err := s.profile(); err == nil {
		t.Error("wsl sem wslpath: sem erro")
	}
}

// XDG_DATA_HOME is respected on Linux, and the test installation has a
// profile of its own (doc 06 §23).
func TestProfileFolders(t *testing.T) {
	s := fake("linux", false)
	s.getenv = func(k string) string { return map[string]string{"XDG_DATA_HOME": "/dados"}[k] }
	if arg, _, _ := s.profile(); arg != "/dados/envguard/navegador" {
		t.Errorf("XDG_DATA_HOME: %q", arg)
	}
	restore := instance.SetForTest(true)
	defer restore()
	if arg, _, _ := s.profile(); arg != "/dados/envguard-rc/navegador" {
		t.Errorf("linux de teste: %q", arg)
	}
	if arg, _, _ := fake("windows", false).profile(); arg != `C:\Users\ana\AppData\Local\envguard-rc\navegador` {
		t.Errorf("windows de teste: %q", arg)
	}
	if arg, _, _ := fake("darwin", false).profile(); arg != "/home/ana/Library/Application Support/envguard-rc/navegador" {
		t.Errorf("mac de teste: %q", arg)
	}
	if arg, _, _ := fake("linux", true).profile(); arg != `C:\Users\ana\AppData\Local\envguard-rc\navegador` {
		t.Errorf("wsl de teste: %q", arg)
	}
	// A trailing backslash in LOCALAPPDATA does not double.
	restore()
	w := fake("windows", false)
	w.getenv = func(k string) string { return map[string]string{"LOCALAPPDATA": `C:\L\`}[k] }
	if arg, _, _ := w.profile(); arg != `C:\L\EnvGuard\navegador` {
		t.Errorf("barra no fim: %q", arg)
	}
}

func TestBrowserChoiceMore(t *testing.T) {
	userChrome := "/mnt/c/Users/ana/AppData/Local/Google/Chrome/Application/chrome.exe"
	if b, ok := fake("linux", true, userChrome).browser(); !ok || b != (Browser{"Chrome", userChrome}) {
		t.Errorf("wsl com Chrome do usuário: %+v %v", b, ok)
	}
	s := fake("linux", true, userChrome)
	s.winLocalAppData = func() (string, error) { return "", errors.New("sem interop") }
	if _, ok := s.browser(); ok {
		t.Error("wsl sem LOCALAPPDATA achou o Chrome do usuário")
	}
	winUser := `C:\Users\ana\AppData\Local\Google\Chrome\Application\chrome.exe`
	if b, ok := fake("windows", false, winUser).browser(); !ok || b.Path != winUser {
		t.Errorf("windows com Chrome do usuário: %+v %v", b, ok)
	}
	macUser := "/home/ana/Applications/Chromium.app/Contents/MacOS/Chromium"
	if b, ok := fake("darwin", false, macUser).browser(); !ok || b != (Browser{"Chromium", macUser}) {
		t.Errorf("mac em ~/Applications: %+v %v", b, ok)
	}
	if b, ok := fake("linux", false, "microsoft-edge-stable").browser(); !ok || b.Name != "Edge" {
		t.Errorf("linux só com Edge: %+v", b)
	}
	if b, ok := fake("linux", false, "google-chrome-stable", "chromium").browser(); !ok || b.Name != "Chrome" {
		t.Errorf("linux: Chrome primeiro: %+v", b)
	}
}

// A SingletonLock that names no process is treated as in use (better not
// to delete the profile of a running browser).
func TestInUseOddLocks(t *testing.T) {
	dir := t.TempDir()
	s := fake("linux", false)
	s.alive = func(int) bool { t.Fatal("não devia perguntar por processo"); return false }
	if err := os.Symlink("computador-semnumero", filepath.Join(dir, "SingletonLock")); err != nil {
		t.Skip("sem link simbólico:", err)
	}
	if !s.inUse(dir) {
		t.Error("trava sem pid tida como livre")
	}
	dir = t.TempDir()
	if err := os.Symlink("computador-0", filepath.Join(dir, "SingletonLock")); err != nil {
		t.Fatal(err)
	}
	if !s.inUse(dir) {
		t.Error("trava com pid 0 tida como livre")
	}
}

// On Windows and WSL, a lockfile that cannot be deleted means a browser has
// it open.
func TestInUseWindowsLockfileHeld(t *testing.T) {
	dir := t.TempDir()
	// A non-empty folder in place of the file cannot be removed, like a file
	// held open by the browser.
	if err := os.MkdirAll(filepath.Join(dir, "lockfile", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, s := range []system{fake("windows", false), fake("linux", true)} {
		s.exists = fileExists
		if !s.inUse(dir) {
			t.Errorf("%s wsl=%v: lockfile preso tido como livre", s.goos, s.wsl)
		}
	}
}

func TestClearErrors(t *testing.T) {
	s := fake("windows", false)
	s.getenv = func(string) string { return "" }
	if err := s.clear(); err == nil {
		t.Error("limpar sem pasta do perfil: sem erro")
	}
	if ErrInUse.Error() != "a janela do EnvGuard está aberta: feche as janelas do EnvGuard e tente de novo" {
		t.Errorf("mensagem mudou: %q", ErrInUse)
	}
}

// startBrowser: a browser that exits at once with success passed the page
// to a window already open; one that exits with an error failed; one that
// cannot start is an error.
func TestStartBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usa true e false do unix")
	}
	tr, err1 := exec.LookPath("true")
	fa, err2 := exec.LookPath("false")
	if err1 != nil || err2 != nil {
		t.Skip("sem true/false")
	}
	late := func() { t.Error("late chamado para um navegador que saiu logo") }
	if err := startBrowser(tr, nil, late); err != nil {
		t.Errorf("saiu com sucesso: %v", err)
	}
	if err := startBrowser(fa, nil, late); err == nil {
		t.Error("saiu com erro e startBrowser não avisou")
	}
	if err := startBrowser(filepath.Join(t.TempDir(), "nao-existe"), nil, late); err == nil {
		t.Error("navegador inexistente sem erro")
	}
}

// The Windows build has its own detach and processAlive; each build has
// exactly one of the two files.
func TestProcBuildTags(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH = goos, "amd64"
		win, _ := ctx.MatchFile(".", "proc_windows.go")
		unix, _ := ctx.MatchFile(".", "proc_unix.go")
		if win == unix || win != (goos == "windows") {
			t.Errorf("%s: proc_windows=%v proc_unix=%v", goos, win, unix)
		}
	}
	src, err := os.ReadFile("proc_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func detach(", "func processAlive("} {
		if !strings.Contains(string(src), want) {
			t.Errorf("proc_windows.go sem %q", want)
		}
	}
}

func TestIsWSLFromEnv(t *testing.T) {
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	if !IsWSL() {
		t.Error("WSL_DISTRO_NAME não reconhecido")
	}
}
