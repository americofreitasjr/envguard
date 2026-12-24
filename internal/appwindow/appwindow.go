// Package appwindow opens the EnvGuard pages in an application window (doc 06
// §18): Edge or Chrome in app mode (--app), with a browser profile of its own,
// so that the pages look like an application and stay out of reach of the
// extensions of the everyday browser. Without a compatible browser, or when it
// fails to start, the page opens in the default browser, with a notice.
//
// The package only builds the browser command line: no new dependency, no
// state besides the browser profile folder, which belongs to the browser.
package appwindow

import (
	"context"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ThemeColor is the color of the window title bar (<meta name="theme-color">).
const ThemeColor = "#0F766E"

// FaviconHref is the EnvGuard shield (assets/logo.svg) as a data: URI, so that
// the pages need no external file. The CSP of each page allows img-src data:.
const FaviconHref = "data:image/svg+xml,%3Csvg xmlns='http%3A//www.w3.org/2000/svg' viewBox='0 0 64 64'%3E%3Cpath d='M32 6 54 14v16c0 14-9 24-22 28C19 54 10 44 10 30V14z' fill='%230F766E'/%3E%3Cpath d='M22 32l7 7 13-14' fill='none' stroke='%23fff' stroke-width='5' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E"

// HeadTags go in the <head> of every page: the icon and the title bar color.
// The .html pages carry a literal copy (checked by the tests).
const HeadTags = `<link rel="icon" href="` + FaviconHref + `"><meta name="theme-color" content="` + ThemeColor + `">`

// FallbackNotice is shown in the terminal and on the page when the page opened
// in the default browser instead of the application window.
const FallbackNotice = "Abrimos no navegador padrão; a janela própria precisa do Edge ou do Chrome."

// WindowSize is the initial size of the window.
const WindowSize = "1100,760"

// ProfileEnv, when set, replaces the profile folder (tests and trials).
const ProfileEnv = "ENVGUARD_BROWSER_PROFILE"

// ErrInUse is returned by Clear while an EnvGuard window is open.
var ErrInUse = errors.New("a janela do EnvGuard está aberta: feche as janelas do EnvGuard e tente de novo")

var fellBack atomic.Bool

// FellBack tells whether the last page this process opened went to the
// default browser because the application window was not available.
func FellBack() bool { return fellBack.Load() }

// Options of Open.
type Options struct {
	// DefaultBrowser is the choice "navegador padrão" in Configuração: the
	// page opens as before, in a tab of the default browser, without notice.
	DefaultBrowser bool
	// Warn receives the one-line notice when the window falls back.
	Warn io.Writer
	// Title of the window program; empty: the name of the installation.
	Title string
	// Stay is the fixed port of the installation, for the window of the app
	// (setup and home), which outlives the server of its first page.
	Stay int
}

// Browser is a browser that can open an application window.
type Browser struct {
	Name string // Edge, Chrome or Chromium
	Path string
}

// Open opens url in the application window, or in the default browser.
func Open(url string, o Options) error {
	return host().open(url, o, startBrowser, OpenDefault)
}

// Args is the browser command line for url with the given profile folder (as
// the browser sees it: a Windows path when called from WSL).
func Args(url, profile string) []string {
	return []string{
		"--app=" + url,
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=" + WindowSize,
	}
}

// Find returns what shows the window on this computer: the window program
// (Name WindowName) or the browser.
func Find() (Browser, bool) {
	s := host()
	if p, ok := s.windowProgram(); ok {
		return Browser{Name: WindowName, Path: p}, true
	}
	return s.browser()
}

func (s system) windowProgram() (string, bool) {
	if s.wsl || s.exe == nil {
		return "", false
	}
	exe, err := s.exe()
	if err != nil {
		return "", false
	}
	return windowProgram(s.goos, exe, s.exists)
}

// ProfileDir is the profile folder as seen by this program (on WSL, the
// Windows folder under /mnt).
func ProfileDir() (string, error) {
	_, local, err := host().profile()
	return local, err
}

// InUse tells whether an EnvGuard window is open: a browser with the
// EnvGuard profile or the window program (doc 06 §39.2).
func InUse() bool {
	s := host()
	_, local, err := s.profile()
	if err != nil {
		return false
	}
	return s.inUse(local) || windowsOpen(windowDir(local), s.pidRule(), s.alive)
}

// pidRule: on the WSL the windows are Windows programs, whose files are
// held open on the Windows side.
func (s system) pidRule() string {
	if s.wsl {
		return "windows"
	}
	return s.goos
}

// windowDir is the data folder of the window program, next to the browser
// profile (deleted with it by Clear).
func windowDir(profile string) string {
	return filepath.Join(filepath.Dir(profile), "janela")
}

// Detach starts cmd apart from the terminal, as the browser of the window:
// its own session on macOS and Linux (closing the terminal or Ctrl+C does
// not reach it), a detached process on Windows. The home uses it to give
// the terminal back (doc 06 §27.7).
func Detach(cmd *exec.Cmd) { detach(cmd) }

// Clear deletes the profile folder: it leaves the Google account in that
// window and forgets its size. It refuses while a window is open.
func Clear() error { return host().clear() }

func (s system) clear() error {
	_, local, err := s.profile()
	if err != nil {
		return err
	}
	if _, err := os.Stat(local); os.IsNotExist(err) {
		return nil
	}
	if s.inUse(local) || windowsOpen(windowDir(local), s.pidRule(), s.alive) {
		return ErrInUse
	}
	_ = os.RemoveAll(windowDir(local))
	if err := os.RemoveAll(local); err != nil {
		if s.inUse(local) {
			return ErrInUse
		}
		return err
	}
	return nil
}

// system is what the choices depend on, replaceable in the tests.
type system struct {
	goos     string
	wsl      bool
	getenv   func(string) string
	exists   func(string) bool
	lookPath func(string) (string, error)
	home     func() (string, error)
	// WSL only: %LOCALAPPDATA% of the Windows user, and path conversion.
	winLocalAppData func() (string, error)
	toUnix          func(win string) (string, error)
	toWin           func(unix string) (string, error)
	alive           func(pid int) bool
	// exe is this program (os.Executable): the window program sits next to it.
	exe func() (string, error)
	// askWSL is instance.AskWSLWindow: the WSL asks the Windows app (§39.3).
	askWSL func(port int, install, keyFile, page string, timeout time.Duration) bool
}

func host() system {
	return system{
		goos:            runtime.GOOS,
		wsl:             runtime.GOOS == "linux" && IsWSL(),
		getenv:          os.Getenv,
		exists:          fileExists,
		lookPath:        exec.LookPath,
		home:            os.UserHomeDir,
		winLocalAppData: wslLocalAppData,
		toUnix:          func(p string) (string, error) { return wslpath("-u", p) },
		toWin:           func(p string) (string, error) { return wslpath("-w", p) },
		alive:           processAlive,
		exe:             os.Executable,
		askWSL:          instance.AskWSLWindow,
	}
}

// startFunc starts the browser; late is called when it fails after start
// already returned nil (the window never opened).
type startFunc func(path string, args []string, late func()) error

func (s system) open(url string, o Options, start startFunc, fallback func(string) error) error {
	if o.DefaultBrowser {
		fellBack.Store(false)
		return fallback(url)
	}
	fallBack := func() error {
		fellBack.Store(true)
		if o.Warn != nil {
			fmt.Fprintln(o.Warn, "EnvGuard: "+FallbackNotice)
		}
		return fallback(url)
	}
	// On the WSL, the window is the Windows app's (doc 06 §39.3): when it is
	// open, it shows the page; when it does not answer (it may have closed
	// without removing its key), the page opens as without it, below.
	if s.askWindowsApp(url) == askOpened {
		fellBack.Store(false)
		return nil
	}
	// The window program first (doc 06 §39.2); not on the WSL.
	if p, ok := s.windowProgram(); ok {
		if _, local, err := s.profile(); err == nil {
			dir := windowDir(local)
			_ = os.MkdirAll(dir, 0o700)
			title := o.Title
			if title == "" {
				title = instance.Display()
			}
			if err := start(p, WindowArgs(url, title, dir, o.Stay), func() { _ = fallBack() }); err == nil {
				fellBack.Store(false)
				return nil
			}
			if s.goos == "linux" && o.Warn != nil {
				fmt.Fprintln(o.Warn, "EnvGuard: "+WebKitNotice)
			}
		}
	}
	if b, ok := s.browser(); ok {
		if arg, local, err := s.profile(); err == nil {
			_ = os.MkdirAll(local, 0o700)
			late := func() { _ = fallBack() }
			if err := start(b.Path, Args(url, arg), late); err == nil {
				fellBack.Store(false)
				return nil
			}
		}
	}
	return fallBack()
}

// browser picks Edge on Windows and WSL (Chrome only without Edge), and the
// first of Chrome, Chromium and Edge on macOS and Linux (doc 06 §18.1).
func (s system) browser() (Browser, bool) {
	type cand struct{ name, path string }
	var list []cand
	switch {
	case s.wsl:
		for _, pf := range []string{"/mnt/c/Program Files (x86)", "/mnt/c/Program Files"} {
			list = append(list, cand{"Edge", pf + "/Microsoft/Edge/Application/msedge.exe"})
		}
		for _, pf := range []string{"/mnt/c/Program Files", "/mnt/c/Program Files (x86)"} {
			list = append(list, cand{"Chrome", pf + "/Google/Chrome/Application/chrome.exe"})
		}
		if win, err := s.winLocalAppData(); err == nil {
			if local, err := s.toUnix(win + `\Google\Chrome\Application\chrome.exe`); err == nil {
				list = append(list, cand{"Chrome", local})
			}
		}
	case s.goos == "windows":
		pfs := []string{s.getenv("ProgramFiles(x86)"), s.getenv("ProgramFiles")}
		for _, pf := range pfs {
			if pf != "" {
				list = append(list, cand{"Edge", pf + `\Microsoft\Edge\Application\msedge.exe`})
			}
		}
		for _, pf := range append([]string{s.getenv("ProgramFiles"), s.getenv("ProgramFiles(x86)")}, s.getenv("LOCALAPPDATA")) {
			if pf != "" {
				list = append(list, cand{"Chrome", pf + `\Google\Chrome\Application\chrome.exe`})
			}
		}
	case s.goos == "darwin":
		apps := []cand{
			{"Chrome", "Google Chrome.app/Contents/MacOS/Google Chrome"},
			{"Chromium", "Chromium.app/Contents/MacOS/Chromium"},
			{"Edge", "Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
		}
		home, _ := s.home()
		for _, a := range apps {
			list = append(list, cand{a.name, "/Applications/" + a.path})
			if home != "" {
				list = append(list, cand{a.name, home + "/Applications/" + a.path})
			}
		}
	default:
		for _, c := range []cand{
			{"Chrome", "google-chrome"}, {"Chrome", "google-chrome-stable"},
			{"Chromium", "chromium"}, {"Chromium", "chromium-browser"},
			{"Edge", "microsoft-edge"}, {"Edge", "microsoft-edge-stable"},
		} {
			if p, err := s.lookPath(c.path); err == nil {
				return Browser{Name: c.name, Path: p}, true
			}
		}
		return Browser{}, false
	}
	for _, c := range list {
		if s.exists(c.path) {
			return Browser{Name: c.name, Path: c.path}, true
		}
	}
	return Browser{}, false
}

// profile returns the profile folder as the browser sees it (arg) and as this
// program sees it (local). Windows and WSL share %LOCALAPPDATA%\EnvGuard\navegador.
func (s system) profile() (arg, local string, err error) {
	if p := s.getenv(ProfileEnv); p != "" {
		if s.wsl {
			w, err := s.toWin(p)
			if err != nil {
				return "", "", err
			}
			return w, p, nil
		}
		return p, p, nil
	}
	switch {
	case s.wsl:
		win, err := s.winLocalAppData()
		if err != nil {
			return "", "", err
		}
		arg = win + `\` + instance.Folder("EnvGuard") + `\navegador`
		local, err = s.toUnix(arg)
		if err != nil {
			return "", "", err
		}
		return arg, local, nil
	case s.goos == "windows":
		base := s.getenv("LOCALAPPDATA")
		if base == "" {
			return "", "", errors.New("pasta LOCALAPPDATA não encontrada")
		}
		p := strings.TrimRight(base, `\`) + `\` + instance.Folder("EnvGuard") + `\navegador`
		return p, p, nil
	}
	home, err := s.home()
	if err != nil {
		return "", "", err
	}
	if s.goos == "darwin" {
		p := home + "/Library/Application Support/" + instance.Folder("EnvGuard") + "/navegador"
		return p, p, nil
	}
	data := s.getenv("XDG_DATA_HOME")
	if data == "" {
		data = home + "/.local/share"
	}
	p := data + "/" + instance.Folder("envguard") + "/navegador"
	return p, p, nil
}

// inUse: on Windows (and WSL, where the profile is on the Windows side) the
// browser keeps the file "lockfile" open, so it cannot be deleted; on macOS and
// Linux, "SingletonLock" points to host-pid of the running browser.
func (s system) inUse(dir string) bool {
	if s.goos == "windows" || s.wsl {
		lf := filepath.Join(dir, "lockfile")
		if !s.exists(lf) {
			return false
		}
		err := os.Remove(lf)
		return err != nil && !os.IsNotExist(err)
	}
	link, err := os.Readlink(filepath.Join(dir, "SingletonLock"))
	if err != nil {
		return false
	}
	i := strings.LastIndex(link, "-")
	pid, err := strconv.Atoi(link[i+1:])
	if err != nil || pid <= 0 {
		return true
	}
	return s.alive(pid)
}

// lateFailWindow is how long a browser that already looked started can still
// fail and send the page to the default browser: passing the page to a
// window already open can take several seconds on Windows.
const lateFailWindow = 20 * time.Second

// startBrowser starts the browser apart from the terminal (Ctrl+C in the
// terminal does not close the window). A browser that exits at once either
// passed the page to a window already open (success) or failed. One that fails
// later, within lateFailWindow, calls late, so the page is not lost.
func startBrowser(path string, args []string, late func()) error {
	cmd := exec.Command(path, args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(time.Second):
		go func() {
			select {
			case err := <-done:
				if err != nil && late != nil {
					late()
				}
			case <-time.After(lateFailWindow):
			}
		}()
		return nil
	}
}

// OpenDefault opens url in the default browser (the behavior before §18).
func OpenDefault(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		if IsWSL() {
			if _, err := exec.LookPath("wslview"); err == nil {
				cmd = exec.Command("wslview", url)
			} else {
				cmd = exec.Command("explorer.exe", url)
			}
		} else {
			cmd = exec.Command("xdg-open", url)
		}
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	return cmd.Start()
}

// OpenFolder opens dir in the file manager (doc 06 §30.9): on the WSL, the
// Windows Explorer, with the folder translated by wslpath.
func OpenFolder(dir string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		if IsWSL() {
			out, err := exec.Command("wslpath", "-w", dir).Output()
			if err != nil {
				return fmt.Errorf("não foi possível achar a pasta no Windows")
			}
			cmd = exec.Command("explorer.exe", strings.TrimSpace(string(out)))
		} else {
			cmd = exec.Command("xdg-open", dir)
		}
	}
	cmd.Stdout, cmd.Stderr, cmd.Stdin = io.Discard, io.Discard, nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("não foi possível abrir o gerenciador de arquivos")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// IsWSL tells whether this Linux runs under WSL.
func IsWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	b, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

var (
	localAppDataOnce sync.Once
	localAppDataWin  string
	localAppDataErr  error
)

// wslLocalAppData asks Windows for %LOCALAPPDATA% (once per process, also
// when it fails: without Windows interop, each try waits for a timeout).
func wslLocalAppData() (string, error) {
	localAppDataOnce.Do(func() {
		localAppDataWin, localAppDataErr = askLocalAppData()
	})
	return localAppDataWin, localAppDataErr
}

func askLocalAppData() (string, error) {
	cmdPath := "cmd.exe"
	if _, err := exec.LookPath(cmdPath); err != nil {
		cmdPath = "/mnt/c/Windows/System32/cmd.exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cmdPath, "/c", "echo %LOCALAPPDATA%")
	if fileExists("/mnt/c") {
		cmd.Dir = "/mnt/c" // cmd.exe warns when started from a Linux folder
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("não foi possível achar a pasta LOCALAPPDATA do Windows: %w", err)
	}
	v := strings.TrimSpace(string(out))
	if v == "" || strings.Contains(v, "%") {
		return "", errors.New("pasta LOCALAPPDATA do Windows não encontrada")
	}
	return v, nil
}

func wslpath(flag, p string) (string, error) {
	out, err := exec.Command("wslpath", flag, p).Output()
	if err != nil {
		return "", fmt.Errorf("wslpath: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
