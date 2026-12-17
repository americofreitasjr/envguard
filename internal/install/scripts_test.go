package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// T87 (install.sh): inside the WSL, the end of the installer points to the
// Windows side, or says it is already there; outside the WSL it says nothing
// about Windows. Runs only the "§20" block, with fake cmd.exe and wslpath: the
// real Windows of this computer is never looked at.
func TestInstallShWSL(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(src), "# §20")
	if i < 0 {
		t.Fatal("install.sh sem o bloco §20")
	}
	block := "set -eu\nrepo=americofreitasjr/envguard\n" + string(src[i:])
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	local := filepath.Join(dir, "AppData", "Local")
	_ = os.MkdirAll(bin, 0o755)
	_ = os.MkdirAll(local, 0o755)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("cmd.exe", `printf 'C:\\Users\\ana\\AppData\\Local\r\n'`+"\n")
	write("wslpath", "echo '"+local+"'\n")
	run := func(distro string) string {
		cmd := exec.Command("sh", "-c", block)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "WSL_DISTRO_NAME=" + distro}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if out := run(""); strings.Contains(out, "Windows") {
		t.Fatalf("fora do WSL falou de Windows: %q", out)
	}
	if out := run("Ubuntu"); !strings.Contains(out, "Este é o WSL (Ubuntu)") || !strings.Contains(out, "install.ps1") {
		t.Fatalf("WSL sem a orientação do Windows: %q", out)
	}
	exe := filepath.Join(local, "Programs", "envguard", "envguard.exe")
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	_ = os.WriteFile(exe, []byte("x"), 0o644)
	if out := run("Ubuntu"); !strings.Contains(out, "já está instalado") || !strings.Contains(out, "mesmo cofre") || strings.Contains(out, "install.ps1") {
		t.Fatalf("WSL com o Windows instalado: %q", out)
	}
}

// T87 (install.ps1): the end of the Windows installer points to the WSL only
// when wsl.exe lists a distribution; the file stays ASCII (PowerShell 5.1).
func TestInstallPs1WSL(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range src {
		if c > 127 {
			t.Fatal("install.ps1 com caractere fora do ASCII")
		}
	}
	s := string(src)
	i := strings.Index(s, "# Sec. 20")
	if i < 0 || !strings.Contains(s[i:], "-l -q") || !strings.Contains(s[i:], "LASTEXITCODE -eq 0") || !strings.Contains(s[i:], "install.sh | sh") {
		t.Fatal("install.ps1 sem a orientação do WSL")
	}
}
