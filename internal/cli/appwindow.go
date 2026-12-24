package cli

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// Janela de aplicativo (doc 06 §18): every page the EnvGuard opens goes
// through openPage.

// openPage opens url in the EnvGuard window, or in the default browser when
// the user chose it in Configuração → Janela. App.OpenBrowser replaces it.
func (a *App) openPage(url string) error { return a.openPageStay(url, 0) }

// openAppPage opens the window of the app (setup and home): it stays open
// while the fixed port of the installation answers, whatever server its page
// is on (doc 06 §39.2).
func (a *App) openAppPage(url string) error { return a.openPageStay(url, a.homePort()) }

func (a *App) openPageStay(url string, stay int) error {
	// An action started on the home: its approval goes to the home's window
	// (doc 06 §27.3), unless the home stopped waiting for it.
	if a.lend != nil && a.lend.win.Open(url) {
		return nil
	}
	if a.OpenBrowser != nil {
		return a.OpenBrowser(url)
	}
	o := appwindow.Options{Warn: a.stderr(), Stay: stay}
	if dev := a.loadDeviceQuiet(); dev != nil {
		o.DefaultBrowser = dev.Config.DefaultBrowser
	}
	return appwindow.Open(url, o)
}

// homeAppWindow is the Janela section of Configuração.
type homeAppWindow struct {
	a        *App
	mu       sync.Mutex
	clearing bool
	stop     <-chan struct{}
}

func (w *homeAppWindow) view() homepage.AppWindowView {
	v := homepage.AppWindowView{App: true}
	if appwindow.FellBack() {
		v.Notice = appwindow.FallbackNotice
	}
	if dev := w.a.loadDeviceQuiet(); dev != nil {
		v.Configured = true
		v.App = !dev.Config.DefaultBrowser
	}
	// The window program needs no name (doc 06 §39.2); a browser does.
	if b, ok := appwindow.Find(); ok && b.Name != appwindow.WindowName {
		v.Browser = b.Name
	}
	if p, err := appwindow.ProfileDir(); err == nil {
		v.Profile = p
	}
	w.mu.Lock()
	v.Clearing = w.clearing
	w.mu.Unlock()
	return v
}

// set changes where the pages open. It does not change who can release the
// secrets, so it needs no approval; it goes to the audit as config.
func (w *homeAppWindow) set(app bool) error {
	a := w.a
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	before := !dev.Config.DefaultBrowser
	if before == app {
		return nil
	}
	dev.Config.DefaultBrowser = !app
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return fmt.Errorf("não foi possível gravar a configuração: %w", err)
	}
	if err := audit.Open(a.auditPath()).Append("config", "", map[string]any{"app_window": app, "previous_app_window": before}); err != nil {
		fmt.Fprintf(a.stderr(), "aviso: auditoria: %v\n", err)
	}
	return nil
}

// clear deletes the window's profile. With an EnvGuard window open (this home
// itself, usually), it waits until they close, while the home is running.
func (w *homeAppWindow) clear() (string, error) {
	err := appwindow.Clear()
	if err == nil {
		w.cleared()
		return "A janela foi limpa. Na próxima vez, ela abre sem conta Google e no tamanho inicial.", nil
	}
	if !errors.Is(err, appwindow.ErrInUse) {
		return "", err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.clearing {
		w.clearing = true
		go w.waitAndClear()
	}
	return "A janela está aberta. Feche todas as janelas do EnvGuard (esta também): a limpeza acontece assim que elas fecharem. Depois, abra o EnvGuard de novo.", nil
}

func (w *homeAppWindow) waitAndClear() {
	defer func() {
		w.mu.Lock()
		w.clearing = false
		w.mu.Unlock()
	}()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-tick.C:
		}
		err := appwindow.Clear()
		if errors.Is(err, appwindow.ErrInUse) {
			continue
		}
		if err != nil {
			fmt.Fprintf(w.a.stderr(), "EnvGuard: a janela não foi limpa: %v\n", err)
			return
		}
		w.cleared()
		fmt.Fprintln(w.a.stderr(), "EnvGuard: a janela foi limpa.")
		return
	}
}

func (w *homeAppWindow) cleared() {
	_ = audit.Open(w.a.auditPath()).Append("config", "", map[string]any{"app_window_cleared": true})
}
