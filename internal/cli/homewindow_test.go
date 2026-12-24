package cli

import (
	mrand "math/rand/v2"
	"net"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/instance"
)

// fakeWatch drives windowWatch with a clock that moves one poll per look.
type fakeWatch struct {
	t      time.Time
	window []bool // what InUse answers on each look; the last one repeats
	looks  int
	fell   bool
}

func (f *fakeWatch) watch() windowWatch {
	return windowWatch{
		inUse: func() bool {
			i := f.looks
			if i >= len(f.window) {
				i = len(f.window) - 1
			}
			f.looks++
			return f.window[i]
		},
		fellBack: func() bool { return f.fell },
		now:      func() time.Time { return f.t },
		wait: func(d time.Duration, stop <-chan struct{}) bool {
			select {
			case <-stop:
				return false
			default:
			}
			f.t = f.t.Add(d)
			return true
		},
		poll: windowPoll, startWait: windowStartWait, limit: defaultHomeTimeout,
	}
}

// T121: the home in the application window closes when the window closes;
// in the default browser it stays for the time of today.
func TestT121WindowWatch(t *testing.T) {
	start := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)

	// The window takes two looks to show, stays a while, then closes.
	f := &fakeWatch{t: start, window: []bool{false, false, true, true, true, false, false}}
	if got := f.watch().run(nil); got != watchClosed {
		t.Fatalf("janela fechada: %v", got)
	}
	if f.looks != 7 {
		t.Fatalf("fechou depois de %d olhadas", f.looks)
	}

	// A browser restarting (one look without the window) does not close it.
	f = &fakeWatch{t: start, window: []bool{true, false, true, true, false, false}}
	if got := f.watch().run(nil); got != watchClosed || f.looks != 6 {
		t.Fatalf("reinício do navegador: %v após %d", got, f.looks)
	}

	// Default browser: the time of today, 30 minutes.
	f = &fakeWatch{t: start, window: []bool{false}, fell: true}
	if got := f.watch().run(nil); got != watchTimeout || f.t.Sub(start) != defaultHomeTimeout {
		t.Fatalf("navegador padrão: %v após %v", got, f.t.Sub(start))
	}

	// A window that never shows is treated like the default browser.
	f = &fakeWatch{t: start, window: []bool{false}}
	if got := f.watch().run(nil); got != watchTimeout || f.t.Sub(start) != defaultHomeTimeout {
		t.Fatalf("janela que não abriu: %v após %v", got, f.t.Sub(start))
	}

	// The home closing by itself ends the watch.
	stop := make(chan struct{})
	close(stop)
	f = &fakeWatch{t: start, window: []bool{true}}
	if got := f.watch().run(stop); got != watchStopped {
		t.Fatalf("home encerrada: %v", got)
	}

	if homeTimeout() != 30*time.Minute {
		t.Fatal("tempo limite da página")
	}
}

// The time on the page ("encerra às …") follows the window: the time of
// today until the window shows, 12 h once it shows, and the time of today
// again if the page falls to the default browser or the window never shows.
func TestT121WindowWatchExpires(t *testing.T) {
	start := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	watch := func(f *fakeWatch) (windowWatch, *[]time.Time) {
		var got []time.Time
		w := f.watch()
		w.expire = func(t time.Time, _ bool) { got = append(got, t) }
		return w, &got
	}

	// The window shows on the second look: 12 h from then, once.
	f := &fakeWatch{t: start, window: []bool{false, true, true, false, false}}
	w, got := watch(f)
	w.run(nil)
	if len(*got) != 1 || !(*got)[0].Equal(start.Add(2*windowPoll+trackedHomeTimeout)) {
		t.Fatalf("janela vista: %v", *got)
	}

	// The window never shows: nothing grows, the time of today stays.
	f = &fakeWatch{t: start, window: []bool{false}}
	w, got = watch(f)
	if w.run(nil) != watchTimeout || len(*got) != 0 {
		t.Fatalf("janela que não abriu: %v", *got)
	}

	// Seen, then another page opens in the default browser (achado 90 da
	// bateria de QA: "Usar o navegador padrão"): the home stays with its
	// window, in it and with 12 h, until the window closes.
	f = &fakeWatch{t: start, window: []bool{true, true, true, true, true, false, false}}
	w, got = watch(f)
	looks := 0
	var inWindow []bool
	w.expire = func(t time.Time, in bool) { *got = append(*got, t); inWindow = append(inWindow, in) }
	w.fellBack = func() bool { looks++; return looks > 2 }
	if w.run(nil) != watchClosed || len(*got) != 1 || !inWindow[0] {
		t.Fatalf("navegador padrão depois da janela: %v %v", *got, inWindow)
	}

	// The page assumed the window, which never showed: back to the time
	// of today.
	f = &fakeWatch{t: start, window: []bool{false}}
	w, got = watch(f)
	w.assumed = true
	if w.run(nil) != watchTimeout || len(*got) != 1 || !(*got)[0].Equal(start.Add(defaultHomeTimeout)) {
		t.Fatalf("janela presumida que não abriu: %v", *got)
	}
}

func freeHomePort(t *testing.T) int {
	t.Helper()
	for i := 0; i < 20; i++ {
		// Below the ports the system gives by itself: between this check and
		// the home, one of those may go to another test running now.
		p := 18000 + mrand.IntN(14000)
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		l.Close()
		if c := instance.ControlPort(p); c > 0 {
			if l2, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(c)); err == nil {
				l2.Close()
				return p
			}
		}
	}
	t.Skip("sem portas livres")
	return 0
}

// T121: on WSL, Linux and macOS, with the application window, `envguard`
// and `envguard home` start the home apart (home --janela) and give the
// terminal back; since doc 06 §30.5 (T167), also with the default browser.
func TestT121GivesTerminalBack(t *testing.T) {
	if !givesTerminalBackOn("linux", false) || !givesTerminalBackOn("darwin", false) || givesTerminalBackOn("windows", false) || givesTerminalBackOn("linux", true) {
		t.Fatal("onde o terminal volta")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no Windows, o envguardw.exe abre a home sem terminal")
	}
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	app.HomePort = freeHomePort(t)
	oldFind, oldSpawn := findAppWindow, spawnHome
	t.Cleanup(func() { findAppWindow, spawnHome = oldFind, oldSpawn })
	findAppWindow = func() (appwindow.Browser, bool) {
		return appwindow.Browser{Name: "Chrome", Path: "/usr/bin/google-chrome"}, true
	}
	var gotArgs []string
	spawnHome = func(exe string, args []string) error { gotArgs = args; return nil }

	if code := app.Main([]string{"app", "--scan", tmp}); code != 0 {
		t.Fatalf("código %d: %s", code, out.String())
	}
	if strings.Join(gotArgs, " ") != "app --janela --scan "+tmp {
		t.Fatalf("argumentos da home separada: %q", gotArgs)
	}
	if s := out.String(); !strings.Contains(s, "abriu numa janela própria") || !strings.Contains(s, "Feche a janela do EnvGuard para encerrar.") || !strings.Contains(s, "envguard --fechar") {
		t.Fatalf("mensagem no terminal: %q", s)
	}

	// Without a compatible browser, the home also goes apart (doc 06 §30.5),
	// except on a Linux without a desktop, where the terminal shows its
	// address.
	findAppWindow = func() (appwindow.Browser, bool) { return appwindow.Browser{}, false }
	oldDesk := hasDesktop
	t.Cleanup(func() { hasDesktop = oldDesk })
	hasDesktop = func() bool { return true }
	if !app.givesTerminalBack() {
		t.Fatal("sem janela de aplicativo, prendeu o terminal")
	}
	hasDesktop = func() bool { return false }
	if app.givesTerminalBack() {
		t.Fatal("sem área de trabalho, devolveu o terminal")
	}
	// Tests and the default browser never follow a window.
	findAppWindow = func() (appwindow.Browser, bool) { return appwindow.Browser{Name: "Chrome"}, true }
	app.OpenBrowser = func(string) error { return nil }
	if app.tracksWindow() {
		t.Fatal("com OpenBrowser próprio, acompanhou a janela")
	}
}

// T121: `envguard --fechar` closes the open home of this installation.
func TestT121CloseFromTerminal(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	app.HomePort = freeHomePort(t)
	app.OpenBrowser = func(string) error { return nil }
	t.Setenv("ENVGUARD_BROWSER_PROFILE", t.TempDir())
	done := make(chan int, 1)
	go func() { done <- app.Main([]string{"app", "--scan", tmp}) }()

	closer, out, _ := newTestApp(t, tmp)
	closer.HomePort = app.HomePort
	deadline := time.Now().Add(5 * time.Second)
	for {
		out.Reset()
		if closer.Main([]string{"app", "--fechar"}) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a home não atendeu o pedido: %q", out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("home terminou com %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a home não fechou")
	}
	out.Reset()
	if closer.Main([]string{"app", "--fechar"}) != 1 || !strings.Contains(out.String(), "não está aberto nesta instalação") {
		t.Fatalf("sem home: %q", out.String())
	}
}
