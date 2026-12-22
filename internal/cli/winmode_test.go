package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/update"
)

// T120: envguardw.exe (App.Window) runs only the home, the setup page and the
// notice link; any other command answers with the message for the terminal,
// which the window build shows in a message box.
func TestT120WindowModeCommands(t *testing.T) {
	for _, args := range [][]string{{"run", "--", "node", "app.js"}, {"edit"}, {"version"}, {"init"}, {"setup", "--email", "ana@example.com"}} {
		var stderr, stdout bytes.Buffer
		app := &App{Stdout: &stdout, Stderr: &stderr, Window: true, HomePort: -1}
		if code := app.Main(args); code != 2 {
			t.Errorf("%q: código %d", args, code)
		}
		if got := stderr.String(); got != "erro: Use o envguard no terminal para este comando.\n" || stdout.Len() != 0 {
			t.Errorf("%q: saída %q %q", args, got, stdout.String())
		}
	}
	// The notice link is let through (and refuses a bad address by itself).
	var stderr bytes.Buffer
	app := &App{Stderr: &stderr, Window: true, HomePort: -1}
	if code := app.Main([]string{"__abrir", "https://example.com"}); code != 1 || strings.Contains(stderr.String(), "terminal") {
		t.Errorf("__abrir: código %d, %q", code, stderr.String())
	}
	// In the terminal build, the same commands run as always.
	var out bytes.Buffer
	if code := (&App{Stdout: &out, Stderr: &out}).Main([]string{"version"}); code != 0 || !strings.Contains(out.String(), "EnvGuard versão") {
		t.Errorf("version no terminal: %d %q", code, out.String())
	}
}

// T120: the update of Windows swaps envguard.exe and envguardw.exe together,
// whichever of the two runs the home; elsewhere, only the program.
func TestT120UpdateTargets(t *testing.T) {
	arch := runtime.GOARCH
	cliName, winName := "envguard-windows-"+arch+".exe", "envguardw-windows-"+arch+".exe"
	both := &update.Release{Assets: map[string]string{cliName: "u", winName: "u"}}
	only := &update.Release{Assets: map[string]string{cliName: "u"}}
	for _, exe := range []string{`C:\p\envguard.exe`, `C:\p\envguardw.exe`} {
		names, paths := updateTargets("windows", exe, strings.Contains(exe, "w.exe"), both)
		if strings.Join(names, "|") != cliName+"|"+winName || strings.Join(paths, "|") != `C:\p\envguard.exe|C:\p\envguardw.exe` {
			t.Errorf("%s: %q %q", exe, names, paths)
		}
	}
	if names, paths := updateTargets("windows", `C:\p\envguard-rc.exe`, false, both); strings.Join(paths, "|") != `C:\p\envguard-rc.exe|C:\p\envguardw-rc.exe` || len(names) != 2 {
		t.Errorf("teste: %q %q", names, paths)
	}
	if names, paths := updateTargets("windows", `C:\p\envguard.exe`, false, only); len(names) != 1 || names[0] != cliName || paths[0] != `C:\p\envguard.exe` {
		t.Errorf("release sem envguardw: %q %q", names, paths)
	}
	if names, paths := updateTargets("linux", "/home/ana/.local/bin/envguard", false, both); len(names) != 1 || names[0] != "envguard-linux-"+arch || paths[0] != "/home/ana/.local/bin/envguard" {
		t.Errorf("linux: %q %q", names, paths)
	}
}

// The update brings the window program next to envguard (doc 06 §39.2),
// not on the WSL and not when the release has none.
func TestUpdateBringsWindowProgram(t *testing.T) {
	arch := runtime.GOARCH
	win := "envguard-janela-windows-" + arch + ".exe"
	lin := "envguard-janela-linux-" + arch
	rel := &update.Release{Assets: map[string]string{win: "u", lin: "u"}}
	names, paths := withWindowProgram("windows", false, `C:\p\envguardw-rc.exe`, rel, []string{"a"}, []string{"b"})
	if strings.Join(names, "|") != "a|"+win || strings.Join(paths, "|") != `b|C:\p\envguard-rc-janela.exe` {
		t.Errorf("windows: %q %q", names, paths)
	}
	names, paths = withWindowProgram("linux", false, "/home/ana/.local/bin/envguard", rel, nil, nil)
	if strings.Join(names, "|") != lin || strings.Join(paths, "|") != "/home/ana/.local/bin/envguard-janela" {
		t.Errorf("linux: %q %q", names, paths)
	}
	if names, _ := withWindowProgram("linux", true, "/home/ana/.local/bin/envguard", rel, nil, nil); len(names) != 0 {
		t.Errorf("WSL: %q", names)
	}
	if names, _ := withWindowProgram("linux", false, "/home/ana/.local/bin/envguard", &update.Release{}, nil, nil); len(names) != 0 {
		t.Errorf("release sem a janela: %q", names)
	}
}
