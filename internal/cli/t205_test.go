package cli

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/update"
)

var t205Csrf = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// updateHome starts the home of app on a fixed port with a newer version
// known and the swap of the executables replaced: the home under test is
// the old one. It returns the home's address and the channel of its end.
func updateHome(t *testing.T, tmp string, swapErr error) (*App, string, chan int, *[]string, *sync.Mutex) {
	t.Helper()
	return updateHomeOn(t, tmp, swapErr, freeHomePort(t))
}

// updateHomeOn is updateHome on the fixed port port (-1: none).
func updateHomeOn(t *testing.T, tmp string, swapErr error, port int) (*App, string, chan int, *[]string, *sync.Mutex) {
	t.Helper()
	oldLatest, oldSwap, oldKey := latestRelease, swapUpdate, update.PublicKey
	oldStart, oldIO, oldGrace := startFollower, followIO, followGrace
	t.Cleanup(func() {
		latestRelease, swapUpdate, update.PublicKey = oldLatest, oldSwap, oldKey
		startFollower, followIO, followGrace = oldStart, oldIO, oldGrace
	})
	update.PublicKey = "chave-de-teste"
	followGrace = 10 * time.Millisecond
	latestRelease = func(context.Context, *http.Client, string) (*update.Release, error) {
		return &update.Release{Version: "9.9.9", Tag: "v9.9.9"}, nil
	}
	swapUpdate = func(u *homeUpdate, w *homepage.Window) (string, string, string, error) {
		if swapErr != nil {
			return "", "", "", swapErr
		}
		return "9.9.9", "/home/ana/.local/bin/envguard", "", nil
	}
	app, _, _ := newTestApp(t, tmp)
	app.HomePort = port
	var mu sync.Mutex
	var opened []string
	first := make(chan string, 1)
	app.OpenBrowser = func(u string) error {
		mu.Lock()
		opened = append(opened, u)
		mu.Unlock()
		select {
		case first <- u:
		default:
		}
		return nil
	}
	t.Setenv("ENVGUARD_BROWSER_PROFILE", t.TempDir())
	done := make(chan int, 1)
	go func() { done <- app.Main([]string{"app", "--scan", tmp}) }()
	select {
	case u := <-first:
		return app, u, done, &opened, &mu
	case <-time.After(10 * time.Second):
		t.Fatal("a home não abriu")
		return nil, "", nil, nil, nil
	}
}

func csrfOf(t *testing.T, u string) string {
	t.Helper()
	resp, err := http.Get(u + "/configuracao")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	m := t205Csrf.FindStringSubmatch(string(b))
	if m == nil {
		t.Fatalf("sem csrf: %s", b)
	}
	return m[1]
}

// checkAndInstall clicks Verificar atualização, then Atualizar, and returns
// the page the click ended at (redirects followed) and where.
func checkAndInstall(t *testing.T, u string) (string, string) {
	t.Helper()
	csrf := csrfOf(t, u)
	if r, err := http.PostForm(u+"/atualizacao/verificar", url.Values{"csrf": {csrf}}); err != nil {
		t.Fatal(err)
	} else {
		r.Body.Close()
	}
	for i := 0; ; i++ {
		r, _ := http.Get(u + "/configuracao")
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if strings.Contains(string(b), `id="atualizar"`) {
			break
		}
		if i > 200 {
			t.Fatal("o botão Atualizar não apareceu")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).PostForm(u+"/atualizacao/instalar", url.Values{"csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return string(b), r.Header.Get("Location")
}

// T205 (doc 06 §29.2): after Atualizar, the old home starts the new version
// apart from itself with the token by the standard input (never in an
// argument), opens no window, sends its window to /seguir/<token> on the
// fixed port, which goes once to the new home's Configuração, and returns
// without waiting for the new process.
func TestT205UpdateOpensInSameWindow(t *testing.T) {
	tmp := t.TempDir()
	var gotArgs []string
	var gotToken string
	childOpened := make(chan string, 4)
	childDone := make(chan int, 1)
	var child *App
	app, u, done, opened, mu := updateHome(t, tmp, nil)
	startFollower = func(exe string, args []string, token string, port int, wait time.Duration) error {
		gotArgs, gotToken = args, token
		if port != app.HomePort {
			t.Errorf("porta passada à versão nova = %d, a da home é %d", port, app.HomePort)
		}
		if exe != "/home/ana/.local/bin/envguard" {
			t.Errorf("executável da versão nova = %q", exe)
		}
		// The old home let go of its fixed port before starting the new one.
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(app.HomePort)); err != nil {
			t.Errorf("a porta fixa continuou com a home antiga: %v", err)
		} else {
			l.Close()
		}
		pr, pw := io.Pipe()
		followIO = func() (io.Reader, io.Writer, func()) { return strings.NewReader(token + "\n"), pw, nil }
		child, _, _ = newTestApp(t, tmp)
		child.HomePort = app.HomePort
		child.OpenBrowser = func(u string) error { childOpened <- u; return nil }
		go func() { childDone <- child.Main(args) }()
		line, _ := bufio.NewReader(pr).ReadString('\n')
		if strings.TrimSpace(line) != followReady {
			return errors.New("sem pronto")
		}
		return nil
	}
	t.Cleanup(func() {
		if child == nil {
			return
		}
		closer, _, _ := newTestApp(t, tmp)
		closer.HomePort = app.HomePort
		_ = closer.Main([]string{"app", "--fechar"})
		select {
		case <-childDone:
		case <-time.After(20 * time.Second):
			t.Error("a home nova não fechou")
		}
	})

	body, loc := checkAndInstall(t, u)
	if strings.Join(gotArgs, " ") != "app --janela --seguir-atualizacao --scan "+tmp {
		t.Fatalf("argumentos da versão nova: %q", gotArgs)
	}
	if len(gotToken) != 64 || strings.Contains(strings.Join(gotArgs, " "), gotToken) {
		t.Fatal("o token foi num argumento ou não tem 32 bytes")
	}
	follow := "http://127.0.0.1:" + strconv.Itoa(app.HomePort) + "/seguir/" + gotToken
	// The click ends with the result page; any page of the old address now
	// goes to the new version by itself.
	if loc == "" && !strings.Contains(body, follow) {
		t.Fatalf("o clique não levou à versão nova: %q %s", loc, body)
	}
	r, err := http.Get(u + "/configuracao")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(b), `content="0;url=`+follow+`"`) || !strings.Contains(string(b), "Atualizado para v9.9.9") {
		t.Fatalf("a home antiga não levou a janela à nova: %s", b)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("a home antiga terminou com %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a home antiga não encerrou depois que a janela foi para a nova")
	}
	mu.Lock()
	if len(*opened) != 1 {
		t.Errorf("a home antiga abriu outra janela: %v", *opened)
	}
	mu.Unlock()
	// /seguir/<token>: once, to the new home's Configuração with the notice.
	nr := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err = nr.Get(follow)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	to := r.Header.Get("Location")
	if r.StatusCode != http.StatusSeeOther || !strings.HasPrefix(to, "http://127.0.0.1:") || !strings.HasSuffix(to, "/configuracao") || strings.Contains(to, u) {
		t.Fatalf("seguir = %d %q", r.StatusCode, to)
	}
	if r, _ := nr.Get(follow); r.StatusCode != http.StatusNotFound {
		t.Fatalf("token reusado = %d", r.StatusCode)
	}
	r, _ = http.Get(to)
	b, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(b), "Atualizado para v") {
		t.Fatal("a home nova não disse que atualizou")
	}
	select {
	case u := <-childOpened:
		t.Fatalf("a home nova abriu janela própria: %s", u)
	default:
	}
}

// T205: without "pronto", the old home goes on as the home of the
// installation, with the error on the page; its fixed port and the control
// port of --fechar are back.
func TestT205NoReadyOldHomeGoesOn(t *testing.T) {
	tmp := t.TempDir()
	app, u, done, opened, mu := updateHome(t, tmp, nil)
	startFollower = func(string, []string, string, int, time.Duration) error {
		return errors.New("a versão nova não respondeu a tempo")
	}
	body, loc := checkAndInstall(t, u)
	if loc != "" {
		r, _ := http.Get(u[:strings.Index(u, "/h/")] + loc)
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		body = string(b)
	}
	if !strings.Contains(body, "foi instalada, mas não abriu") || strings.Contains(body, "http-equiv=\"refresh\"") {
		t.Fatalf("sem o erro no EnvGuard: %s", body)
	}
	if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(app.HomePort)); err == nil {
		l.Close()
		t.Fatal("a porta fixa não voltou para a home")
	}
	select {
	case <-done:
		t.Fatal("a home encerrou sem a versão nova")
	default:
	}
	closer, _, _ := newTestApp(t, tmp)
	closer.HomePort = app.HomePort
	deadline := time.Now().Add(5 * time.Second)
	for closer.Main([]string{"app", "--fechar"}) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("home --fechar não funcionou depois")
		}
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("a home não fechou")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*opened) != 1 {
		t.Errorf("janelas abertas: %v", *opened)
	}
}

// T205: --seguir-atualizacao is internal: only apart from the terminal and
// with a token of 32 bytes on the standard input.
func TestT205FollowFlagInternal(t *testing.T) {
	oldIO := followIO
	t.Cleanup(func() { followIO = oldIO })
	for _, c := range []struct {
		args []string
		in   string
	}{
		{[]string{"home", "--seguir-atualizacao"}, strings.Repeat("ab", 32) + "\n"},
		{[]string{"home", "--janela", "--seguir-atualizacao"}, "curto\n"},
		{[]string{"home", "--janela", "--seguir-atualizacao"}, strings.Repeat("zz", 32) + "\n"},
	} {
		in := c.in
		followIO = func() (io.Reader, io.Writer, func()) { return strings.NewReader(in), io.Discard, nil }
		app, out, _ := newTestApp(t, t.TempDir())
		if code := app.Main(c.args); code != 2 || !strings.Contains(out.String(), "uso interno") {
			t.Errorf("%v %q: %d %q", c.args, c.in, code, out.String())
		}
	}
}

// T209 (teste da rc.12): the new version learns the fixed port from the old
// process on the same line as the token, so that it takes the port the
// window goes to (the reserve one included); the line of a version before
// rc.13 (only the token) still works.
func TestT209FollowLineCarriesPort(t *testing.T) {
	tok := strings.Repeat("ab", 32)
	for _, c := range []struct {
		in   string
		port int
		ok   bool
	}{
		{tok + "\n", 0, true},
		{tok + " 23615\n", 23615, true},
		{tok + " 0\n", 0, false},
		{tok + " 70000\n", 0, false},
		{tok + " porta\n", 0, false},
		{tok + " 1 2\n", 0, false},
	} {
		got, port, err := readFollowToken(strings.NewReader(c.in))
		if (err == nil) != c.ok || (c.ok && (got != tok || port != c.port)) {
			t.Errorf("%q: %q %d %v", c.in, got, port, err)
		}
	}
}

// T209: without a fixed port (the system did not let the home have one), the
// update cannot take the window to the new version: the old home stays open
// and says to close the window and open the EnvGuard again, instead of
// closing under a page that no longer loads.
func TestT209UpdateWithoutFixedPortKeepsHome(t *testing.T) {
	tmp := t.TempDir()
	// No fixed port, as on a computer that reserves it and the reserve too.
	_, u, done, _, _ := updateHomeOn(t, tmp, nil, -1)
	started := false
	startFollower = func(string, []string, string, int, time.Duration) error {
		started = true
		return nil
	}
	body, loc := checkAndInstall(t, u)
	if loc != "" {
		r, _ := http.Get(u[:strings.Index(u, "/h/")] + loc)
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		body = string(b)
	}
	if started {
		t.Error("iniciou a versão nova sem porta fixa para a janela ir")
	}
	if !strings.Contains(body, "Feche esta janela e abra o EnvGuard de novo") {
		t.Fatalf("sem o aviso no EnvGuard: %s", body)
	}
	select {
	case <-done:
		t.Fatal("a home encerrou e a janela ficou sem página")
	case <-time.After(300 * time.Millisecond):
	}
	if r, err := http.Get(u + "/configuracao"); err != nil {
		t.Fatalf("a home parou de responder: %v", err)
	} else {
		r.Body.Close()
	}
}
