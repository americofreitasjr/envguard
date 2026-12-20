package cli

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

// A home fecha com a janela (doc 06 §27.7).

const (
	// windowPoll is how often the home looks at its window.
	windowPoll = 3 * time.Second
	// windowStartWait is how long the window has to appear; a window that
	// never shows is treated like the default browser.
	windowStartWait = time.Minute
	// defaultHomeTimeout is the time of the home in the default browser,
	// as before §27.7.
	defaultHomeTimeout = 30 * time.Minute
	// trackedHomeTimeout only caps a home whose window never closes.
	trackedHomeTimeout = 12 * time.Hour
)

// homeTimeout is the time limit the page starts with: the time of today.
// A home that follows its window gets trackedHomeTimeout only once the
// window shows (windowWatch.expire), so that the time on the page is right
// when the window never shows or the page falls to the default browser.
func homeTimeout() time.Duration { return defaultHomeTimeout }

type watchEnd int

const (
	watchStopped watchEnd = iota // the home closed by itself
	watchClosed                  // the window closed
	watchTimeout                 // default browser: the time of today passed
)

// windowWatch follows the application window of the home through the
// browser profile of the window (appwindow.InUse): the home closes when no
// EnvGuard window is left. If the page went to the default browser
// (appwindow.FellBack) or the window never shows, nothing changes: the home
// closes after the time of today. Once the window showed, only its closing
// ends the home.
type windowWatch struct {
	inUse    func() bool
	fellBack func() bool
	now      func() time.Time
	// wait waits d; false when stop closed first.
	wait func(d time.Duration, stop <-chan struct{}) bool
	// expire moves the time the home closes by itself (shown on the page):
	// trackedHomeTimeout from now when the window shows, the time of today
	// again when the page goes to the default browser. inWindow says which.
	// Nil: nothing.
	expire func(t time.Time, inWindow bool)
	// assumed: the page already says it is in the window (the home apart
	// from the terminal); if the window never shows, expire puts it back.
	assumed bool

	poll, startWait, limit time.Duration
}

func newWindowWatch() windowWatch {
	return windowWatch{
		inUse:     appwindow.InUse,
		fellBack:  appwindow.FellBack,
		now:       time.Now,
		wait:      sleepOrStop,
		poll:      windowPoll,
		startWait: windowStartWait,
		limit:     defaultHomeTimeout,
	}
}

func sleepOrStop(d time.Duration, stop <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-stop:
		return false
	}
}

// run returns when the window closes (two looks in a row without it, so a
// browser restarting does not close the home), when the time of today
// passes without a window, or when stop closes.
func (w windowWatch) run(stop <-chan struct{}) watchEnd {
	start := w.now()
	seen, misses, fell := false, 0, false
	expire := func(t time.Time, inWindow bool) {
		if w.expire != nil {
			w.expire(t, inWindow)
		}
	}
	for {
		if !w.wait(w.poll, stop) {
			return watchStopped
		}
		elapsed := w.now().Sub(start)
		// Once the window showed, the home stays with it until it closes:
		// FellBack only tells about the last page opened (an approval, say,
		// after "Usar o navegador padrão"), not about this one (achado 90
		// da bateria de QA).
		if !seen && (w.fellBack() || elapsed >= w.startWait) {
			if !fell && w.assumed {
				expire(start.Add(w.limit), false)
			}
			fell = true
			if elapsed >= w.limit {
				return watchTimeout
			}
			continue
		}
		if w.inUse() {
			if !seen {
				expire(w.now().Add(trackedHomeTimeout), true)
			}
			seen, misses = true, 0
			continue
		}
		if seen {
			if misses++; misses >= 2 {
				return watchClosed
			}
		}
	}
}

// findAppWindow is appwindow.Find, replaced in tests.
var findAppWindow = appwindow.Find

// tracksWindow tells whether the home will open in the application window:
// the window is the choice in Configuração and a compatible browser exists.
// Tests (OpenBrowser or HomePort -1) never follow a window.
func (a *App) tracksWindow() bool {
	if a.OpenBrowser != nil || a.HomePort < 0 {
		return false
	}
	if dev := a.loadDeviceQuiet(); dev != nil && dev.Config.DefaultBrowser {
		return false
	}
	_, ok := findAppWindow()
	return ok
}

// givesTerminalBack tells whether `envguard` and `envguard home` run the home
// apart and give the terminal back: on WSL, Linux and macOS, with the
// application window (doc 06 §27.7). On Windows, envguardw.exe opens the home
// without a terminal (§27.6), and envguard.exe home in a terminal stays as it
// was, closing with the window.
func (a *App) givesTerminalBack() bool {
	return givesTerminalBackOn(runtime.GOOS, a.Window) && a.tracksWindow()
}

func givesTerminalBackOn(goos string, window bool) bool {
	return goos != "windows" && !window
}

// spawnHome starts the home apart from the terminal; replaced in tests.
var spawnHome = spawnDetached

// spawnDetached starts exe args in a session of its own, with no terminal
// (input and output go nowhere; the home writes to home.log). A home that
// fails at once is reported.
func spawnDetached(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	appwindow.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err // nil: it found the home already open and asked it to open again
	case <-time.After(1500 * time.Millisecond):
		return nil
	}
}

// startDetachedHome is `envguard` (or `envguard home`) on WSL, Linux and macOS
// with the application window: the home runs as `home --janela`, apart from
// the terminal, and closes with the window.
func (a *App) startDetachedHome(scan []string, startPath string) int {
	inst := install.Current()
	if port := a.homePort(); port > 0 {
		switch ok, err := homepage.OpenExisting(port, startPath, inst.ID); {
		case err != nil:
			fmt.Fprintln(a.stderr(), "EnvGuard: "+err.Error()+".")
			return 0
		case ok:
			fmt.Fprintln(a.stderr(), "EnvGuard: a home já estava aberta; abri de novo na janela do EnvGuard.")
			return 0
		}
	}
	exe, err := currentExecutable()
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro: não foi possível achar o executável: %v\n", err)
		return 1
	}
	args := []string{"home", "--janela"}
	if startPath != "" {
		args = append(args, "--inicio", startPath)
	}
	for _, d := range scan {
		if abs, err := filepath.Abs(d); err == nil {
			d = abs
		}
		args = append(args, "--scan", d)
	}
	log := winmode.LogPath(a.auditPath())
	if err := spawnHome(exe, args); err != nil {
		fmt.Fprintf(a.stderr(), "erro: a home não abriu (%v). Detalhes em %s\n", err, log)
		return 1
	}
	fmt.Fprintf(a.stderr(), "EnvGuard: a home de %s abriu na janela do EnvGuard (registro em %s).\n", a.machineName(), log)
	fmt.Fprintln(a.stderr(), "Feche a janela do EnvGuard para encerrar. Para fechar por aqui: "+instance.Command()+" home --fechar")
	return 0
}

// closeOpenHome is `envguard home --fechar` (doc 06 §27.8): it asks the home of
// this installation to close; the home waits for the vault sending in
// progress, as when its window closes.
func (a *App) closeOpenHome() int {
	port := instance.ControlPort(a.homePort())
	if instance.AskClose(port, install.Current().ID, a.controlFile(port)) {
		fmt.Fprintln(a.stderr(), "EnvGuard: a home vai fechar. Se estiver enviando o cofre, fecha assim que terminar.")
		return 0
	}
	fmt.Fprintln(a.stderr(), "EnvGuard: não há home aberta nesta instalação.")
	return 1
}
