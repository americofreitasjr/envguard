package appwindow

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// T222: the window opens only the pages of the EnvGuard on this computer.
func TestT222LocalPage(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://127.0.0.1:4317/a?t=x":        true,
		"http://localhost:5000/a/1":          true,
		"http://127.0.0.1/a":                 false, // no port
		"https://127.0.0.1:4317/":            false,
		"http://example.com:80/":             false,
		"https://accounts.google.com/o/auth": false,
		"http://127.0.0.1.example.com:80/":   false,
		"http://ana@127.0.0.1:4317/":         false,
		"file:///etc/passwd":                 false,
		"javascript:alert(1)":                false,
		"http://127.0.0.1:0/":                false,
	} {
		if _, _, ok := LocalPage(raw); ok != want {
			t.Errorf("LocalPage(%q) = %v, queria %v", raw, ok, want)
		}
	}
}

func TestT222ParseWindowArgs(t *testing.T) {
	o, err := ParseWindowArgs([]string{"--url", "http://127.0.0.1:4317/?t=abc", "--titulo", "EnvGuard RC", "--pasta", "/tmp/j"})
	if err != nil || o.Host != "127.0.0.1:4317" || o.Port != 4317 || o.Title != "EnvGuard RC" || o.Width != 1100 || o.Height != 760 {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err := ParseWindowArgs([]string{"--url", "https://github.com/"}); !errors.Is(err, ErrNotLocal) {
		t.Errorf("endereço de fora: %v", err)
	}
	for _, bad := range [][]string{nil, {"--url", "http://127.0.0.1:1/", "extra"}, {"--url", "http://127.0.0.1:1/", "--tamanho", "10,10"}, {"--ponte"}} {
		if _, err := ParseWindowArgs(bad); err == nil {
			t.Errorf("%q deveria falhar", bad)
		}
	}
}

func TestWindowMark(t *testing.T) {
	u := MarkWindow("http://127.0.0.1:4317/a/x?t=abc")
	if !strings.Contains(u, "janela=1") || !strings.Contains(u, "t=abc") {
		t.Fatal(u)
	}
	args := WindowArgs("http://127.0.0.1:1/", "EnvGuard", "/d", 47613)
	if o, err := ParseWindowArgs(args); err != nil || o.Stay != 47613 {
		t.Fatalf("--fica: %+v %v", o, err)
	}
	if args[0] != "--url" || !strings.Contains(args[1], "janela=1") || args[3] != "EnvGuard" || args[5] != "/d" {
		t.Fatalf("%q", args)
	}
	r := httptest.NewRequest("GET", u, nil)
	w := httptest.NewRecorder()
	NoteWindow(w, r)
	c := w.Result().Cookies()
	if len(c) != 1 || c[0].Name != WindowCookie || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie: %+v", c)
	}
	plain := httptest.NewRequest("POST", "http://127.0.0.1:4318/a/x/approve", nil)
	if InWindow(plain) {
		t.Error("sem marca, não é a janela")
	}
	plain.AddCookie(c[0])
	if !InWindow(plain) {
		t.Error("com o cookie, é a janela")
	}
	w = httptest.NewRecorder()
	NoteWindow(w, httptest.NewRequest("GET", "http://127.0.0.1:1/", nil))
	if len(w.Result().Cookies()) != 0 {
		t.Error("sem ?janela=1, nenhum cookie")
	}
}

func TestWindowProgramNextToEnvGuard(t *testing.T) {
	have := map[string]bool{
		filepath.Join("/opt/eg", "envguard-janela"):        true,
		filepath.Join("/opt/eg", "envguard-rc-janela"):     true,
		filepath.Join("/opt/eg", "envguard-janela.exe"):    true,
		filepath.Join("/opt/eg", "envguard-rc-janela.exe"): true,
	}
	exists := func(p string) bool { return have[p] }
	for exe, want := range map[string]string{
		"/opt/eg/envguard":         filepath.Join("/opt/eg", "envguard-janela"),
		"/opt/eg/envguard-rc":      filepath.Join("/opt/eg", "envguard-rc-janela"),
		"/opt/eg/envguardw.exe":    filepath.Join("/opt/eg", "envguard-janela.exe"),
		"/opt/eg/envguardw-rc.exe": filepath.Join("/opt/eg", "envguard-rc-janela.exe"),
		"/opt/eg/outro":            "",
	} {
		goos := "linux"
		if strings.HasSuffix(exe, ".exe") {
			goos = "windows"
		}
		got, ok := windowProgram(goos, exe, exists)
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q %v, queria %q", exe, got, ok, want)
		}
	}
	if _, ok := windowProgram("linux", "/usr/bin/envguard", exists); ok {
		t.Error("sem o programa da janela ao lado, nada")
	}
	if WindowProgramFor("envguard.exe") != "envguard-janela.exe" || WindowProgramFor("envguard-rc") != "envguard-rc-janela" {
		t.Error(WindowProgramFor("envguard.exe"), WindowProgramFor("envguard-rc"))
	}
}

// The window program comes first, with the mark; if it does not start (Linux
// without the WebKitGTK), the notice says how to install and the browser
// window of §18 takes the page. On the WSL it is never used (§39.3).
func TestOpenWindowProgramFirst(t *testing.T) {
	t.Setenv(ProfileEnv, "")
	home := t.TempDir()
	var started []string
	start := func(p string, args []string, _ func()) error { started = append([]string{p}, args...); return nil }
	fallback := func(string) error { return nil }

	// The paths of this system: on Windows, filepath writes them with "\".
	prog := filepath.Join("/opt", "eg", "envguard-janela")
	s := fake("linux", false, prog, "google-chrome")
	s.home = func() (string, error) { return home, nil }
	s.exe = func() (string, error) { return filepath.Join("/opt", "eg", "envguard"), nil }
	var warn bytes.Buffer
	if err := s.open("http://127.0.0.1:4317/?t=a", Options{Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if len(started) < 3 || started[0] != prog || started[1] != "--url" || !strings.Contains(started[2], "janela=1") || warn.Len() != 0 || FellBack() {
		t.Fatalf("janela: %q aviso=%q", started, warn.String())
	}
	if b, ok := s.findAll(); !ok || b.Name != WindowName {
		t.Errorf("Find: %+v", b)
	}

	started = nil
	failing := 0
	startFail := func(p string, args []string, late func()) error {
		if strings.HasSuffix(p, "envguard-janela") {
			failing++
			return errors.New("exit status 127")
		}
		return start(p, args, late)
	}
	if err := s.open("http://127.0.0.1:4317/", Options{Warn: &warn}, startFail, fallback); err != nil {
		t.Fatal(err)
	}
	if failing != 1 || len(started) == 0 || started[0] != "/usr/bin/google-chrome" || !strings.Contains(warn.String(), WebKitNotice) {
		t.Fatalf("sem WebKitGTK: %q aviso=%q", started, warn.String())
	}

	started = nil
	w := fake("linux", true, prog, wslEdge)
	w.exe = s.exe
	dir := t.TempDir()
	w.toUnix = func(string) (string, error) { return filepath.Join(dir, "navegador"), nil }
	if err := w.open("http://127.0.0.1:4317/", Options{}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if len(started) == 0 || started[0] != wslEdge {
		t.Fatalf("WSL: %q", started)
	}
}

func (s system) findAll() (Browser, bool) {
	if p, ok := s.windowProgram(); ok {
		return Browser{Name: WindowName, Path: p}, true
	}
	return s.browser()
}

// The app follows the window program through its pid files (doc 06 §27.7).
func TestWindowsOpen(t *testing.T) {
	dir := t.TempDir()
	for _, pid := range []int{11, 22} {
		if err := os.WriteFile(PidFile(dir, pid), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	alive := func(pid int) bool { return pid == 22 }
	if !windowsOpen(dir, "linux", alive) {
		t.Fatal("a janela 22 está aberta")
	}
	if _, err := os.Stat(PidFile(dir, 11)); !os.IsNotExist(err) {
		t.Error("o arquivo da janela fechada deveria sair")
	}
	if windowsOpen(dir, "linux", func(int) bool { return false }) {
		t.Error("nenhuma janela aberta")
	}
	release, err := HoldPidFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !windowsOpen(dir, "linux", processAlive) {
		t.Error("esta janela está aberta")
	}
	release()
	if windowsOpen(dir, "linux", processAlive) {
		t.Error("depois de fechar, nenhuma")
	}
}

// T226: the window of an approval closes by itself when its server stops
// after the decision; a server that never answered does not close it.
func TestT226ServerWatch(t *testing.T) {
	run := func(limit int, ups ...bool) (closed bool, looks int) {
		clock := time.Unix(0, 0)
		w := ServerWatch{
			Up: func() bool {
				looks++
				if looks > len(ups) {
					return false
				}
				return ups[looks-1]
			},
			Wait: func(d time.Duration) bool { clock = clock.Add(d); return looks < limit },
			Poll: time.Second,
			Seen: 5 * time.Second,
			now:  func() time.Time { return clock },
		}
		return w.Run(), looks
	}
	if closed, looks := run(100, true, true, false, false); !closed || looks != 4 {
		t.Errorf("servidor parou: %v %d", closed, looks)
	}
	if closed, _ := run(5, true, false, true, false, true); closed {
		t.Error("uma falha só não fecha")
	}
	if closed, looks := run(100); closed || looks > 7 {
		t.Errorf("servidor que nunca respondeu: %v %d", closed, looks)
	}
}

// T265 (doc 06 §29.7): the window of the setup stays when its first server
// ends, while the fixed port answers, and closes when that one ends too.
func TestT265WindowStaysWithFixedPort(t *testing.T) {
	first, _ := net.Listen("tcp", "127.0.0.1:0")
	fixed, _ := net.Listen("tcp", "127.0.0.1:0")
	w := NewServerWatch(first.Addr().String(), fixed.Addr().(*net.TCPAddr).Port, nil)
	first.Close()
	if !w.Up() {
		t.Fatal("a janela fecharia ao passar do setup para o EnvGuard")
	}
	fixed.Close()
	for i := 0; w.Up() && i < 50; i++ { // the system may take a moment to free it
		time.Sleep(20 * time.Millisecond)
	}
	if w.Up() || w.Misses <= 2 {
		t.Fatalf("sem servidor: misses=%d", w.Misses)
	}
	// An approval window follows only its own server.
	other, _ := net.Listen("tcp", "127.0.0.1:0")
	defer other.Close()
	if NewServerWatch(first.Addr().String(), 0, nil).Up() {
		t.Fatal("a janela da aprovação não fecharia")
	}
}

// T224: the window program exposes no Go function to the page (no Wails
// binding) and opens only what ParseWindowArgs accepts (doc 06 §39.2).
func TestT224WindowProgramHasNoBridge(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "janela", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for _, banned := range []string{"Bind:", "EnumBind", "BindingsAllowedOrigins", "EnableDefaultContextMenu: true", "OpenInspectorOnStartup", "BrowserOpenURL"} {
		if strings.Contains(s, banned) {
			t.Errorf("janela/main.go não pode usar %s", banned)
		}
	}
	if !strings.Contains(s, "appwindow.ParseWindowArgs(os.Args[1:])") || !strings.Contains(s, "HoldPidFile") || !strings.Contains(s, "NewServerWatch") {
		t.Error("janela/main.go deve validar o endereço, manter o arquivo da janela e fechar com o servidor")
	}
}

// T230: on the WSL, with the Windows app open, on its port or on the reserve
// one, the page goes to it; when it does not answer (it closed without
// removing its key) or is closed (no key), the window of §18.
func TestT230WSLAsksWindowsApp(t *testing.T) {
	t.Setenv(ProfileEnv, "")
	dir := t.TempDir()
	key := filepath.Join(dir, "janela-wsl")
	var started []string
	start := func(p string, args []string, _ func()) error { started = append([]string{p}, args...); return nil }
	var defaulted string
	fallback := func(u string) error { defaulted = u; return nil }
	win, _ := instance.Ports()
	alt, _ := instance.AltPorts()
	answers := instance.ControlPort(win)
	mk := func(answer bool, asked *string) system {
		s := fake("linux", true, wslEdge, key)
		s.getenv = func(k string) string { return map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}[k] }
		s.toUnix = func(p string) (string, error) {
			if strings.HasSuffix(p, `\janela-wsl`) {
				return key, nil
			}
			return filepath.Join(dir, "navegador"), nil
		}
		s.askWSL = func(port int, install, file, page string, _ time.Duration) bool {
			*asked = install + " " + file + " " + page
			return answer && port == answers
		}
		return s
	}
	var asked string
	var warn bytes.Buffer
	if err := mk(true, &asked).open("http://127.0.0.1:47614/?t=a", Options{Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if asked != "wsl:Ubuntu "+key+" http://127.0.0.1:47614/?t=a" || started != nil || defaulted != "" || warn.Len() != 0 || FellBack() {
		t.Fatalf("app do Windows: pedido=%q iniciou=%q padrão=%q aviso=%q", asked, started, defaulted, warn.String())
	}
	asked = ""
	if err := mk(false, &asked).open("http://127.0.0.1:47614/?t=b", Options{Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if len(started) == 0 || started[0] != wslEdge || defaulted != "" {
		t.Fatalf("sem resposta, abre a janela do navegador: iniciou=%q padrão=%q aviso=%q", started, defaulted, warn.String())
	}
	started, asked, answers = nil, "", instance.ControlPort(alt)
	if err := mk(true, &asked).open("http://127.0.0.1:47614/?t=c", Options{Warn: &warn}, start, fallback); err != nil || asked == "" || started != nil {
		t.Fatalf("app do Windows na porta reserva: %v pedido=%q iniciou=%q", err, asked, started)
	}
	asked, warn = "", bytes.Buffer{}
	s := mk(true, &asked)
	s.exists = func(p string) bool { return p == wslEdge }
	if err := s.open("http://127.0.0.1:47614/", Options{Warn: &warn}, start, fallback); err != nil {
		t.Fatal(err)
	}
	if asked != "" || len(started) == 0 || started[0] != wslEdge {
		t.Fatalf("app do Windows fechado: pedido=%q iniciou=%q", asked, started)
	}
	if WSLTitle("wsl:Ubuntu") != "EnvGuard · WSL (Ubuntu)" {
		t.Error(WSLTitle("wsl:Ubuntu"))
	}
}

// T301: the window has the name of the launcher of its installation; with
// another name, the Linux dock shows no icon.
func TestT301LauncherName(t *testing.T) {
	for exe, want := range map[string]string{
		"/home/ana/.local/bin/envguard-janela":    "envguard",
		"/home/ana/.local/bin/envguard-rc-janela": "envguard-rc",
		"/tmp/outro": "envguard",
		"-janela":    "envguard",
		"":           "envguard",
	} {
		if got := LauncherName(exe); got != want {
			t.Errorf("LauncherName(%q) = %q, quero %q", exe, got, want)
		}
	}
	src, err := os.ReadFile("../../janela/main.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "Linux: &linux.Options{Icon: icon, ProgramName: appwindow.LauncherName(exe)}") {
		t.Error("a janela não leva o ícone e o nome do atalho no Linux")
	}
}
