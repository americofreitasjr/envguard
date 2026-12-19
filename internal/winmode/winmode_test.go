package winmode

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T120: in window mode only the home, the setup page and the notice link run.
func TestT120Allowed(t *testing.T) {
	for _, args := range [][]string{nil, {"home"}, {"home", "--fechar"}, {"home", "--janela"}, {"setup"}, {"__abrir", "envguard:http://127.0.0.1:1/a/x"}, {"__home-em", "/dar-acesso"}} {
		if !Allowed(args) {
			t.Errorf("%q recusado", args)
		}
	}
	for _, args := range [][]string{{"run", "--", "node"}, {"edit"}, {"init"}, {"version"}, {"setup", "--email", "ana@example.com"}, {"log"}, {"__icone", "ico", "x"}, {"__dar-acesso"}} {
		if Allowed(args) {
			t.Errorf("%q aceito sem terminal", args)
		}
	}
	if got := TerminalOnly(); got != "Use o envguard no terminal para este comando." {
		t.Errorf("mensagem = %q", got)
	}
}

// T120: what would go to the terminal goes to home.log, next to the audit;
// the errors of a failed command go to the message box.
func TestT120Output(t *testing.T) {
	dir := t.TempDir()
	audit := filepath.Join(dir, "estado", "audit.jsonl")
	var title, text string
	boxes := 0
	o := Open(audit)
	o.Box = func(t1, t2 string) { title, text = t1, t2; boxes++ }
	o.Now = func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) }
	fmt.Fprintln(o, "EnvGuard: home em http://127.0.0.1:47613/")
	fmt.Fprint(o, "erro: não foi possível ")
	fmt.Fprint(o, "abrir a configuração\n")
	fmt.Fprint(o, "linha sem fim")
	o.Finish(1)
	if boxes != 1 || title != "EnvGuard" || text != "não foi possível abrir a configuração" {
		t.Fatalf("caixa = %d %q %q", boxes, title, text)
	}
	b, err := os.ReadFile(filepath.Join(dir, "estado", LogName))
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	for _, want := range []string{"2026-12-19 10:00:00 EnvGuard: home em", "2026-12-19 10:00:00 erro: não foi possível abrir a configuração\n", "linha sem fim\n"} {
		if !strings.Contains(log, want) {
			t.Errorf("home.log sem %q:\n%s", want, log)
		}
	}
	if fi, _ := os.Stat(filepath.Join(dir, "estado", LogName)); fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("home.log com permissão %v", fi.Mode().Perm())
	}

	// Success: no box, even with an error line on the way.
	o = Open(audit)
	o.Box = func(string, string) { boxes++ }
	fmt.Fprintln(o, "erro: a passkey não foi cadastrada")
	o.Finish(0)
	if boxes != 1 {
		t.Fatal("caixa de mensagem num comando que deu certo")
	}

	// Failure without an error line: the box points to the log.
	o = Open(audit)
	o.Box = func(_, t2 string) { text = t2 }
	o.Finish(2)
	if !strings.Contains(text, LogName) {
		t.Fatalf("caixa sem o caminho do registro: %q", text)
	}

	// A big log starts over and keeps the previous one.
	p := filepath.Join(dir, "estado", LogName)
	if err := os.WriteFile(p, make([]byte, maxLog+1), 0o600); err != nil {
		t.Fatal(err)
	}
	o = Open(audit)
	o.Box = func(string, string) {}
	fmt.Fprintln(o, "nova")
	o.Finish(0)
	if fi, err := os.Stat(p + ".old"); err != nil || fi.Size() != maxLog+1 {
		t.Fatalf("registro anterior não guardado: %v", err)
	}
	if b, _ := os.ReadFile(p); !strings.HasSuffix(string(b), " nova\n") || len(b) > 100 {
		t.Fatalf("registro novo = %q", b)
	}
}

func TestOnAndHideConsole(t *testing.T) {
	if On() {
		t.Fatal("modo janela ligado sem Enable")
	}
	restore := SetForTest(true)
	if !On() {
		t.Fatal("SetForTest não ligou")
	}
	restore()
	if On() {
		t.Fatal("restore não desligou")
	}
}
