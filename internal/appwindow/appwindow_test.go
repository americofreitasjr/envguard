package appwindow

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// fake builds a system where only the given paths exist.
func fake(goos string, wsl bool, paths ...string) system {
	have := map[string]bool{}
	for _, p := range paths {
		have[p] = true
	}
	return system{
		goos: goos,
		wsl:  wsl,
		getenv: func(k string) string {
			return map[string]string{"ProgramFiles": `C:\Program Files`, "ProgramFiles(x86)": `C:\Program Files (x86)`, "LOCALAPPDATA": `C:\Users\ana\AppData\Local`}[k]
		},
		exists: func(p string) bool { return have[p] },
		lookPath: func(f string) (string, error) {
			if have[f] {
				return "/usr/bin/" + f, nil
			}
			return "", errors.New("não achou")
		},
		home:            func() (string, error) { return "/home/ana", nil },
		winLocalAppData: func() (string, error) { return `C:\Users\ana\AppData\Local`, nil },
		toUnix: func(p string) (string, error) {
			p = strings.ReplaceAll(strings.TrimPrefix(p, `C:`), `\`, "/")
			return "/mnt/c" + p, nil
		},
		toWin: func(p string) (string, error) {
			return `C:` + strings.ReplaceAll(strings.TrimPrefix(p, "/mnt/c"), "/", `\`), nil
		},
		alive: func(int) bool { return true },
	}
}

const (
	wslEdge   = "/mnt/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe"
	wslChrome = "/mnt/c/Program Files/Google/Chrome/Application/chrome.exe"
	winEdge   = `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`
	winChrome = `C:\Program Files\Google\Chrome\Application\chrome.exe`
)

// T76: the command line has --app, the EnvGuard profile and --no-first-run.
func TestArgs(t *testing.T) {
	got := Args("http://127.0.0.1:5000/h/x", `C:\Users\ana\AppData\Local\EnvGuard\navegador`)
	want := []string{
		"--app=http://127.0.0.1:5000/h/x",
		`--user-data-dir=C:\Users\ana\AppData\Local\EnvGuard\navegador`,
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=1100,760",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Args = %q", got)
	}
}

func TestBrowserChoice(t *testing.T) {
	cases := []struct {
		name string
		s    system
		want Browser
		ok   bool
	}{
		{"wsl prefere o Edge", fake("linux", true, wslEdge, wslChrome), Browser{"Edge", wslEdge}, true},
		{"wsl sem Edge usa o Chrome", fake("linux", true, wslChrome), Browser{"Chrome", wslChrome}, true},
		{"wsl sem navegador", fake("linux", true), Browser{}, false},
		{"windows prefere o Edge", fake("windows", false, winEdge, winChrome), Browser{"Edge", winEdge}, true},
		{"windows sem Edge usa o Chrome", fake("windows", false, winChrome), Browser{"Chrome", winChrome}, true},
		{"mac: Chrome antes do Edge", fake("darwin", false, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
			Browser{"Chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}, true},
		{"mac só com o Edge", fake("darwin", false, "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
			Browser{"Edge", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"}, true},
		{"linux: Chromium antes do Edge", fake("linux", false, "chromium", "microsoft-edge"), Browser{"Chromium", "/usr/bin/chromium"}, true},
		{"linux sem navegador", fake("linux", false, "firefox"), Browser{}, false},
	}
	for _, c := range cases {
		got, ok := c.s.browser()
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %+v %v", c.name, got, ok)
		}
	}
}

// T76: from WSL, the profile is the Windows folder, the same as Windows uses.
func TestProfile(t *testing.T) {
	arg, local, err := fake("linux", true).profile()
	if err != nil || arg != `C:\Users\ana\AppData\Local\EnvGuard\navegador` || local != "/mnt/c/Users/ana/AppData/Local/EnvGuard/navegador" {
		t.Errorf("wsl: %q %q %v", arg, local, err)
	}
	arg, local, err = fake("windows", false).profile()
	if err != nil || arg != `C:\Users\ana\AppData\Local\EnvGuard\navegador` || local != arg {
		t.Errorf("windows: %q %q %v", arg, local, err)
	}
	arg, _, _ = fake("darwin", false).profile()
	if arg != "/home/ana/Library/Application Support/EnvGuard/navegador" {
		t.Errorf("mac: %q", arg)
	}
	arg, _, _ = fake("linux", false).profile()
	if arg != "/home/ana/.local/share/envguard/navegador" {
		t.Errorf("linux: %q", arg)
	}
}

// T76 and T77: the window opens with the browser found; without one, or when
// it fails to start, the default browser opens and the notice appears.
func TestOpen(t *testing.T) {
	t.Setenv(ProfileEnv, "")
	var started []string
	var defaulted string
	start := func(p string, args []string, _ func()) error { started = append([]string{p}, args...); return nil }
	fallback := func(u string) error { defaulted = u; return nil }

	s := fake("linux", true, wslEdge)
	dir := t.TempDir()
	s.toUnix = func(string) (string, error) { return filepath.Join(dir, "navegador"), nil }
	var warn bytes.Buffer
	if err := s.open("http://127.0.0.1:1/a", Options{Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if len(started) == 0 || started[0] != wslEdge || started[1] != "--app=http://127.0.0.1:1/a" ||
		started[2] != `--user-data-dir=C:\Users\ana\AppData\Local\EnvGuard\navegador` || defaulted != "" || warn.Len() != 0 || FellBack() {
		t.Fatalf("janela: %q padrão=%q aviso=%q", started, defaulted, warn.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "navegador")); err != nil {
		t.Errorf("a pasta do perfil deveria existir: %v", err)
	}

	started, warn = nil, bytes.Buffer{}
	if err := fake("linux", true).open("http://127.0.0.1:1/b", Options{Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if started != nil || defaulted != "http://127.0.0.1:1/b" || !strings.Contains(warn.String(), FallbackNotice) || !FellBack() {
		t.Fatalf("sem navegador: %q padrão=%q aviso=%q", started, defaulted, warn.String())
	}

	failing := func(string, []string, func()) error { return errors.New("falhou") }
	warn, defaulted = bytes.Buffer{}, ""
	s = fake("linux", false, "google-chrome")
	s.home = func() (string, error) { return t.TempDir(), nil }
	if err := s.open("http://127.0.0.1:1/c", Options{Warn: &warn}, failing, fallback); err != nil {
		t.Fatal(err)
	}
	if defaulted != "http://127.0.0.1:1/c" || !strings.Contains(warn.String(), FallbackNotice) || !FellBack() {
		t.Fatalf("falha ao abrir: padrão=%q aviso=%q", defaulted, warn.String())
	}

	// The browser looked started but failed later: the page goes to the
	// default browser, with the notice.
	var lateCall func()
	lateFail := func(_ string, _ []string, late func()) error { lateCall = late; return nil }
	warn, defaulted = bytes.Buffer{}, ""
	if err := s.open("http://127.0.0.1:1/e", Options{Warn: &warn}, lateFail, fallback); err != nil {
		t.Fatal(err)
	}
	if defaulted != "" || FellBack() {
		t.Fatalf("abriu no navegador padrão antes da falha: %q", defaulted)
	}
	lateCall()
	if defaulted != "http://127.0.0.1:1/e" || !strings.Contains(warn.String(), FallbackNotice) || !FellBack() {
		t.Fatalf("falha depois de abrir: padrão=%q aviso=%q", defaulted, warn.String())
	}

	// T78: "navegador padrão" goes back to the behavior before, without notice.
	started, warn, defaulted = nil, bytes.Buffer{}, ""
	if err := fake("linux", true, wslEdge).open("http://127.0.0.1:1/d", Options{DefaultBrowser: true, Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if started != nil || defaulted != "http://127.0.0.1:1/d" || warn.Len() != 0 || FellBack() {
		t.Fatalf("navegador padrão: %q padrão=%q aviso=%q", started, defaulted, warn.String())
	}
}

func TestInUseUnix(t *testing.T) {
	dir := t.TempDir()
	s := fake("linux", false)
	if s.inUse(dir) {
		t.Fatal("pasta sem trava não está em uso")
	}
	if err := os.Symlink("computador-4242", filepath.Join(dir, "SingletonLock")); err != nil {
		t.Skip("sem link simbólico:", err)
	}
	if !s.inUse(dir) {
		t.Error("com a trava de um processo vivo, está em uso")
	}
	s.alive = func(int) bool { return false }
	if s.inUse(dir) {
		t.Error("trava de um processo que já saiu não conta")
	}
}

func TestInUseWindowsLockfile(t *testing.T) {
	dir := t.TempDir()
	s := fake("windows", false)
	s.exists = fileExists
	if s.inUse(dir) {
		t.Fatal("pasta sem lockfile não está em uso")
	}
	// A lockfile that can be deleted is left over from a closed browser.
	if err := os.WriteFile(filepath.Join(dir, "lockfile"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.inUse(dir) {
		t.Error("lockfile solto não conta como em uso")
	}
}

// T79: Clear deletes only the profile folder, and not while it is in use.
func TestClear(t *testing.T) {
	root := t.TempDir()
	prof := filepath.Join(root, "navegador")
	other := filepath.Join(root, "outro")
	for _, d := range []string{filepath.Join(prof, "Default"), other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(ProfileEnv, prof)
	s := fake("linux", false)
	s.getenv = os.Getenv
	if err := s.clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prof); !os.IsNotExist(err) {
		t.Error("o perfil deveria ter sido apagado")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("a outra pasta deveria ficar")
	}
	if err := s.clear(); err != nil {
		t.Errorf("limpar sem perfil: %v", err)
	}
	if err := os.MkdirAll(prof, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("computador-"+strconv.Itoa(os.Getpid()), filepath.Join(prof, "SingletonLock")); err != nil {
		t.Skip("sem link simbólico:", err)
	}
	if err := s.clear(); !errors.Is(err, ErrInUse) {
		t.Errorf("perfil em uso: %v", err)
	}
	if _, err := os.Stat(prof); err != nil {
		t.Error("o perfil em uso deveria ficar")
	}
}

func TestHeadTags(t *testing.T) {
	if !strings.HasPrefix(FaviconHref, "data:image/svg+xml,") || strings.ContainsAny(FaviconHref, `"<>#`) || strings.Contains(FaviconHref, "http://") {
		t.Errorf("ícone: %q", FaviconHref)
	}
	if !strings.Contains(HeadTags, `<meta name="theme-color" content="#0F766E">`) {
		t.Errorf("theme-color: %q", HeadTags)
	}
}

// §18.3: every page has the icon, the title bar color and "EnvGuard · " titles.
func TestPagesHead(t *testing.T) {
	for _, p := range []string{
		"../homepage/homepage.html", "../release/approve.html", "../setup/setup.html",
		"../editor/editor.html", "../export/export.html", "../logpage/logpage.html",
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), HeadTags) || !strings.Contains(string(b), "<title>EnvGuard · ") {
			t.Errorf("%s: cabeçalho sem o ícone, a cor ou o título", p)
		}
	}
}
