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

// T164 (install.sh, doc 06 §30.2): sem a pasta no PATH e com terminal, "s"
// acrescenta uma linha com a pasta e a marca da instalação, uma vez só; sem
// terminal, sem resposta (prazo) ou com ENVGUARD_NO_MODIFY_PATH=1, nada muda
// e o aviso fica; o próximo passo mostra o caminho completo. Roda só o bloco
// "seção 30.2", com uma resposta num arquivo no lugar do /dev/tty.
func TestT164InstallShPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(src), "# ---- seção 30.2")
	j := strings.Index(string(src), "# ---- fim da seção 30.2 ----")
	if i < 0 || j < i {
		t.Fatal("install.sh sem o bloco da seção 30.2")
	}
	block := string(src[i:j])
	type opts struct {
		answer string // "" = no terminal
		fifo   bool   // a terminal that never answers
		shell  string
		dir    string
		nome   string
		noPath bool
		inPath bool
	}
	runIn := func(home string, o opts) string {
		t.Helper()
		if o.dir == "" {
			o.dir = filepath.Join(home, ".local", "bin")
		}
		if o.nome == "" {
			o.nome = "EnvGuard"
		}
		pre := "set -eu\ncmd=envguard\nnome='" + o.nome + "'\ndir='" + o.dir + "'\n_eg_wait=1\n"
		switch {
		case o.fifo:
			f := filepath.Join(t.TempDir(), "tty")
			if err := exec.Command("mkfifo", f).Run(); err != nil {
				t.Skip("mkfifo")
			}
			pre += "_eg_ask=1\n_eg_tty='" + f + "'\n"
		case o.answer != "":
			f := filepath.Join(t.TempDir(), "tty")
			_ = os.WriteFile(f, []byte(o.answer+"\n"), 0o600)
			pre += "_eg_ask=1\n_eg_tty='" + f + "'\n"
		}
		cmd := exec.Command("sh", "-c", pre+block+"\necho \"RUN=$run\"\n")
		path := "/usr/bin:/bin"
		if o.inPath {
			path = o.dir + ":" + path
		}
		cmd.Env = []string{"PATH=" + path, "HOME=" + home, "SHELL=/bin/" + o.shell}
		if o.noPath {
			cmd.Env = append(cmd.Env, "ENVGUARD_NO_MODIFY_PATH=1")
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }

	home := t.TempDir()
	line := `export PATH="` + filepath.Join(home, ".local", "bin") + `:$PATH" # EnvGuard`
	out := runIn(home, opts{answer: "s", shell: "bash"})
	if !strings.Contains(out, "Acrescentar ~/.local/bin ao PATH no ~/.bashrc? [s/N]") || !strings.Contains(out, "Abra um novo terminal") || !strings.Contains(out, "RUN=~/.local/bin/envguard") {
		t.Fatalf("com s: %q", out)
	}
	if got := read(filepath.Join(home, ".bashrc")); strings.Count(got, line) != 1 {
		t.Fatalf(".bashrc: %q", got)
	}
	// Twice: the line is there already; no question, no second line.
	out = runIn(home, opts{answer: "s", shell: "bash"})
	if strings.Contains(out, "[s/N]") || strings.Count(read(filepath.Join(home, ".bashrc")), line) != 1 {
		t.Fatalf("segunda vez: %q", out)
	}
	// In the PATH: nothing, and the short command.
	if out := runIn(home, opts{answer: "s", shell: "bash", inPath: true}); strings.Contains(out, "[s/N]") || !strings.Contains(out, "RUN=envguard\n") {
		t.Fatalf("já no PATH: %q", out)
	}

	// zsh, ENVGUARD_INSTALL_DIR and the test installation's mark.
	home = t.TempDir()
	custom := filepath.Join(t.TempDir(), "bin")
	out = runIn(home, opts{answer: "s", shell: "zsh", dir: custom, nome: "EnvGuard RC"})
	if !strings.Contains(out, "ao PATH no ~/.zshrc? [s/N]") || !strings.Contains(out, "RUN="+custom+"/envguard") {
		t.Fatalf("zsh: %q", out)
	}
	if got := read(filepath.Join(home, ".zshrc")); !strings.Contains(got, `export PATH="`+custom+`:$PATH" # EnvGuard RC`) {
		t.Fatalf(".zshrc: %q", got)
	}

	for name, o := range map[string]opts{
		"sem terminal":            {shell: "bash"},
		"n":                       {answer: "n", shell: "bash"},
		"vazio":                   {answer: " ", shell: "bash"},
		"sem resposta":            {fifo: true, shell: "bash"},
		"ENVGUARD_NO_MODIFY_PATH": {answer: "s", shell: "bash", noPath: true},
	} {
		home := t.TempDir()
		out := runIn(home, o)
		if _, err := os.Stat(filepath.Join(home, ".bashrc")); err == nil {
			t.Fatalf("%s: mexeu no .bashrc: %q", name, out)
		}
		if !strings.Contains(out, "não está no PATH") || !strings.Contains(out, "RUN=~/.local/bin/envguard") {
			t.Fatalf("%s: %q", name, out)
		}
		if (name == "sem terminal" || name == "ENVGUARD_NO_MODIFY_PATH") && strings.Contains(out, "[s/N]") {
			t.Fatalf("%s: perguntou: %q", name, out)
		}
	}
}

// install.ps1 replaces a program that is running (the EnvGuard window open
// during the install of the rc.17): it renames the old one instead of
// overwriting it, which Windows refuses.
func TestInstallPs1ReplacesRunningProgram(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	if strings.Contains(s, "Move-Item -Force (Join-Path $tmp") || strings.Count(s, "Install-Bin (Join-Path $tmp") != 3 || !strings.Contains(s, "'.old.exe'") {
		t.Fatal("install.ps1 deveria instalar cada programa pelo Install-Bin, que renomeia o que está em uso")
	}
}
