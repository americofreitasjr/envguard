package appwindow

// The window program (doc 06 §39.2, decision 86): envguard-janela, a program
// apart, installed next to envguard, that shows one EnvGuard page in a window
// of its own (Wails). It has no bridge to Go: the page talks only to the
// local server, by HTTP, as in the browser. This file holds what both sides
// need and can be tested without the window: the command line, the address
// rule, the files that tell a window is open, the watch that closes the
// window with its server and the mark that tells a page it is in the window.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// WindowProgramName is the name of the window program next to envguard.
const WindowProgramName = "envguard-janela"

// WindowName is how Configuração → Janela names the window program.
const WindowName = "janela do EnvGuard"

// WebKitNotice is shown when the window program is installed but does not
// start on Linux: the usual cause is the missing WebKitGTK.
const WebKitNotice = "A janela do EnvGuard precisa da biblioteca WebKitGTK. No Ubuntu e no Debian: sudo apt install libwebkit2gtk-4.1-0"

// WindowParam and WindowCookie mark the pages shown in the window program:
// the address it opens carries ?janela=1, and the page answers with a cookie
// that the other local pages of the same window see (all on 127.0.0.1). It is
// only a mark, not an authorization: it changes where the Google login opens.
const (
	WindowParam  = "janela"
	WindowCookie = "envguard_janela"
)

// WindowOptions is the command line of the window program.
type WindowOptions struct {
	URL    string
	Title  string
	Dir    string // data folder of the window (pid files, WebView2 data)
	Width  int
	Height int
	Host   string // host:port the window belongs to (from URL)
	Port   int
	// Stay is the fixed port of the installation (0: none): the window of
	// the app goes from the setup to the home, and to the home of a new
	// version, on other ports; it stays while this one answers (doc 06 §39.2).
	Stay    int
	Instead string // set when the page is not local: open it in the browser
}

// ErrNotLocal is returned for an address the window does not open.
var ErrNotLocal = errors.New("a janela do EnvGuard só abre páginas do EnvGuard neste computador")

// LocalPage tells whether raw is a page the window opens: http on
// 127.0.0.1 or localhost (the passkey pages, doc 06 §21), with a port.
func LocalPage(raw string) (host string, port int, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Opaque != "" {
		return "", 0, false
	}
	h, p := u.Hostname(), u.Port()
	if h != "127.0.0.1" && h != "localhost" {
		return "", 0, false
	}
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 || n > 65535 {
		return "", 0, false
	}
	return net.JoinHostPort(h, p), n, true
}

// ParseWindowArgs reads the command line of the window program.
func ParseWindowArgs(args []string) (WindowOptions, error) {
	fs := flag.NewFlagSet(WindowProgramName, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var o WindowOptions
	fs.StringVar(&o.URL, "url", "", "")
	fs.StringVar(&o.Title, "titulo", "EnvGuard", "")
	fs.StringVar(&o.Dir, "pasta", "", "")
	fs.IntVar(&o.Stay, "fica", 0, "")
	size := fs.String("tamanho", WindowSize, "")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 || o.URL == "" {
		return o, errors.New("uso: " + WindowProgramName + " --url http://127.0.0.1:<porta>/… [--titulo T] [--pasta P] [--tamanho L,A]")
	}
	w, h, ok := strings.Cut(*size, ",")
	o.Width, _ = strconv.Atoi(w)
	o.Height, _ = strconv.Atoi(h)
	if !ok || o.Width < 300 || o.Height < 300 || o.Width > 10000 || o.Height > 10000 {
		return o, errors.New("tamanho inválido: " + *size)
	}
	if o.Stay < 0 || o.Stay > 65535 {
		return o, errors.New("porta inválida")
	}
	host, port, local := LocalPage(o.URL)
	if !local {
		return o, ErrNotLocal
	}
	o.Host, o.Port = host, port
	return o, nil
}

// WindowArgs is the command line of the window program for url.
func WindowArgs(url, title, dir string, stay int) []string {
	args := []string{"--url", MarkWindow(url), "--titulo", title, "--pasta", dir, "--tamanho", WindowSize}
	if stay > 0 {
		args = append(args, "--fica", strconv.Itoa(stay))
	}
	return args
}

// MarkWindow adds ?janela=1 to url (see WindowParam).
func MarkWindow(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set(WindowParam, "1")
	u.RawQuery = q.Encode()
	return u.String()
}

// NoteWindow answers a page opened by the window program (?janela=1) with
// the cookie that marks the window. The pages call it on GET.
func NoteWindow(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get(WindowParam) != "1" {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: WindowCookie, Value: "1", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

// InWindow tells whether r comes from a page shown in the window program.
func InWindow(r *http.Request) bool {
	if r.URL.Query().Get(WindowParam) == "1" {
		return true
	}
	c, err := r.Cookie(WindowCookie)
	return err == nil && c.Value == "1"
}

// windowProgram is the window program installed next to exe, if any.
func windowProgram(goos, exe string, exists func(string) bool) (string, bool) {
	cli, _, ok := instance.Executables(exe)
	if !ok {
		return "", false
	}
	dir, base := filepath.Dir(cli), filepath.Base(cli)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	// envguard → envguard-janela; envguard-rc → envguard-rc-janela.
	p := filepath.Join(dir, name+strings.TrimPrefix(WindowProgramName, "envguard")+ext)
	if !exists(p) {
		return "", false
	}
	return p, true
}

// WindowProgramFor is the name of the window program installed next to a
// program named cli ("envguard", "envguard-rc", with or without .exe).
func WindowProgramFor(cli string) string {
	ext := filepath.Ext(cli)
	return strings.TrimSuffix(cli, ext) + strings.TrimPrefix(WindowProgramName, "envguard") + ext
}

// LauncherName is the launcher install.sh made for the window program exe:
// envguard-rc-janela → envguard-rc (envguard-rc.desktop). The window takes
// this name on Linux, and the dock finds the icon by it.
func LauncherName(exe string) string {
	i := strings.LastIndexAny(exe, `/\`)
	if name, ok := strings.CutSuffix(exe[i+1:], strings.TrimPrefix(WindowProgramName, "envguard")); ok && name != "" {
		return name
	}
	return "envguard"
}

// PidFile is the file a window keeps while it is open, in dir.
func PidFile(dir string, pid int) string {
	return filepath.Join(dir, "janela-"+strconv.Itoa(pid)+".pid")
}

// windowsOpen tells whether a window program is open with data folder dir.
// On Windows the window keeps its file open, so it cannot be removed; on
// macOS and Linux the process of the file must be alive. Files left by a
// window that did not close well are removed.
func windowsOpen(dir, goos string, alive func(int) bool) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "janela-*.pid"))
	open := false
	for _, f := range files {
		if goos == "windows" {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				open = true
			}
			continue
		}
		n := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "janela-"), ".pid")
		pid, err := strconv.Atoi(n)
		if err == nil && pid > 0 && alive(pid) {
			open = true
			continue
		}
		_ = os.Remove(f)
	}
	return open
}

// HoldPidFile creates the pid file of this window and keeps it open (on
// Windows, that is what keeps it from being removed). release closes and
// removes it.
func HoldPidFile(dir string) (release func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := PidFile(dir, os.Getpid())
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	fmt.Fprintln(f, os.Getpid())
	return func() { _ = f.Close(); _ = os.Remove(p) }, nil
}

// ServerWatch closes the window with its server (doc 06 §39.2): the window
// of an approval closes by itself after the decision, when the approval
// server stops (window.close() does not close a Wails window), and the
// window of the app closes when the app closes from the terminal.
type ServerWatch struct {
	Up   func() bool              // the server answers
	Wait func(time.Duration) bool // false: stop watching
	Poll time.Duration            // between looks
	Seen time.Duration            // give up if the server never answers
	// Misses is how many looks in a row without an answer close the window.
	Misses int
	now    func() time.Time
}

// NewServerWatch watches host (host:port) by TCP; with stay, the window also
// stays while the fixed port of the installation answers, and waits a little
// more, for a new version to take that port.
func NewServerWatch(host string, stay int, stop <-chan struct{}) ServerWatch {
	hosts, misses := []string{host}, 2
	if stay > 0 {
		hosts, misses = append(hosts, net.JoinHostPort("127.0.0.1", strconv.Itoa(stay))), 5
	}
	return ServerWatch{
		Up: func() bool {
			for _, h := range hosts {
				if c, err := net.DialTimeout("tcp", h, time.Second); err == nil {
					_ = c.Close()
					return true
				}
			}
			return false
		},
		Wait: func(d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return true
			case <-stop:
				return false
			}
		},
		Poll:   time.Second,
		Seen:   30 * time.Second,
		Misses: misses,
	}
}

// Run returns true when the server answered and then stopped answering Misses
// looks in a row (the window must close), false when stopped or when the
// server never answered within Seen.
func (w ServerWatch) Run() bool {
	now := w.now
	if now == nil {
		now = time.Now
	}
	start, seen, misses := now(), false, 0
	for {
		if w.Up() {
			seen, misses = true, 0
		} else if seen {
			if misses++; misses >= max(w.Misses, 2) {
				return true
			}
		} else if now().Sub(start) >= w.Seen {
			return false
		}
		if !w.Wait(w.Poll) {
			return false
		}
	}
}

type askResult int

const (
	askNone     askResult = iota // no Windows app open: the window of §18
	askOpened                    // the Windows app showed the page
	askNoAnswer                  // its key is there, but it did not answer (closed or stuck)
)

// wslKeyFile is the key file of the window of the WSL, as this program sees
// it: on Windows, in %LOCALAPPDATA%; on the WSL, the same file under /mnt.
func (s system) wslKeyFile() (string, error) {
	switch {
	case s.wsl:
		win, err := s.winLocalAppData()
		if err != nil {
			return "", err
		}
		return s.toUnix(win + `\` + instance.Folder("EnvGuard") + `\janela-wsl`)
	case s.goos == "windows":
		base := s.getenv("LOCALAPPDATA")
		if base == "" {
			return "", errors.New("pasta LOCALAPPDATA não encontrada")
		}
		return strings.TrimRight(base, `\`) + `\` + instance.Folder("EnvGuard") + `\janela-wsl`, nil
	}
	return "", errors.New("só no Windows e no WSL")
}

// WSLKeyFile is the key file the Windows app writes for the WSL (doc 06
// §39.3).
func WSLKeyFile() (string, error) { return host().wslKeyFile() }

// WSLTitle is the title of the window the Windows app opens for install
// ("wsl:Ubuntu" → "EnvGuard · WSL (Ubuntu)").
func WSLTitle(install string) string {
	return instance.Display() + " · WSL (" + strings.TrimPrefix(install, "wsl:") + ")"
}

func (s system) askWindowsApp(page string) askResult {
	if !s.wsl || s.askWSL == nil {
		return askNone
	}
	file, err := s.wslKeyFile()
	if err != nil || !s.exists(file) {
		return askNone
	}
	// The Windows app may be on its reserve port (instance.PickPort): the
	// WSL cannot know which, so it asks both.
	win, _ := instance.Ports()
	alt, _ := instance.AltPorts()
	for _, p := range []int{win, alt} {
		if s.askWSL(instance.ControlPort(p), "wsl:"+s.getenv("WSL_DISTRO_NAME"), file, page, 3*time.Second) {
			return askOpened
		}
	}
	return askNoAnswer
}
