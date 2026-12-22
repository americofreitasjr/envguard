// Package winmode is the window build of EnvGuard on Windows (doc 06 §27.6):
// envguardw.exe is the same code linked as a GUI application
// (-ldflags "-H windowsgui -X main.windowMode=1"), so the Start menu shortcut
// and the link of the approval notices open no terminal.
//
// Without a terminal: only the home, the setup and the notice link run; any
// other command answers with a Windows message box. What would go to the
// terminal goes to home.log, next to the audit (the CLI never prints a
// secret value, so neither does the log), and the errors of a command that
// fails also show in a message box.
package winmode

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/americofreitasjr/envguard/internal/instance"
)

var on atomic.Bool

// Enable turns the window mode on for this process.
func Enable() { on.Store(true) }

// On reports whether this process is envguardw.exe.
func On() bool { return on.Load() }

// SetForTest switches the window mode for a test and returns the undo.
func SetForTest(v bool) (restore func()) {
	old := on.Load()
	on.Store(v)
	return func() { on.Store(old) }
}

// Allowed reports whether args can run without a terminal: the home
// (`envguard` alone or `home`, with its options), the setup page (`setup`
// alone), the link of the approval notices (`__abrir`, doc 06 §19.3) and
// the home opened on a page for the WSL setup (`__home-em`, §20.3).
func Allowed(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "app", "home", "--fechar", "__abrir", "__home-em":
		return true
	case "setup":
		return len(args) == 1
	}
	return false
}

// TerminalOnly is the message for the other commands.
func TerminalOnly() string {
	return "Use o " + instance.Command() + " no terminal para este comando."
}

// LogName is the file, next to the audit, that receives what would go to the
// terminal.
const LogName = "home.log"

// maxLog is the size above which the log starts over (the previous one is
// kept as home.log.old).
const maxLog = 1 << 20

// LogPath is home.log in the folder of the audit file.
func LogPath(auditPath string) string {
	if auditPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(auditPath), LogName)
}

// Output stands for the terminal of envguardw.exe: every line goes to
// home.log, with the time; the "erro: …" lines are also kept, and Finish shows
// them in a message box when the program ends with an error.
type Output struct {
	// Box shows a message; nil uses the Windows message box.
	Box func(title, text string)
	// Now stamps the lines; nil uses time.Now.
	Now func() time.Time

	mu      sync.Mutex
	log     io.WriteCloser
	path    string
	partial []byte
	errs    []string
}

// Open starts the output for the audit file at auditPath. Without a log
// (no folder, no permission), the lines are dropped and only the errors
// remain for the message box.
func Open(auditPath string) *Output {
	o := &Output{path: LogPath(auditPath)}
	if o.path == "" {
		return o
	}
	if err := os.MkdirAll(filepath.Dir(o.path), 0o700); err != nil {
		return o
	}
	if fi, err := os.Stat(o.path); err == nil && fi.Size() > maxLog {
		_ = os.Rename(o.path, o.path+".old")
	}
	if f, err := os.OpenFile(o.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		o.log = f
	}
	return o
}

// Path is the log file ("" without one).
func (o *Output) Path() string { return o.path }

// Write takes whole lines; a partial line waits for the rest or for Finish.
func (o *Output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.partial = append(o.partial, p...)
	for {
		i := bytes.IndexByte(o.partial, '\n')
		if i < 0 {
			break
		}
		o.line(string(o.partial[:i]))
		o.partial = o.partial[i+1:]
	}
	return len(p), nil
}

func (o *Output) line(s string) {
	s = strings.TrimRight(s, "\r")
	if strings.TrimSpace(s) == "" {
		return
	}
	if msg, ok := strings.CutPrefix(strings.TrimSpace(s), "erro:"); ok {
		o.errs = append(o.errs, strings.TrimSpace(msg))
	}
	if o.log != nil {
		now := time.Now
		if o.Now != nil {
			now = o.Now
		}
		fmt.Fprintf(o.log, "%s %s\n", now().Format("2006-01-02 15:04:05"), s)
	}
}

// Finish ends the output of a program that exits with code: the errors of a
// failed command go to a message box (the last ones, at most five).
func (o *Output) Finish(code int) {
	o.mu.Lock()
	if len(o.partial) > 0 {
		o.line(string(o.partial))
		o.partial = nil
	}
	errs := o.errs
	if o.log != nil {
		_ = o.log.Close()
		o.log = nil
	}
	o.mu.Unlock()
	if code == 0 {
		return
	}
	text := ""
	switch {
	case len(errs) > 0:
		if len(errs) > 5 {
			errs = errs[len(errs)-5:]
		}
		text = strings.Join(errs, "\n")
	case o.path != "":
		text = "O " + instance.Display() + " não concluiu. Detalhes em " + o.path
	default:
		text = "O " + instance.Display() + " não concluiu."
	}
	box := o.Box
	if box == nil {
		box = MessageBox
	}
	box(instance.Display(), text)
}

// HideConsole keeps a console program started by envguardw.exe (git,
// PowerShell) from opening a terminal window of its own. Outside the window
// mode, and outside Windows, it does nothing.
func HideConsole(cmd *exec.Cmd) {
	if On() {
		hideConsole(cmd)
	}
}
