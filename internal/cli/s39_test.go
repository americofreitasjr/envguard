package cli

import (
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// T220–T221 (doc 06 §39.1): `envguard home` left; `envguard app` and
// `envguard --fechar` take its place. What older versions left behind (a
// shortcut without a terminal, the handover after an update) still runs.
func TestT221HomeRefusedWithSuggestion(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	for _, args := range [][]string{{"home"}, {"home", "--fechar"}, {"home", "--scan", tmp}} {
		out.Reset()
		if code := app.Main(args); code != 2 {
			t.Fatalf("%v: código %d", args, code)
		}
		if s := out.String(); !strings.Contains(s, "não existe mais") || !strings.Contains(s, "envguard app") {
			t.Fatalf("%v: sem a sugestão: %q", args, s)
		}
	}
}

func TestT220AppAndCloseFromTerminal(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	for _, args := range [][]string{{"app", "--fechar"}, {"--fechar"}} {
		out.Reset()
		if code := app.Main(args); code != 1 || !strings.Contains(out.String(), "não está aberto nesta instalação") {
			t.Fatalf("%v: código %d, %q", args, code, out.String())
		}
	}
	out.Reset()
	if code := app.Main([]string{"--fechar", "x"}); code != 2 {
		t.Fatalf("--fechar com argumento: %d", code)
	}
}

func TestLegacyHomeCall(t *testing.T) {
	cases := []struct {
		window bool
		rest   []string
		want   bool
	}{
		{true, nil, true},
		{false, []string{"--janela"}, true},
		{false, []string{"--janela", "--seguir-atualizacao"}, true},
		{false, []string{"--seguir-atualizacao"}, true},
		{false, nil, false},
		{false, []string{"--fechar"}, false},
		{false, []string{"--scan", "/tmp"}, false},
	}
	for _, c := range cases {
		if got := legacyHomeCall(c.window, c.rest); got != c.want {
			t.Errorf("legacyHomeCall(%v, %v) = %v", c.window, c.rest, got)
		}
	}
}

// T302: a launcher made by an older installer calls `home`; from the menu it
// opens the app, and only the launcher of this installation does.
func TestT302OldLauncher(t *testing.T) {
	for file, want := range map[string]bool{
		"/home/ana/.local/share/applications/envguard.desktop":    true,
		"/home/ana/.local/share/applications/envguard-rc.desktop": false,
		"/usr/share/applications/org.gnome.Terminal.desktop":      false,
		"": false,
	} {
		if got := fromLauncher(file); got != want {
			t.Errorf("fromLauncher(%q) = %v", file, got)
		}
	}
	defer instance.SetForTest(true)()
	if !fromLauncher("/x/envguard-rc.desktop") || fromLauncher("/x/envguard.desktop") {
		t.Error("na instalação de teste vale o atalho dela")
	}
}
