package install

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// The test installation (doc 06 §23) has its own ports and its own
// envguard-rc.exe; the main one keeps 47613/47614 and envguard.exe.
func TestTestInstallationPortsAndExe(t *testing.T) {
	restore := instance.SetForTest(true)
	defer restore()
	if p := (Info{ID: "windows"}).HomePort(); p != 47615 {
		t.Errorf("porta do Windows de teste: %d", p)
	}
	if p := (Info{ID: "wsl:Ubuntu", WSL: true}).HomePort(); p != 47616 {
		t.Errorf("porta do WSL de teste: %d", p)
	}
	if g := WindowsExeGlob(); g != "/mnt/c/Users/*/AppData/Local/Programs/envguard-rc/envguard-rc.exe" {
		t.Errorf("glob de teste: %q", g)
	}
	restore()
	if g := WindowsExeGlob(); g != "/mnt/c/Users/*/AppData/Local/Programs/envguard/envguard.exe" {
		t.Errorf("glob principal: %q", g)
	}
	if PortWindows == PortWSL || PortWindows != 47613 || PortWSL != 47614 {
		t.Errorf("portas fixas mudaram: %d %d", PortWindows, PortWSL)
	}
}

// Each side of the computer answers on its own port: two installations of
// the same computer never share a home.
func TestSidesNeverSharePort(t *testing.T) {
	noFile := func(string) ([]byte, error) { return nil, errors.New("não existe") }
	win := detect("windows", func(string) string { return "" }, noFile, "PC")
	wsl := detect("linux", func(k string) string { return map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}[k] }, noFile, "PC")
	if win.HomePort() == wsl.HomePort() || win.ID == wsl.ID || win.Name() == wsl.Name() {
		t.Errorf("Windows %+v e WSL %+v se confundem", win, wsl)
	}
}

// An unknown system keeps its name; a Linux whose /proc/version cannot be
// read is a plain Linux; "Microsoft" is found in any case.
func TestDetectEdges(t *testing.T) {
	noFile := func(string) ([]byte, error) { return nil, errors.New("não existe") }
	none := func(string) string { return "" }
	if i := detect("freebsd", none, noFile, ""); i.ID != "freebsd" || i.Side != "freebsd" || i.WSL || i.Name() != "freebsd" {
		t.Errorf("freebsd: %+v", i)
	}
	if i := detect("linux", none, noFile, "srv"); i.ID != "linux" || i.WSL {
		t.Errorf("linux sem /proc/version: %+v", i)
	}
	upper := func(string) ([]byte, error) { return []byte("Linux version 5.15 MICROSOFT-standard"), nil }
	if i := detect("linux", none, upper, "PC"); !i.WSL || i.Side != "WSL" || i.ID != "wsl:" {
		t.Errorf("Microsoft em maiúsculas: %+v", i)
	}
	// /proc/version is read only when WSL_DISTRO_NAME is missing.
	read := false
	spy := func(string) ([]byte, error) { read = true; return nil, errors.New("x") }
	if i := detect("linux", func(k string) string { return map[string]string{"WSL_DISTRO_NAME": "Debian"}[k] }, spy, "PC"); i.Side != "WSL (Debian)" || read {
		t.Errorf("com WSL_DISTRO_NAME: %+v leu=%v", i, read)
	}
	if i := detect("windows", none, noFile, "PC"); i.WSL {
		t.Error("Windows marcado como WSL")
	}
}

// Current is detect with this system's values.
func TestCurrentMatchesSystem(t *testing.T) {
	c := Current()
	host, _ := os.Hostname()
	if c.Host != host {
		t.Errorf("Host = %q, quer %q", c.Host, host)
	}
	if want := detect(runtime.GOOS, os.Getenv, os.ReadFile, host); c != want {
		t.Errorf("Current = %+v, detect = %+v", c, want)
	}
	if !strings.Contains(c.Name(), c.Side) {
		t.Errorf("nome %q sem o lado %q", c.Name(), c.Side)
	}
}

// Only the WSL looks for the other side, and only by the Windows exe.
func TestOtherSideOnlyFromWSL(t *testing.T) {
	for _, i := range []Info{{ID: "linux"}, {ID: "darwin"}, {ID: "windows"}} {
		if i.OtherSide() {
			t.Errorf("%s procurou o outro lado", i.ID)
		}
	}
	if got, want := (Info{ID: "wsl:x", WSL: true}).OtherSide(), WindowsExe() != ""; got != want {
		t.Errorf("WSL: OtherSide %v, WindowsExe %v", got, want)
	}
	if exe := WindowsExe(); exe != "" && !strings.HasSuffix(exe, "/"+instance.Command()+".exe") {
		t.Errorf("WindowsExe = %q", exe)
	}
}

// WindowsExe takes only a regular file: a folder with the name of the
// program, or nothing, is no installation. (Tested apart from /mnt/c, so
// the result does not depend on the computer that runs the tests.)
func TestFirstFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "envguard.exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	glob := filepath.Join(dir, "*", "envguard.exe")
	if got := firstFile(glob); got != "" {
		t.Fatalf("pasta com o nome do programa: %q", got)
	}
	exe := filepath.Join(dir, "b", "envguard.exe")
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := firstFile(glob); got != exe {
		t.Fatalf("arquivo: %q", got)
	}
	if firstFile(filepath.Join(dir, "nada", "*.exe")) != "" {
		t.Fatal("sem nada, vazio")
	}
}
