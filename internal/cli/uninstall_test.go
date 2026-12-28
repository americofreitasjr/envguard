package cli

import (
	"errors"
	"github.com/americofreitasjr/envguard/internal/vault"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
)

// Desinstalar (doc 06 §11): "só o programa" keeps the key, the vault and the
// audit; "tudo" removes them; both need the approval, and a denied one removes
// nothing. The hook is removed only when it is EnvGuard's.
func TestUninstallFromHome(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-80un00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	_ = os.WriteFile(oldExecutable(bin), []byte("anterior"), 0o755)

	// T79: the window's profile goes with "tudo" and stays with "só o programa".
	prof, err := appwindow.ProfileDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prof, "Default"), 0o700); err != nil {
		t.Fatal(err)
	}

	u := newHomeUninstall(app)
	u.exe = func() (string, error) { return bin, nil }
	v := u.view([]string{tmp})
	if len(v.Program) != 2 || len(v.Data) < 4 || v.Data[len(v.Data)-1] != prof {
		t.Fatalf("listas inesperadas: %+v", v)
	}
	found := false
	for _, c := range v.Projects {
		found = found || (c.Dir == tmp && c.Hook)
	}
	if !found {
		t.Fatalf("projeto com hook ausente: %+v", v.Projects)
	}
	hook := hookPathFor(tmp)
	if b, _ := os.ReadFile(hook); !strings.Contains(string(b), "command -v envguard") {
		t.Fatal("hook não tolera a falta do envguard")
	}

	app.Releaser = countingReleaser(new(int), errors.New("negado"))
	u.run(nil, false, false, false)
	if !fileExists(bin) || u.finished() != "" {
		t.Fatal("aprovação negada, mas removeu")
	}
	approveAll(app)
	u.run(nil, false, false, false)
	if fileExists(bin) || fileExists(oldExecutable(bin)) || !fileExists(app.devicePath()) || !fileExists(app.vaultDir()) || !fileExists(prof) {
		t.Fatal("só o programa: removeu demais ou de menos")
	}
	if !strings.Contains(u.finished(), "reinstalar continua") {
		t.Fatalf("mensagem final: %q", u.finished())
	}

	// A foreign hook stays; EnvGuard's goes.
	if err := u.removeHook(tmp); err != nil || fileExists(hook) {
		t.Fatalf("hook do EnvGuard não removido: %v", err)
	}
	_ = os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	if err := u.removeHook(tmp); err == nil || !fileExists(hook) {
		t.Fatal("removeu hook de outra ferramenta")
	}

	// T98: Desinstalar → tudo also removes padroes.json.
	if err := (vault.Defaults{tmp: ".env.enc"}).Save(app.defaultsPath()); err != nil {
		t.Fatalf("padrão não gravado: %v", err)
	}
	u2 := newHomeUninstall(app)
	u2.exe = func() (string, error) { return bin, nil }
	u2.run(nil, true, false, true)
	for _, p := range []string{app.devicePath(), app.vaultDir(), app.auditPath(), prof, app.defaultsPath()} {
		if fileExists(p) {
			t.Fatalf("tudo: %s ficou", p)
		}
	}
}

// Without envguard on the PATH, the hook warns and the commit goes on.
func TestHookToleratesMissingEnvguard(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil || runtime.GOOS == "windows" {
		t.Skip("sem sh (no Windows o hook roda no sh do Git; o script é o mesmo)")
	}
	dir := t.TempDir()
	hook := filepath.Join(dir, "pre-commit")
	_ = os.WriteFile(hook, []byte(hookScript), 0o755)
	cmd := exec.Command("sh", hook)
	cmd.Env = []string{"PATH=" + dir}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "envguard não encontrado") {
		t.Fatalf("hook: %v %s", err, out)
	}
}

// T120: Desinstalar removes both executables of Windows, envguard.exe and
// envguardw.exe, whichever of the two is running the home.
func TestUninstallRemovesBothExecutables(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-80un00aa11bb22cc\n")
	approveAll(app)
	dir := t.TempDir()
	cliExe := filepath.Join(dir, "envguard.exe")
	winExe := filepath.Join(dir, "envguardw.exe")
	for _, p := range []string{cliExe, winExe, oldExecutable(cliExe), oldExecutable(winExe)} {
		_ = os.WriteFile(p, []byte("binario"), 0o755)
	}
	other := filepath.Join(dir, "outro.exe")
	_ = os.WriteFile(other, []byte("x"), 0o755)
	u := newHomeUninstall(app)
	u.exe = func() (string, error) { return winExe, nil }
	v := u.view([]string{tmp})
	want := []string{cliExe, oldExecutable(cliExe), winExe, oldExecutable(winExe)}
	if len(v.Program) < 4 || strings.Join(v.Program[:4], "|") != strings.Join(want, "|") {
		t.Fatalf("programa listado: %q", v.Program)
	}
	u.run(nil, false, false, false)
	for _, p := range want {
		if fileExists(p) {
			t.Fatalf("%s ficou", p)
		}
	}
	if !fileExists(other) {
		t.Fatal("removeu outro programa da pasta")
	}
	// Without envguardw.exe (an older installation), only envguard.exe.
	if got := programFiles(cliExe); len(got) != 1 || got[0] != cliExe {
		t.Fatalf("programFiles = %q", got)
	}
}

// The uninstall also removes the window program next to envguard (doc 06
// §39.2), and only it.
func TestUninstallRemovesWindowProgram(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "envguard")
	win := filepath.Join(dir, "envguard-janela")
	rc := filepath.Join(dir, "envguard-rc-janela")
	for _, p := range []string{exe, win, rc} {
		if err := os.WriteFile(p, nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := programFiles(exe); strings.Join(got, "|") != exe+"|"+win {
		t.Fatalf("programFiles = %q", got)
	}
	if got := programFiles(filepath.Join(dir, "envguard-rc")); len(got) != 2 || got[1] != rc {
		t.Fatalf("RC: %q", got)
	}
}
