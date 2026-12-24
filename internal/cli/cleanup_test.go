package cli

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
)

// T285 (cli): each part of Usar também no WSL tells its step, so that the
// failure is shown in the right one.
func TestT285AnnexTellsStep(t *testing.T) {
	r := newAnnexRig(t)
	for down, want := range map[string]int{annexApply: 2, annexFinish: 3} {
		r.down = down
		w := &homepage.Window{}
		_, _ = r.win.withHomeWindow(w, "", "", func(b *App) int { _, _ = b.annexWSL("Ubuntu"); return 0 })
		if got := w.StepNow(); got != want {
			t.Errorf("falha em %s: passo %d, esperava %d", down, got, want)
		}
	}
}

// T288: without a configuration, one click removes the program and keeps the
// vault and the audit; with a configuration, even an unreadable one, nothing
// goes without the approval.
func TestT288UninstallWithoutConfig(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-80un00aa11bb22cc\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	u := newHomeUninstall(app)
	u.exe = func() (string, error) { return bin, nil }
	u.clearProfile = func() error { return nil }

	_ = os.WriteFile(app.devicePath(), []byte("ilegível"), 0o600)
	if _, err := u.setupRun(); !errors.Is(err, errSetupConfigured) || !fileExists(bin) {
		t.Fatalf("com configuração ilegível: %v", err)
	}
	_ = os.Remove(app.devicePath())
	program, kept := u.setupView()
	if !slices.Contains(program, bin) || !slices.Contains(kept, app.vaultDir()) || !slices.Contains(kept, app.auditPath()) {
		t.Fatalf("lista: sai %q, fica %q", program, kept)
	}
	left, err := u.setupRun()
	if err != nil || len(left) != 0 || fileExists(bin) {
		t.Fatalf("não removeu: %v %q", err, left)
	}
	if !fileExists(app.vaultDir()) || !fileExists(app.auditPath()) {
		t.Fatal("o cofre ou a auditoria saiu")
	}
	if b, _ := os.ReadFile(app.auditPath()); !strings.Contains(string(b), "uninstalled") {
		t.Fatal("a auditoria que ficou não diz que o programa saiu")
	}
}

// T290: the cleanup carries its list as data: no name is read as a command,
// and it has only what was given.
func TestT290CleanupList(t *testing.T) {
	bad := `C:\Users\João d'Ávila\"x" ’; Remove-Item C:\ -Recurse #\envguard.exe`
	s, err := cleanupScript(cleanup{Files: []string{bad}}, 42, 300)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, "Remove-Item") || strings.Contains(s, "João") {
		t.Fatal("o nome do arquivo entrou no comando")
	}
	m := regexp.MustCompile(`FromBase64String\('([A-Za-z0-9+/=]+)'\)`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("lista ausente")
	}
	if b, err := base64.StdEncoding.DecodeString(m[1]); err != nil || !strings.Contains(string(b), "João d'Ávila") {
		t.Fatalf("lista: %s %v", b, err)
	}
	if !strings.Contains(s, "Wait-Process -Id 42") {
		t.Fatal("não espera o EnvGuard fechar")
	}
	var c cleanup
	c.addWindow(filepath.Join("base", "navegador"))
	if !slices.Equal(c.Dirs, []string{filepath.Join("base", "navegador"), filepath.Join("base", "janela")}) || !slices.Equal(c.Empty, []string{"base"}) {
		t.Fatalf("pastas da janela: %+v", c)
	}
}

// T289 and T290 on Windows: the real script waits for the process, then
// removes the program in use, the folders of the window and the empty
// folder, with odd names, and nothing else.
func TestT289CleanupWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("limpeza só no Windows")
	}
	base := filepath.Join(t.TempDir(), "João d'Ávila ’x’ $env [1]")
	prog, conf := filepath.Join(base, "Programs", "envguard"), filepath.Join(base, "EnvGuard")
	other := filepath.Join(base, "EnvGuard RC")
	for _, d := range []string{prog, filepath.Join(conf, "janela", "EBWebView"), filepath.Join(conf, "navegador", "Default"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(conf, "janela", "EBWebView", "dados"), filepath.Join(conf, "navegador", "Default", "Prefs"), filepath.Join(other, "device.bin")} {
		_ = os.WriteFile(p, []byte("x"), 0o600)
	}
	// A program in use: a copy of ping that runs while the cleanup waits.
	ping, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"))
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(prog, "envguard.exe")
	if err := os.WriteFile(exe, ping, 0o755); err != nil {
		t.Fatal(err)
	}
	busy := exec.Command(exe, "-n", "6", "127.0.0.1")
	if err := busy.Start(); err != nil {
		t.Fatal(err)
	}
	r := &removal{}
	r.file(exe)
	if len(r.failed) != 0 || !slices.Equal(r.clean.Files, []string{exe}) {
		t.Fatalf("programa em uso: %+v", r)
	}
	r.clean.addWindow(filepath.Join(conf, "navegador"))
	r.clean.Empty = append(r.clean.Empty, prog, other)
	s, err := cleanupScript(r.clean, busy.Process.Pid, 60)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePowerShell(s))
	cmd.Dir = os.TempDir()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = busy.Wait()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("a limpeza não terminou")
	}
	if fileExists(prog) || fileExists(conf) {
		t.Fatal("sobrou o programa ou a pasta da janela")
	}
	if !fileExists(filepath.Join(other, "device.bin")) {
		t.Fatal("mexeu na outra instalação")
	}
}

// A cleanup that does not start is told as not removed.
func TestCleanupNotStarted(t *testing.T) {
	old := startCleanup
	startCleanup = func(cleanup) error { return errors.New("sem powershell") }
	defer func() { startCleanup = old }()
	r := &removal{clean: cleanup{Files: []string{"a"}, Dirs: []string{"b"}}}
	r.finish()
	if !slices.Equal(r.failed, []string{"a", "b"}) || r.clean.pending() {
		t.Fatalf("%+v", r)
	}
}
