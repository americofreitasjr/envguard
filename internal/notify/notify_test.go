package notify

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// T80: names with <, & and quotes do not change the notice; only names.
func TestToastXMLEscapes(t *testing.T) {
	n := Notice{Project: `loja<b>&"x'`, File: "dev&.env.enc", Tag: "<dev>", Op: "run · npm run dev", URL: "http://127.0.0.1:4000/a/" + strings.Repeat("ab", 16)}
	x := ToastXML(n)
	var doc struct {
		XMLName xml.Name `xml:"toast"`
		Launch  string   `xml:"launch,attr"`
		Type    string   `xml:"activationType,attr"`
		Texts   []string `xml:"visual>binding>text"`
	}
	if err := xml.Unmarshal([]byte(x), &doc); err != nil {
		t.Fatalf("XML inválido: %v\n%s", err, x)
	}
	if len(doc.Texts) != 3 || doc.Texts[0] != Title {
		t.Fatalf("textos: %q", doc.Texts)
	}
	if want := `loja<b>&"x' pede os valores de dev&.env.enc (ambiente <dev>)`; doc.Texts[1] != want {
		t.Errorf("linha 1 = %q, quer %q", doc.Texts[1], want)
	}
	if doc.Texts[2] != "run · npm run dev" {
		t.Errorf("linha 2 = %q", doc.Texts[2])
	}
	if doc.Type != "protocol" || doc.Launch != "envguard:"+n.URL {
		t.Errorf("launch = %q %q", doc.Type, doc.Launch)
	}
	if strings.Contains(x, "<b>") {
		t.Error("o nome do projeto virou marcação")
	}
}

func TestLinesCleanControlAndDirection(t *testing.T) {
	_, l1, _ := Notice{Project: "a\nb\u202Ec", File: "f"}.Lines()
	if strings.ContainsAny(l1, "\n\u202E") {
		t.Errorf("caracteres de controle ficaram: %q", l1)
	}
	_, l1, _ = Notice{Project: strings.Repeat("p", 200), File: "f"}.Lines()
	if len([]rune(l1)) > 120 {
		t.Errorf("nome não foi cortado: %d", len([]rune(l1)))
	}
	_, l1, _ = Notice{Project: "p", File: "f"}.Lines()
	if l1 != "p pede os valores de f" {
		t.Errorf("sem tag: %q", l1)
	}
	// The WSL side follows the project (doc 06 §20.4, T90).
	_, l1, _ = Notice{Project: "app-mobile", File: "dev.env.enc", Tag: "dev", Side: "WSL Ubuntu"}.Lines()
	if l1 != "app-mobile (WSL Ubuntu) pede os valores de dev.env.enc (ambiente dev)" {
		t.Errorf("com o lado: %q", l1)
	}
	_, l1, _ = Notice{File: "f", Side: "WSL Ubuntu"}.Lines()
	if l1 != "WSL Ubuntu pede os valores de f" {
		t.Errorf("lado sem projeto: %q", l1)
	}
}

// T83: the test notice cites no project and has no link.
func TestTestNotice(t *testing.T) {
	x := ToastXML(TestNotice())
	if strings.Contains(x, "launch=") || strings.Contains(x, "pede os valores") {
		t.Errorf("aviso de teste com pedido: %s", x)
	}
}

func TestToastScriptChecksRegistration(t *testing.T) {
	s := ToastScript(ToastXML(Notice{Project: "p", File: "f"}), "EnvGuard.Teste", "EnvGuard Teste")
	for _, want := range []string{"'EnvGuard Teste.lnk'", "System.AppUserModel.ID", "exit 3", "CreateToastNotifier('EnvGuard.Teste')", "appLogoOverride"} {
		if !strings.Contains(s, want) {
			t.Errorf("script sem %q", want)
		}
	}
	if strings.Contains(s, "pede os valores") {
		t.Error("o texto do pedido entrou no código do script (devia ir em base64)")
	}
}

func TestEncodeCommand(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString(EncodeCommand("ação 1"))
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	if got := string(utf16.Decode(u)); got != "ação 1" {
		t.Errorf("decodificado = %q", got)
	}
	args := PowerShellArgs("x")
	if strings.Join(args[:3], " ") != "-NoProfile -NonInteractive -EncodedCommand" {
		t.Errorf("args = %q", args)
	}
}

func TestNotifySendArgs(t *testing.T) {
	n := Notice{Project: "a&b", File: "f<1>", Op: "edit", URL: "http://127.0.0.1:1/a/x"}
	got := NotifySendArgs(n, "/i/envguard.png", true)
	want := []string{"--app-name=EnvGuard", "--icon=/i/envguard.png", "--action=abrir=Abrir pedido", "--wait", "--", Title, "a&amp;b pede os valores de f&lt;1&gt;\nedit"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("com ação:\n got %q\nwant %q", got, want)
	}
	got = NotifySendArgs(n, "", false)
	last := got[len(got)-1]
	if strings.Contains(strings.Join(got, " "), "--action") || strings.Contains(strings.Join(got, " "), "--icon") || !strings.HasSuffix(last, "\nA janela de aprovação está aberta.") {
		t.Errorf("sem ação: %q", got)
	}
}

func TestChoose(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	desk := env(map[string]string{"DISPLAY": ":0"})
	cases := []struct {
		name string
		e    Env
		want Path
	}{
		{"windows", Env{GOOS: "windows"}, Windows},
		{"wsl com notify-send e DISPLAY", Env{GOOS: "linux", WSL: true, Getenv: desk, HasNotifySend: true}, Windows},
		{"linux com área de trabalho", Env{GOOS: "linux", Getenv: desk, HasNotifySend: true}, Linux},
		{"linux wayland", Env{GOOS: "linux", Getenv: env(map[string]string{"WAYLAND_DISPLAY": "wayland-0"}), HasNotifySend: true}, Linux},
		{"linux sem sessão gráfica", Env{GOOS: "linux", Getenv: env(nil), HasNotifySend: true}, None},
		{"linux sem notify-send", Env{GOOS: "linux", Getenv: desk}, None},
		{"mac", Env{GOOS: "darwin", Getenv: desk, HasNotifySend: true}, None},
	}
	for _, c := range cases {
		if got := Choose(c.e); got != c.want {
			t.Errorf("%s: %v, quer %v", c.name, got, c.want)
		}
	}
}

// T81: no way to notify means an error for the test notice only; the
// request path ignores it.
func TestShowWithoutDesktop(t *testing.T) {
	ran := false
	nt := &Notifier{Env: &Env{GOOS: "linux"}, Run: func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }}
	if err := nt.Show(context.Background(), Notice{Project: "p"}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err = %v", err)
	}
	if ran {
		t.Error("rodou um programa sem área de trabalho")
	}
}

func TestShowWindowsNotRegistered(t *testing.T) {
	var name string
	var args []string
	nt := &Notifier{Env: &Env{GOOS: "windows"}, Run: func(_ context.Context, n string, a ...string) ([]byte, error) {
		name, args = n, a
		return nil, errors.New("PowerShell bloqueado")
	}}
	if err := nt.Show(context.Background(), Notice{Project: "p"}); err == nil {
		t.Error("falha do PowerShell sem erro")
	}
	if !strings.Contains(strings.ToLower(name), "powershell") || args[len(args)-2] != "-EncodedCommand" {
		t.Errorf("chamada: %s %q", name, args)
	}
}

func TestShowLinuxClickOpensOnlyWaiting(t *testing.T) {
	waiting := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, StatusSuffix) {
			if waiting {
				w.Write([]byte(`{"esperando":true}`))
			} else {
				w.Write([]byte(`{"esperando":false}`))
			}
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	page := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/a/" + strings.Repeat("0f", 16)
	var opened []string
	nt := &Notifier{
		Env:  &Env{GOOS: "linux", Getenv: func(k string) string { return map[string]string{"DISPLAY": ":0"}[k] }, HasNotifySend: true},
		Open: func(u string) error { opened = append(opened, u); return nil },
		Run: func(_ context.Context, n string, a ...string) ([]byte, error) {
			if a[0] == "--help" {
				return []byte("  -A, --action=[NAME=]Text...\n  -w, --wait"), nil
			}
			return []byte("abrir\n"), nil
		},
	}
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f", URL: page}); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 || opened[0] != page {
		t.Fatalf("abriu %q", opened)
	}
	waiting = false
	if err := nt.Show(context.Background(), Notice{Project: "p", File: "f", URL: page}); !errors.Is(err, ErrRefused) {
		t.Errorf("pedido encerrado: err = %v", err)
	}
	if len(opened) != 1 {
		t.Errorf("abriu um pedido que já terminou: %q", opened)
	}
}

// T84: the envguard: link opens only approval pages of this computer.
func TestParseApprovalURL(t *testing.T) {
	id := strings.Repeat("a1", 16)
	ok := map[string]string{
		"envguard:http://127.0.0.1:4321/a/" + id:       "http://127.0.0.1:4321/a/" + id,
		"ENVGUARD:http://127.0.0.1:4321/a/" + id:       "http://127.0.0.1:4321/a/" + id,
		"http://localhost:4321/a/" + id:                "http://localhost:4321/a/" + id,
		"envguard:http://127.0.0.1:4321/a/" + id + "/": "http://127.0.0.1:4321/a/" + id,
	}
	for in, want := range ok {
		got, err := ParseApprovalURL(in)
		if err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	bad := []string{
		"",
		"envguard:",
		"https://127.0.0.1:4321/a/" + id,
		"http://127.0.0.1/a/" + id,
		"http://127.0.0.1:0/a/" + id,
		"http://127.0.0.1:99999/a/" + id,
		"http://127.0.0.1:4321/a/" + id + "/approve",
		"http://127.0.0.1:4321/a/" + id + "/deny",
		"http://127.0.0.1:4321/a/" + id + "?x=1",
		"http://127.0.0.1:4321/a/" + id + "#x",
		"http://127.0.0.1:4321/e/" + id,
		"http://127.0.0.1:4321/a/" + strings.ToUpper(id),
		"http://127.0.0.1:4321/a/abc",
		"http://user@127.0.0.1:4321/a/" + id,
		"http://127.0.0.1.evil.com:4321/a/" + id,
		"http://evil.com/a/" + id,
		"http://192.168.0.1:4321/a/" + id,
		"file:///C:/Windows/System32/calc.exe",
		"javascript:alert(1)",
		"envguard:envguard:http://127.0.0.1:4321/a/" + id,
		"http://127.0.0.1:4321/a/" + id + " --outro",
	}
	for _, in := range bad {
		if got, err := ParseApprovalURL(in); err == nil {
			t.Errorf("%q aceito como %q", in, got)
		}
	}
}

// T84: a request that already ended does not open; nothing is posted.
func TestOpenIfWaiting(t *testing.T) {
	var methods []string
	waiting := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		if waiting {
			w.Write([]byte(`{"esperando":true}`))
		} else {
			w.Write([]byte(`{"esperando":false}`))
		}
	}))
	defer srv.Close()
	page := srv.URL + "/a/" + strings.Repeat("cd", 16)
	var opened []string
	open := func(u string) error { opened = append(opened, u); return nil }
	if err := OpenIfWaiting(context.Background(), "envguard:"+page, open); err != nil || len(opened) != 1 || opened[0] != page {
		t.Fatalf("esperando: err=%v abriu=%q", err, opened)
	}
	waiting = false
	if err := OpenIfWaiting(context.Background(), "envguard:"+page, open); err == nil || len(opened) != 1 {
		t.Errorf("terminado: err=%v abriu=%q", err, opened)
	}
	for _, m := range methods {
		if !strings.HasPrefix(m, "GET ") || !strings.HasSuffix(m, StatusSuffix) {
			t.Errorf("chamada inesperada: %s", m)
		}
	}
	srv.Close()
	if err := OpenIfWaiting(context.Background(), page, open); err == nil {
		t.Error("abriu sem resposta da página")
	}
}

func TestIconICO(t *testing.T) {
	ico := IconICO()
	png := IconPNG()
	if binary.LittleEndian.Uint16(ico[2:]) != 1 || binary.LittleEndian.Uint16(ico[4:]) != 1 {
		t.Fatal("cabeçalho do .ico")
	}
	if int(binary.LittleEndian.Uint32(ico[14:])) != len(png) || binary.LittleEndian.Uint32(ico[18:]) != 22 {
		t.Fatal("entrada do .ico")
	}
	if string(ico[22:26]) != "\x89PNG" {
		t.Fatal("o .ico não traz o PNG")
	}
}

// T83: install.ps1 writes the same identity as "Ligar avisos do Windows", and
// stays ASCII (PowerShell 5.1 reads it without BOM).
func TestInstallScripts(t *testing.T) {
	ps, err := os.ReadFile("../../scripts/install.ps1")
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range ps {
		if c > 127 {
			t.Fatalf("install.ps1 tem byte não ASCII na posição %d", i)
		}
	}
	s := strings.ReplaceAll(string(ps), "\r\n", "\n")
	for _, want := range []string{LinkTypeCS, "SetAppId($lnkPath, $appid)", "$appid = if ($rc) { 'EnvGuard.RC' } else { 'EnvGuard' }", "$cmd = if ($rc) { 'envguard-rc' } else { 'envguard' }", `CreateSubKey("Software\Classes\$cmd")`, "'URL Protocol'", `__abrir "%1"`, "__icone ico"} {
		if !strings.Contains(s, want) {
			t.Errorf("install.ps1 sem %q", want)
		}
	}
	sh, err := os.ReadFile("../../scripts/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".local/share/icons/hicolor/128x128/apps", "__icone png", ".local/share/applications", `"$apps/$cmd.desktop"`, "cmd=envguard; nome=EnvGuard", "cmd=envguard-rc; nome=\"EnvGuard RC\"", "grep -qi microsoft"} {
		if !strings.Contains(string(sh), want) {
			t.Errorf("install.sh sem %q", want)
		}
	}
}

func TestWSLRegistration(t *testing.T) {
	r := WSLRegistration(`C:\Users\ana\AppData\Local\EnvGuard`, "Ubuntu", "/home/ana/.local/bin/envguard", "")
	if r.Command != `"C:\Windows\System32\wsl.exe" -d Ubuntu -e /home/ana/.local/bin/envguard __abrir "%1"` {
		t.Errorf("comando: %s", r.Command)
	}
	s := r.Script()
	for _, want := range []string{LinkTypeCS, "SetAppId($lnk, 'EnvGuard')", `Software\Classes\envguard`, `'C:\Users\ana\AppData\Local\EnvGuard\envguard.ico'`} {
		if !strings.Contains(s, want) {
			t.Errorf("script sem %q", want)
		}
	}
	r = WSLRegistration(`C:\x`, "Ubuntu 24", "/home/a b/envguard", "")
	if !strings.Contains(r.Command, `-d "Ubuntu 24" -e "/home/a b/envguard"`) {
		t.Errorf("sem aspas: %s", r.Command)
	}
}

// §27.12: with wslg.exe, the shortcut and the link of the WSL open no
// terminal window; the home runs in the foreground of the hidden session.
func TestWSLRegistrationWithoutTerminal(t *testing.T) {
	r := WSLRegistration(`C:\x`, "Ubuntu 24", "/home/a b/envguard", WSLGWindowsPath)
	if r.Target != WSLGWindowsPath || r.Args != `-d "Ubuntu 24" -e "/home/a b/envguard" app --janela` {
		t.Errorf("atalho: %s %s", r.Target, r.Args)
	}
	if r.Command != `"C:\Program Files\WSL\wslg.exe" -d "Ubuntu 24" -e "/home/a b/envguard" __abrir "%1"` {
		t.Errorf("link: %s", r.Command)
	}
	for _, s := range []string{r.Target, r.Args, r.Command} {
		if strings.Contains(strings.ToLower(s), "cmd.exe") || strings.Contains(s, `System32\wsl.exe`) {
			t.Errorf("ainda passa por um terminal: %s", s)
		}
	}
}

// §27.12: a shortcut through cmd.exe is found by reading the .lnk, in the
// ASCII or the UTF-16 strings, whatever the case.
func TestShortcutUsesTerminal(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	utf16 := func(s string) []byte {
		var b []byte
		for _, c := range []byte(s) {
			b = append(b, c, 0)
		}
		return b
	}
	if !ShortcutUsesTerminal(write("a.lnk", append([]byte{0x4c, 0, 0, 0}, utf16(`C:\Windows\System32\CMD.EXE`)...))) {
		t.Error("cmd.exe em UTF-16 não achado")
	}
	if !ShortcutUsesTerminal(write("b.lnk", []byte("xx C:\\Windows\\System32\\cmd.exe xx"))) {
		t.Error("cmd.exe em ASCII não achado")
	}
	if ShortcutUsesTerminal(write("c.lnk", utf16(`C:\Users\ana\AppData\Local\Programs\envguard\envguardw.exe`))) {
		t.Error("envguardw.exe tomado por terminal")
	}
	if ShortcutUsesTerminal(filepath.Join(dir, "nao-existe.lnk")) || ShortcutUsesTerminal("") {
		t.Error("atalho ausente tomado por terminal")
	}
}

// doc 06 §39.1: a shortcut that still runs `home` is rewritten with `app`;
// "home" inside a path does not count.
func TestShortcutRunsHome(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	utf16 := func(s string) []byte {
		var b []byte
		for _, c := range []byte(s) {
			b = append(b, c, 0)
		}
		return b
	}
	yes := map[string][]byte{
		"win": append(append(utf16(`C:\Users\ana\envguardw.exe`), 4, 0), utf16("home")...),
		"wsl": utf16(`-d Ubuntu -e /home/ana/.local/bin/envguard home --janela`),
		"cmd": []byte(`/c title EnvGuard & "C:\x\envguard.exe" home || pause`),
	}
	for name, b := range yes {
		if !ShortcutRunsHome(write(name+".lnk", b)) {
			t.Errorf("%s: home não achado", name)
		}
	}
	no := map[string][]byte{
		"app":  utf16(`-d Ubuntu -e /home/ana/.local/bin/envguard app --janela`),
		"path": utf16(`C:\Users\home\envguardw.exe`),
		"word": []byte("homepage homes"),
	}
	for name, b := range no {
		if ShortcutRunsHome(write(name+".lnk", b)) {
			t.Errorf("%s: tomado por home", name)
		}
	}
	if ShortcutRunsHome(filepath.Join(dir, "nao-existe.lnk")) {
		t.Error("arquivo ausente")
	}
}
