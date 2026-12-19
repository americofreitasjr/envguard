package instance

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsTestExe(t *testing.T) {
	for exe, want := range map[string]bool{
		"/home/ana/.local/bin/envguard-rc":                                true,
		`C:\Users\ana\AppData\Local\Programs\envguard-rc\envguard-rc.exe`: true,
		"/home/ana/.local/bin/envguard":                                   false,
		`C:\x\ENVGUARD-RC.EXE`:                                            true,
		"/tmp/go-build/cli.test":                                          false,
		"/home/ana/.local/bin/envguard-rc-velho":                          false,
	} {
		if got := isTestExe(exe); got != want {
			t.Errorf("%s: %v, quero %v", exe, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	defer SetForTest(false)()
	if Command() != "envguard" || Display() != "EnvGuard" || Scheme() != "envguard" || AppID() != "EnvGuard" || Folder("EnvGuard") != "EnvGuard" {
		t.Fatal("nomes da instalação principal mudaram")
	}
	if w, l := Ports(); w != 47613 || l != 47614 {
		t.Fatal("portas da principal mudaram")
	}
	SetForTest(true)
	if Command() != "envguard-rc" || Display() != "EnvGuard RC" || Scheme() != "envguard-rc" || AppID() != "EnvGuard.RC" || Folder("EnvGuard") != "envguard-rc" {
		t.Fatal("nomes da instalação de teste")
	}
	if w, l := Ports(); w != 47615 || l != 47616 {
		t.Fatal("portas da instalação de teste")
	}
}

func TestMark(t *testing.T) {
	page := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="x.zip"`)
			_, _ = w.Write([]byte("PK\x03\x04<body>"))
		case "/ir":
			http.Redirect(w, r, "/", http.StatusSeeOther)
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<!doctype html><title>EnvGuard · Início</title><body class="x"><h1>oi</h1>`))
		}
	}
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	defer SetForTest(false)()
	if rec := get(Mark(http.HandlerFunc(page)), "/"); strings.Contains(rec.Body.String(), "Versão de teste") || strings.Contains(rec.Body.String(), "EnvGuard RC") {
		t.Fatal("a instalação principal ganhou a faixa")
	}
	SetForTest(true)
	h := Mark(http.HandlerFunc(page))
	rec := get(h, "/")
	body := rec.Body.String()
	if rec.Code != http.StatusForbidden || !strings.Contains(body, `<title>EnvGuard RC · Início</title>`) || !strings.Contains(body, `<body class="x">`+Banner+`<h1>`) {
		t.Fatalf("página de teste sem a faixa: %d %s", rec.Code, body)
	}
	if rec := get(h, "/zip"); rec.Body.String() != "PK\x03\x04<body>" {
		t.Fatal("o download foi alterado")
	}
	if rec := get(h, "/ir"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("redirecionamento: %d", rec.Code)
	}
}

// Issue #17: the title names the installation, in the main one too, so the
// Windows and WSL windows of one computer are told apart.
func TestMarkWhere(t *testing.T) {
	page := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>EnvGuard · Início</title><body><h1>oi</h1>`))
	})
	get := func() string {
		rec := httptest.NewRecorder()
		Mark(page).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		return rec.Body.String()
	}
	defer SetForTest(false)()
	defer SetWhere("")
	SetWhere("DEV-2024 · WSL (Ubuntu) <x>")
	if b := get(); !strings.Contains(b, "<title>EnvGuard · DEV-2024 · WSL (Ubuntu) &lt;x&gt; · Início</title>") || strings.Contains(b, "Versão de teste") {
		t.Fatalf("título da principal sem o nome da instalação: %s", b)
	}
	SetForTest(true)
	if b := get(); !strings.Contains(b, "<title>EnvGuard RC · DEV-2024 · WSL (Ubuntu) &lt;x&gt; · Início</title>") || !strings.Contains(b, "Versão de teste") {
		t.Fatalf("título da instalação de teste sem o nome: %s", b)
	}
}

// T120: the window executable sits next to the terminal one, with the
// names of each installation.
func TestExecutables(t *testing.T) {
	for _, c := range []struct{ in, cli, win string }{
		{`C:\Users\ana\AppData\Local\Programs\envguard\envguard.exe`, `C:\Users\ana\AppData\Local\Programs\envguard\envguard.exe`, `C:\Users\ana\AppData\Local\Programs\envguard\envguardw.exe`},
		{`C:\p\envguardw.exe`, `C:\p\envguard.exe`, `C:\p\envguardw.exe`},
		{`C:\p\envguard-rc.exe`, `C:\p\envguard-rc.exe`, `C:\p\envguardw-rc.exe`},
		{`C:\p\EnvGuardW-RC.EXE`, `C:\p\envguard-rc.EXE`, `C:\p\envguardw-rc.EXE`},
		{"/home/ana/.local/bin/envguard", "/home/ana/.local/bin/envguard", "/home/ana/.local/bin/envguardw"},
	} {
		cli, win, ok := Executables(c.in)
		if !ok || cli != c.cli || win != c.win {
			t.Errorf("Executables(%q) = %q, %q, %v", c.in, cli, win, ok)
		}
	}
	if cli, win, ok := Executables(`C:\p\meu.exe`); ok || cli != `C:\p\meu.exe` || win != "" {
		t.Errorf("nome próprio: %q %q %v", cli, win, ok)
	}
	if !isTestExe(`C:\p\envguardw-rc.exe`) || isTestExe(`C:\p\envguardw.exe`) {
		t.Error("envguardw-rc.exe não é reconhecido como a instalação de teste")
	}
}
