package notify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// decodeScript undoes PowerShellArgs: the script that would run.
func decodeScript(t *testing.T, args []string) string {
	t.Helper()
	if len(args) < 4 || args[len(args)-2] != "-EncodedCommand" {
		t.Fatalf("argumentos do PowerShell: %q", args)
	}
	b, err := base64.StdEncoding.DecodeString(args[len(args)-1])
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

func TestPathString(t *testing.T) {
	for p, want := range map[Path]string{None: "nenhum", Windows: "Windows", Linux: "Linux", Path(9): "nenhum"} {
		if p.String() != want {
			t.Errorf("Path(%d) = %q", p, p.String())
		}
	}
}

// The first line of the notice in each combination of names (§19.2).
func TestLinesWording(t *testing.T) {
	cases := []struct {
		n    Notice
		want string
	}{
		{Notice{File: "dev.env.enc", URL: "u"}, "Um pedido para os valores de dev.env.enc"},
		{Notice{Project: "loja", URL: "u"}, "loja pede os valores de um arquivo"},
		{Notice{Project: "loja", URL: "u", Tag: "prod"}, "loja pede os valores de um arquivo (ambiente prod)"},
		{Notice{Project: "  ", File: "f"}, "Um pedido para os valores de f"},
	}
	for _, c := range cases {
		title, l1, _ := c.n.Lines()
		if title != Title || l1 != c.want {
			t.Errorf("%+v: %q %q, quer %q", c.n, title, l1, c.want)
		}
	}
	title, l1, l2 := TestNotice().Lines()
	if title != "Aviso de teste" || !strings.Contains(l1, "vão aparecer assim") || l2 != "Nenhum pedido foi feito." {
		t.Errorf("aviso de teste: %q %q %q", title, l1, l2)
	}
}

func TestCleanCutsAndMarks(t *testing.T) {
	if got := clean(strings.Repeat("a", 61), 60); got != strings.Repeat("a", 60)+"…" {
		t.Errorf("corte: %q", got)
	}
	if got := clean(strings.Repeat("a", 60), 60); got != strings.Repeat("a", 60) {
		t.Errorf("no limite: %q", got)
	}
	if got := clean("a\u200bb\ufeffc\u2066d\te", 60); got != "a b c d e" {
		t.Errorf("caracteres invisíveis: %q", got)
	}
	if got := clean("ação 🚀", 60); got != "ação 🚀" {
		t.Errorf("texto comum mudou: %q", got)
	}
}

func TestLaunchURI(t *testing.T) {
	if LaunchURI("") != "" {
		t.Error("link sem endereço")
	}
	if got := LaunchURI("http://127.0.0.1:1/a/x"); got != "envguard:http://127.0.0.1:1/a/x" {
		t.Errorf("link: %q", got)
	}
	restore := instance.SetForTest(true)
	defer restore()
	if got := LaunchURI("http://127.0.0.1:1/a/x"); got != "envguard-rc:http://127.0.0.1:1/a/x" {
		t.Errorf("link da instalação de teste: %q", got)
	}
}

// The registration looked for is the EnvGuard one by default, and the
// override when the Notifier has one; the notice text goes in base64.
func TestShowWindowsUsesRegistration(t *testing.T) {
	for _, c := range []struct {
		nt           Notifier
		lnk, appID   string
		testInstance bool
	}{
		{Notifier{}, "'EnvGuard.lnk'", "CreateToastNotifier('EnvGuard')", false},
		{Notifier{}, "'EnvGuard RC.lnk'", "CreateToastNotifier('EnvGuard.RC')", true},
		{Notifier{AppID: "EnvGuard.Teste", Shortcut: "EnvGuard Teste"}, "'EnvGuard Teste.lnk'", "CreateToastNotifier('EnvGuard.Teste')", false},
	} {
		restore := instance.SetForTest(c.testInstance)
		var script string
		nt := c.nt
		nt.Env = &Env{GOOS: "windows"}
		nt.Run = func(_ context.Context, _ string, a ...string) ([]byte, error) {
			script = decodeScript(t, a)
			return nil, nil
		}
		err := nt.Show(context.Background(), Notice{Project: "loja", File: "f", URL: "http://127.0.0.1:1/a/" + strings.Repeat("ab", 16)})
		restore()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(script, c.lnk) || !strings.Contains(script, c.appID) {
			t.Errorf("script sem %s ou %s", c.lnk, c.appID)
		}
		if strings.Contains(script, "loja") {
			t.Error("o nome do projeto entrou no código do script")
		}
	}
}

// Exit 3 of the script is "not registered"; other failures are named, and
// the verbose log gets one line, never a value.
func TestShowWindowsErrors(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sem sh para simular a saída do PowerShell")
	}
	exit3 := exec.Command(sh, "-c", "exit 3").Run()
	exit1 := exec.Command(sh, "-c", "exit 1").Run()
	var log bytes.Buffer
	nt := &Notifier{Env: &Env{GOOS: "windows"}, Log: &log, Run: func(context.Context, string, ...string) ([]byte, error) { return nil, exit3 }}
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f"}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("saída 3: %v", err)
	}
	if !strings.HasPrefix(log.String(), "EnvGuard: aviso de aprovação não mostrado: o EnvGuard não está registrado no menu Iniciar do Windows") {
		t.Errorf("log: %q", log.String())
	}
	log.Reset()
	nt.Run = func(context.Context, string, ...string) ([]byte, error) { return nil, exit1 }
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f"}); err == nil || errors.Is(err, ErrNotRegistered) || !strings.HasPrefix(err.Error(), "PowerShell: ") {
		t.Errorf("saída 1: %v", err)
	}
	if strings.Count(log.String(), "\n") != 1 {
		t.Errorf("log devia ter uma linha: %q", log.String())
	}
}

// Without Log, failures print nothing; a request that already ended logs
// nothing either.
func TestShowSilentFailures(t *testing.T) {
	nt := &Notifier{Env: &Env{GOOS: "darwin"}}
	if err := nt.Show(context.Background(), Notice{Project: "p"}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("mac: %v", err)
	}
	var log bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	nt = &Notifier{Env: &Env{GOOS: "darwin"}, Log: &log}
	_ = nt.Show(ctx, Notice{Project: "p"})
	if log.Len() != 0 {
		t.Errorf("pedido encerrado registrou: %q", log.String())
	}
}

func linuxNotifier(run func(ctx context.Context, name string, a ...string) ([]byte, error)) *Notifier {
	return &Notifier{
		Env: &Env{GOOS: "linux", Getenv: func(k string) string { return map[string]string{"WAYLAND_DISPLAY": "w"}[k] }, HasNotifySend: true},
		Run: run,
	}
}

// An old notify-send (without --action) gets no button and no --wait; the
// text says the window is open, and nothing is opened.
func TestShowLinuxOldNotifySend(t *testing.T) {
	var got []string
	opened := false
	nt := linuxNotifier(func(_ context.Context, _ string, a ...string) ([]byte, error) {
		if a[0] == "--help" {
			return []byte("Usage: notify-send [OPTION...] <SUMMARY> [BODY]"), nil
		}
		got = a
		return []byte("abrir\n"), nil
	})
	nt.Open = func(string) error { opened = true; return nil }
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f", URL: "http://127.0.0.1:1/a/" + strings.Repeat("0f", 16)}); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(got, " ")
	if strings.Contains(all, "--action") || strings.Contains(all, "--wait") || !strings.HasSuffix(got[len(got)-1], "A janela de aprovação está aberta.") {
		t.Errorf("notify-send antigo: %q", got)
	}
	if opened {
		t.Error("abriu a página sem o botão")
	}
}

func TestShowLinuxErrors(t *testing.T) {
	nt := linuxNotifier(func(_ context.Context, _ string, a ...string) ([]byte, error) {
		if a[0] == "--help" {
			return nil, errors.New("sem ajuda")
		}
		return nil, errors.New("sem servidor de avisos")
	})
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f"}); err == nil || err.Error() != "notify-send: sem servidor de avisos" {
		t.Errorf("falha do notify-send: %v", err)
	}
	// The request ended while the notice was up: no error.
	ctx, cancel := context.WithCancel(context.Background())
	nt = linuxNotifier(func(_ context.Context, _ string, a ...string) ([]byte, error) {
		if a[0] == "--help" {
			return []byte("--action"), nil
		}
		cancel()
		return nil, errors.New("signal: killed")
	})
	if err := nt.Show(ctx, Notice{Project: "p", File: "f", URL: "http://127.0.0.1:1/a/" + strings.Repeat("0f", 16)}); err != nil {
		t.Errorf("pedido encerrado: %v", err)
	}
	// The notice closed without the click: nothing opens.
	opened := false
	nt = linuxNotifier(func(_ context.Context, _ string, a ...string) ([]byte, error) {
		if a[0] == "--help" {
			return []byte("--action"), nil
		}
		return []byte("\n"), nil
	})
	nt.Open = func(string) error { opened = true; return nil }
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f", URL: "http://127.0.0.1:1/a/" + strings.Repeat("0f", 16)}); err != nil || opened {
		t.Errorf("fechado sem clique: %v aberto=%v", err, opened)
	}
}

// The icon goes on the notice only when install.sh put it there.
func TestShowLinuxIconOnlyWhenInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var args []string
	nt := linuxNotifier(func(_ context.Context, _ string, a ...string) ([]byte, error) {
		if a[0] != "--help" {
			args = a
		}
		return nil, nil
	})
	_ = nt.Show(context.Background(), Notice{Project: "p", File: "f"})
	if strings.Contains(strings.Join(args, " "), "--icon") {
		t.Errorf("ícone sem arquivo: %q", args)
	}
	icon := LinuxIcon()
	if err := os.MkdirAll(filepath.Dir(icon), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(icon, IconPNG(), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = nt.Show(context.Background(), Notice{Project: "p", File: "f"})
	if !strings.Contains(strings.Join(args, " "), "--icon="+icon) {
		t.Errorf("ícone instalado não usado: %q", args)
	}
}

func TestLinuxPaths(t *testing.T) {
	t.Setenv("HOME", "/home/ana")
	if runtime.GOOS == "windows" {
		t.Skip("caminhos do Linux")
	}
	if got := LinuxIcon(); got != "/home/ana/.local/share/icons/hicolor/128x128/apps/envguard.png" {
		t.Errorf("ícone: %q", got)
	}
	if got := LinuxDesktopFile(); got != "/home/ana/.local/share/applications/envguard.desktop" {
		t.Errorf("atalho: %q", got)
	}
	restore := instance.SetForTest(true)
	defer restore()
	if got := LinuxDesktopFile(); got != "/home/ana/.local/share/applications/envguard-rc.desktop" {
		t.Errorf("atalho de teste: %q", got)
	}
	if got := LinuxIcon(); !strings.HasSuffix(got, "/envguard-rc.png") {
		t.Errorf("ícone de teste: %q", got)
	}
	t.Setenv("HOME", "")
	if LinuxIcon() != "" || LinuxDesktopFile() != "" {
		t.Error("sem HOME, devolveu caminho")
	}
}

func TestIsWSLFromEnv(t *testing.T) {
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	if got := IsWSL(); got != (runtime.GOOS == "linux") {
		t.Errorf("IsWSL com WSL_DISTRO_NAME = %v", got)
	}
	if e := Here(); e.GOOS != runtime.GOOS || e.WSL != IsWSL() || e.Getenv == nil {
		t.Errorf("Here: %+v", e)
	}
}

// The status check refuses anything but 200 with {"esperando":true}, and
// never follows a redirect.
func TestWaitingAnswers(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"500": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) },
		"500 com sim": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(500)
			w.Write([]byte(`{"esperando":true}`))
		},
		"201 com sim": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(201)
			w.Write([]byte(`{"esperando":true}`))
		},
		"json ruim":   func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("{esperando")) },
		"falso":       func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"esperando":false}`)) },
		"redirect":    func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/sim", http.StatusFound) },
		"outro campo": func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"waiting":true}`)) },
	}
	for name, h := range cases {
		mux := http.NewServeMux()
		mux.HandleFunc("/a/x"+StatusSuffix, h)
		mux.HandleFunc("/sim", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"esperando":true}`)) })
		srv := httptest.NewServer(mux)
		if Waiting(context.Background(), srv.URL+"/a/x") {
			t.Errorf("%s: tido como esperando", name)
		}
		srv.Close()
	}
	// The right answer is the only one taken as waiting.
	mux := http.NewServeMux()
	mux.HandleFunc("/a/x"+StatusSuffix, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"esperando":true}`)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if !Waiting(context.Background(), srv.URL+"/a/x") {
		t.Error("200 com esperando=true não tido como esperando")
	}
	if Waiting(context.Background(), "::nao é url") {
		t.Error("endereço inválido tido como esperando")
	}
}

func TestUnregisterScript(t *testing.T) {
	s := UnregisterScript("", "")
	for _, want := range []string{"'EnvGuard.lnk'", `Software\Classes\envguard'`, AssocChangedPS, "SilentlyContinue"} {
		if !strings.Contains(s, want) {
			t.Errorf("script sem %q", want)
		}
	}
	s = UnregisterScript("EnvGuard RC", "envguard-rc")
	if !strings.Contains(s, "'EnvGuard RC.lnk'") || !strings.Contains(s, `Software\Classes\envguard-rc'`) {
		t.Errorf("script de teste: %s", s)
	}
	// A quote in the name does not end the PowerShell string.
	if s := UnregisterScript("a'b", "x"); !strings.Contains(s, "'a''b.lnk'") {
		t.Errorf("aspas: %s", s)
	}
}

func TestWindowsFoldersPaths(t *testing.T) {
	var none WindowsFolders
	if none.StartMenuShortcut() != "" || none.InstalledExe() != "" {
		t.Error("pastas vazias deram caminho")
	}
	if h, w := none.WSLIconDir(); h != "" || w != "" {
		t.Error("pastas vazias deram pasta de ícones")
	}
	f := WindowsFolders{LocalAppData: "/mnt/c/Users/ana/AppData/Local", AppData: "/mnt/c/Users/ana/AppData/Roaming", WinLocalAppData: `C:\Users\ana\AppData\Local`}
	if got := f.StartMenuShortcut(); got != filepath.Join(f.AppData, "Microsoft", "Windows", "Start Menu", "Programs", "EnvGuard.lnk") {
		t.Errorf("atalho: %q", got)
	}
	if got := f.InstalledExe(); got != filepath.Join(f.LocalAppData, "Programs", "envguard", "envguard.exe") {
		t.Errorf("exe: %q", got)
	}
	if h, w := f.WSLIconDir(); h != filepath.Join(f.LocalAppData, "EnvGuard") || w != `C:\Users\ana\AppData\Local\EnvGuard` {
		t.Errorf("ícones: %q %q", h, w)
	}
	restore := instance.SetForTest(true)
	defer restore()
	if h, w := f.WSLIconDir(); !strings.HasSuffix(h, "envguard-rc") || !strings.HasSuffix(w, `\envguard-rc`) {
		t.Errorf("ícones de teste: %q %q", h, w)
	}
	if !strings.HasSuffix(f.StartMenuShortcut(), "EnvGuard RC.lnk") {
		t.Errorf("atalho de teste: %q", f.StartMenuShortcut())
	}
}

// The Avisos section reads the Windows side from files only.
func TestStateOf(t *testing.T) {
	mk := func(t *testing.T) WindowsFolders {
		root := t.TempDir()
		return WindowsFolders{LocalAppData: filepath.Join(root, "Local"), AppData: filepath.Join(root, "Roaming"), WinLocalAppData: `C:\L`}
	}
	touch := func(t *testing.T, p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := mk(t)
	if s := StateOf(f); s != (WSLState{}) {
		t.Errorf("nada instalado: %+v", s)
	}
	if s := StateOf(WindowsFolders{}); s != (WSLState{}) {
		t.Errorf("sem pastas: %+v", s)
	}
	// Registered by install.ps1: the shortcut without the WSL icons.
	touch(t, f.StartMenuShortcut())
	if s := StateOf(f); !s.Registered || s.FromWSL || !s.WindowsInstalled {
		t.Errorf("registro do Windows: %+v", s)
	}
	// Registered by "Ligar avisos do Windows".
	dir, _ := f.WSLIconDir()
	touch(t, filepath.Join(dir, "envguard.ico"))
	if s := StateOf(f); !s.Registered || !s.FromWSL || s.WindowsInstalled {
		t.Errorf("registro do WSL: %+v", s)
	}
	touch(t, f.InstalledExe())
	if s := StateOf(f); !s.WindowsInstalled {
		t.Errorf("exe instalado: %+v", s)
	}
	// Icons left over without the shortcut are not a registration.
	g := mk(t)
	d2, _ := g.WSLIconDir()
	touch(t, filepath.Join(d2, "envguard.ico"))
	if s := StateOf(g); s.Registered || s.FromWSL {
		t.Errorf("ícones soltos: %+v", s)
	}
}

// Without the distro, the executable or the folders, nothing is written and
// PowerShell is not called.
func TestRegisterFromWSLRefusesMissingData(t *testing.T) {
	f := WindowsFolders{LocalAppData: t.TempDir(), AppData: t.TempDir(), WinLocalAppData: `C:\L`}
	for _, c := range []struct {
		f           WindowsFolders
		distro, exe string
		want        string
	}{
		{f, "", "/usr/local/bin/envguard", "distribuição do WSL ou executável não encontrados"},
		{f, "Ubuntu", "", "distribuição do WSL ou executável não encontrados"},
		{WindowsFolders{}, "Ubuntu", "/usr/local/bin/envguard", "pastas do Windows não encontradas"},
	} {
		if err := RegisterFromWSL(context.Background(), c.f, c.distro, c.exe); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v", c, err)
		}
	}
	entries, _ := os.ReadDir(f.LocalAppData)
	if len(entries) != 0 {
		t.Errorf("escreveu arquivos: %v", entries)
	}
}

// Removing the WSL registration does nothing when it belongs to Windows.
func TestUnregisterFromWSLLeavesWindowsRegistration(t *testing.T) {
	root := t.TempDir()
	f := WindowsFolders{LocalAppData: filepath.Join(root, "Local"), AppData: filepath.Join(root, "Roaming"), WinLocalAppData: `C:\L`}
	lnk := f.StartMenuShortcut()
	if err := os.MkdirAll(filepath.Dir(lnk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lnk, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UnregisterFromWSL(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lnk); err != nil {
		t.Error("apagou o registro do Windows")
	}
	if err := UnregisterFromWSL(context.Background(), WindowsFolders{}); err != nil {
		t.Errorf("sem pastas: %v", err)
	}
}

// Outside Windows and WSL there are no Windows folders.
func TestFindWindowsFoldersOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" || IsWSL() {
		t.Skip("só fora do Windows e do WSL")
	}
	if _, err := FindWindowsFolders(); !errors.Is(err, ErrUnsupported) {
		t.Errorf("FindWindowsFolders: %v", err)
	}
}

func TestWinArg(t *testing.T) {
	for in, want := range map[string]string{
		"Ubuntu":        "Ubuntu",
		"Ubuntu 24.04":  `"Ubuntu 24.04"`,
		"a&b":           `"a&b"`,
		"a|b":           `"a|b"`,
		"a^b":           `"a^b"`,
		"/home/ana/bin": "/home/ana/bin",
	} {
		if got := winArg(in); got != want {
			t.Errorf("winArg(%q) = %q, quer %q", in, got, want)
		}
	}
}
