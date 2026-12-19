package notify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T120: the shortcut and the envguard: link call envguardw.exe when it sits
// next to envguard.exe, without cmd.exe; without it, they stay as before.
func TestT120WindowsRegistration(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "envguard.exe")
	win := filepath.Join(dir, "envguardw.exe")
	_ = os.WriteFile(cli, []byte("x"), 0o755)

	r := WindowsRegistration(cli)
	if !strings.HasSuffix(r.Target, `cmd.exe`) || !strings.Contains(r.Args, `"`+cli+`" home`) || r.Command != `"`+cli+`" __abrir "%1"` {
		t.Fatalf("sem envguardw.exe: %+v", r)
	}
	_ = os.WriteFile(win, []byte("x"), 0o755)
	for _, exe := range []string{cli, win} {
		r = WindowsRegistration(exe)
		if r.Target != win || r.Args != "home" || r.Command != `"`+win+`" __abrir "%1"` || r.Icon != filepath.Join(dir, "envguard.ico") {
			t.Fatalf("com envguardw.exe (%s): %+v", exe, r)
		}
		if s := r.Script(); strings.Contains(s, "cmd.exe") || !strings.Contains(s, "$l.TargetPath = '"+win+"'") {
			t.Fatalf("script com cmd.exe:\n%s", s)
		}
	}
}

// T120: install.ps1 downloads and checks both executables, and the
// shortcut and the link call envguardw.exe directly.
func TestT120InstallPs1WindowExe(t *testing.T) {
	b, err := os.ReadFile("../../scripts/install.ps1")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		`$wbin = "envguardw-windows-$arch.exe"`,
		`$wcmd = if ($rc) { 'envguardw-rc' } else { 'envguardw' }`,
		`foreach ($f in $files)`,
		`$lnk.TargetPath = $wtarget`,
		`$lnk.Arguments = 'home'`,
		`'"' + $linkExe + '" __abrir "%1"'`,
		`$linkExe = if ($wtarget) { $wtarget } else { $target }`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("install.ps1 sem %q", want)
		}
	}
}
