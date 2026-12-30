package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/americofreitasjr/envguard/internal/homepage"
)

// Aprovação na mesma janela (doc 06 §27.3): Editar, Exportar and the Cofre
// actions that ask for approval run in the home's process with the home's
// window lent to them. Their approval page goes to that window (openPage)
// and, after the decision, back to the home (backFor); the editor and the
// export page that follow go back too (handed). The home never approves: the
// page is the one the action serves, with its nonce and its click.
//
// Requests from the terminal have no loan: their page opens in its own
// window, which closes itself (§19).

// homeLend is the home's window lent to one action.
type homeLend struct {
	win    *homepage.Window
	mu     sync.Mutex
	denied string // the reason, once the approval was denied
	// result is the home's sentence for the action, when it differs from
	// the terminal's line (doc 06 §31.3: the edit saved).
	result string
}

// setResult records the home's sentence of the action. Nil-safe: from the
// terminal there is no home.
func (l *homeLend) setResult(msg string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.result = msg
	l.mu.Unlock()
}

// step tells the home which step of an approved operation is being done (doc
// 06 §47). Nil-safe.
func (l *homeLend) step(n int) {
	if l == nil {
		return
	}
	l.win.Step(n)
}

// mark tells the home how a step ended, when others follow it. Nil-safe.
func (l *homeLend) mark(n int, state, text string) {
	if l == nil {
		return
	}
	l.win.Mark(n, state, text)
}

// noteDenied records a denied approval, for the home's result. Nil-safe.
func (l *homeLend) noteDenied(reason string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.denied = reason
	l.mu.Unlock()
}

// deniedText is the home's result for a denied approval: "Negado." when the
// person clicked Negar, "Negado: <motivo>." otherwise; "" when not denied.
func (l *homeLend) deniedText() string {
	l.mu.Lock()
	r := l.denied
	l.mu.Unlock()
	switch r {
	case "":
		return ""
	case "negado pelo usuário", "negado":
		return "Negado."
	}
	return "Negado: " + strings.TrimSuffix(r, ".") + "."
}

// handed is the home's address when the approval went to the home's window
// (the editor and the export page then go back there). Nil-safe.
func (l *homeLend) handed() string {
	if l == nil {
		return ""
	}
	return l.win.Handed()
}

// setDeadline tells the home when the editor closes (doc 06 §29.8). Nil-safe:
// an edit from the terminal has no home to tell.
func (l *homeLend) setDeadline(t time.Time) {
	if l == nil {
		return
	}
	l.win.SetDeadline(t)
}

// baseCtx is the context of a request: it ends when the person cancels, on
// the home, the operation that lent its window ("Cancelar essa operação"),
// so the approval, the editor or the export page close with it. Requests
// from the terminal never end that way.
func (a *App) baseCtx() context.Context {
	if a.lend == nil {
		return context.Background()
	}
	return a.lend.win.Context()
}

// backFor is release.*.Back: the home's address for the approval page at
// approvalURL, when it went to the home's window; "" otherwise.
func (a *App) backFor(approvalURL string) string {
	if a.lend == nil {
		return ""
	}
	return a.lend.win.Back(approvalURL)
}

// withHomeWindow runs fn on a copy of the App whose approval page goes to the
// home's window w, and turns its end into the home's result: "Negado." when
// the approval was denied; ok (or, without ok, the last line fn wrote to the
// output) when fn returned 0; otherwise the last error it printed (failed
// when none). What fn writes still goes where it went before.
func (a *App) withHomeWindow(w *homepage.Window, ok, failed string, fn func(b *App) int) (string, error) {
	var out, errs bytes.Buffer
	l := &homeLend{win: w}
	b := *a
	b.lend = l
	b.Stdout = io.MultiWriter(a.stdout(), &out)
	b.Stderr = io.MultiWriter(a.stderr(), &errs)
	code := fn(&b)
	if r := l.deniedText(); r != "" {
		return r, nil
	}
	if code != 0 {
		return "", errors.New(lastError(errs.String(), failed))
	}
	if ok == "" {
		l.mu.Lock()
		ok = l.result
		l.mu.Unlock()
	}
	if ok == "" {
		ok = lastLine(out.String())
	}
	return ok, nil
}

// lastLine is the last line of out that is not empty.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// withPeriod ends msg with a period, without touching its first letter.
func withPeriod(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg != "" && !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}

// sentence starts msg with a capital letter and ends it with a period.
func sentence(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(r)) + msg[n:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}
