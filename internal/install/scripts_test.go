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
	// The prelude is what the top of install.sh sets for each installation
	// (doc 06 §23): the main one, pinned or not, and the test one.
	kinds := map[string]string{
		"principal": "cmd=envguard; nome=EnvGuard; instalador=install; version=latest; base=https://github.com/x/releases/latest/download\n",
		"fixada":    "cmd=envguard; nome=EnvGuard; instalador=install; version=v0.5.0; base=https://github.com/x/releases/download/v0.5.0\n",
		"teste":     "cmd=envguard-rc; nome='EnvGuard RC'; instalador=install-rc; version=v0.5.0-rc.3; base=https://github.com/x/releases/download/v0.5.0-rc.3\n",
	}
	run := func(kind, distro string) string {
		block := "set -eu\nrepo=americofreitasjr/envguard\n" + kinds[kind] + string(src[i:])
		cmd := exec.Command("sh", "-c", block)
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "WSL_DISTRO_NAME=" + distro}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if out := run("principal", ""); strings.Contains(out, "Windows") {
		t.Fatalf("fora do WSL falou de Windows: %q", out)
	}
	if out := run("principal", "Ubuntu"); !strings.Contains(out, "Este é o WSL (Ubuntu)") || !strings.Contains(out, "irm https://github.com/x/releases/latest/download/install.ps1 | iex") {
		t.Fatalf("WSL sem a orientação do Windows: %q", out)
	}
	if out := run("fixada", "Ubuntu"); !strings.Contains(out, "$env:ENVGUARD_VERSION='v0.5.0'; irm https://github.com/x/releases/download/v0.5.0/install.ps1 | iex") {
		t.Fatalf("versão fixada sem a mesma versão na dica: %q", out)
	}
	if out := run("teste", "Ubuntu"); !strings.Contains(out, "irm https://github.com/x/releases/download/v0.5.0-rc.3/install-rc.ps1 | iex") || strings.Contains(out, "ENVGUARD_VERSION") {
		t.Fatalf("instalação de teste sem o instalador de teste na dica: %q", out)
	}
	exe := filepath.Join(local, "Programs", "envguard", "envguard.exe")
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	_ = os.WriteFile(exe, []byte("x"), 0o644)
	if out := run("principal", "Ubuntu"); !strings.Contains(out, "já está instalado") || !strings.Contains(out, "mesmo cofre") || strings.Contains(out, "install.ps1") {
		t.Fatalf("WSL com o Windows instalado: %q", out)
	}
	// The main Windows installation does not count for the test one.
	if out := run("teste", "Ubuntu"); strings.Contains(out, "já está instalado") || !strings.Contains(out, "install-rc.ps1") {
		t.Fatalf("a instalação de teste viu a principal do Windows: %q", out)
	}
	rc := filepath.Join(local, "Programs", "envguard-rc", "envguard-rc.exe")
	_ = os.MkdirAll(filepath.Dir(rc), 0o755)
	_ = os.WriteFile(rc, []byte("x"), 0o644)
	if out := run("teste", "Ubuntu"); !strings.Contains(out, "EnvGuard RC do Windows já está instalado") || !strings.Contains(out, "envguard-rc (oferece") {
		t.Fatalf("WSL de teste com o Windows de teste instalado: %q", out)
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
	if i < 0 || !strings.Contains(s[i:], "-l -q") || !strings.Contains(s[i:], "LASTEXITCODE -eq 0") || !strings.Contains(s[i:], "$instalador.sh | sh") {
		t.Fatal("install.ps1 sem a orientação do WSL")
	}
}
