package cli

import (
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/logpage"
	"github.com/americofreitasjr/envguard/internal/release"
)

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// reauthWindow is the configured window, capped at keystore.MaxReauthWindowSec.
func reauthWindow(cfg keystore.Config) time.Duration {
	sec := cfg.ReauthWindowSec
	if sec <= 0 {
		return 0
	}
	if sec > keystore.MaxReauthWindowSec {
		sec = keystore.MaxReauthWindowSec
	}
	return time.Duration(sec) * time.Second
}

// lastFullAuth is the time of the last release approved with login, code or
// passkey (doc 06 §21.5), read from the audit log. It trusts the log only if
// its chain verifies; a broken chain means "no previous authentication". No
// other state is kept.
func (a *App) lastFullAuth() (time.Time, bool) {
	path := a.auditPath()
	if path == "" {
		return time.Time{}, false
	}
	if _, err := audit.Verify(path); err != nil {
		return time.Time{}, false
	}
	events, err := audit.ReadAll(path)
	if err != nil {
		return time.Time{}, false
	}
	var last time.Time
	for _, ev := range events {
		if ev.Type != "approved" {
			continue
		}
		switch ev.Fields["method"] {
		case keystore.MethodOIDC, keystore.MethodTOTP, keystore.MethodPasskey:
			if ev.Time.After(last) {
				last = ev.Time
			}
		}
	}
	return last, !last.IsZero()
}

// confirmReleaser returns the click-only releaser when this device has a
// reauthentication window and the last full authentication is inside it;
// otherwise nil. Only run and edit use it: recipients and config always
// authenticate.
func (a *App) confirmReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	window := reauthWindow(cfg)
	if window == 0 {
		return nil
	}
	last, ok := a.lastFullAuth()
	if !ok {
		return nil
	}
	now := a.now()
	if last.After(now) || now.Sub(last) >= window {
		return nil
	}
	release.SetMachine(a.machineName()) // the page names this computer as the setup did
	return &release.Confirm{Config: cfg, LastAuth: last, Window: window, Out: a.stderr(), Continue: cont, OpenBrowser: a.openPage, Back: a.backFor, Now: a.Now}
}

// formatWindow describes the window for people: "a cada solicitação" for 0.
// windowSentence says what the window is, in the words of the approval
// page: "sem novo código por 5 minutos", or "novo login a cada pedido"
// (itens 4, 6 e 20 do reteste: never "reautenticar depois de a cada
// pedido"). words names the methods of this computer (release.MethodWords);
// "" (an old event of the log, when the method may have changed) says
// "nova autenticação".
func windowSentence(sec int, words string) string {
	again := "novo " + words
	if words == "" {
		again = "nova autenticação"
	}
	if sec <= 0 {
		return again + " a cada pedido"
	}
	return "sem " + again + " por " + formatWindow(sec)
}

func formatWindow(sec int) string {
	if sec <= 0 {
		return "a cada pedido"
	}
	d := time.Duration(sec) * time.Second
	switch {
	case d%time.Hour == 0:
		return logpage.Plural(int(d/time.Hour), "hora", "horas")
	case d%time.Minute == 0:
		return logpage.Plural(int(d/time.Minute), "minuto", "minutos")
	default:
		return d.String()
	}
}
