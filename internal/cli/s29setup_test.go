package cli

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// T161 (doc 06 §29.7): the setup goes on to the home in the same process and
// the same window: the last page goes by itself to the home (no window of
// its own), whose address never reaches the terminal of another process, and
// the fixed port is the home's on the same listener the setup held.
func TestSetupGoesOnToHomeSameWindow(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("ENVGUARD_BROWSER_PROFILE", t.TempDir())
	app, _, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	app.homeAfterSetup = nil
	app.HomePort = freeHomePort(t)
	now := time.Unix(1_800_000_000, 0)
	app.Now = func() time.Time { return now }
	b := browser{t: t, c: &http.Client{Timeout: 10 * time.Second}}
	noFollow := &http.Client{Timeout: 70 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	homes := make(chan string, 1)
	var mu sync.Mutex
	opened := []string{}
	var wg sync.WaitGroup
	app.OpenBrowser = func(u string) error {
		mu.Lock()
		opened = append(opened, u)
		mu.Unlock()
		if !strings.Contains(u, "/s/") {
			return nil
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.post(u, "choose", url.Values{"method": {"totp"}})
			m := totpKeyRE.FindStringSubmatch(b.get(u))
			if m == nil {
				t.Error("chave do app ausente")
				return
			}
			code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
			b.post(u, "totp", url.Values{"code": {code}})
			b.post(u, "vault", url.Values{"cofre": {"novo"}})
			b.post(u, "recovery", url.Values{"action": {"guardar"}, "lugar": {keySystem().Downloads()}})
			if p := b.post(u, "recovery", url.Values{"action": {"finish"}}); !strings.Contains(p, `http-equiv="refresh"`) || !strings.Contains(p, "/seguir") {
				t.Error("a página final não segue para a home")
			}
			resp, err := noFollow.Get(u + "/seguir")
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			homes <- resp.Header.Get("Location")
		}()
		return nil
	}
	done := make(chan int, 1)
	go func() { done <- app.Main([]string{"setup"}) }()
	var home string
	select {
	case home = <-homes:
	case <-time.After(60 * time.Second):
		t.Fatal("a página final não foi para a home")
	}
	wg.Wait()
	if !strings.HasPrefix(home, "http://127.0.0.1:") || !strings.Contains(home, "/h/") {
		t.Fatalf("destino: %q", home)
	}
	if body := b.get(home); !strings.Contains(body, "<h1>Início") {
		t.Fatalf("o destino não é a home: %.300s", body[max(0, strings.Index(body, "<title>")):])
	}
	mu.Lock()
	if len(opened) != 1 {
		t.Errorf("abriu %d janelas: %v", len(opened), opened)
	}
	mu.Unlock()
	// The fixed port answers as this home.
	if ok, err := homepage.OpenExisting(app.HomePort, "/cofre", install.Current().ID); !ok || err != nil {
		t.Fatalf("a porta fixa não é da home: %v %v", ok, err)
	}
	closer, _, _ := newTestApp(t, tmp)
	closer.HomePort = app.HomePort
	if closer.Main([]string{"app", "--fechar"}) != 0 {
		t.Fatal("a home não atendeu o pedido para fechar")
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("setup e home terminaram com %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("a home não fechou")
	}
	if ok, _ := homepage.OpenExisting(app.HomePort, "", install.Current().ID); ok {
		t.Fatal("a porta fixa ficou aberta depois da home")
	}
}

// T161 (doc 06 §29.7): with the application window, the setup started in a
// terminal runs apart (setup --janela) and the terminal comes back at once.
func TestSetupRunsApartFromTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Windows, o envguardw.exe abre sem terminal (§27.6)")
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
	if code := app.Main([]string{"setup"}); code != 0 {
		t.Fatalf("código %d: %s", code, out.String())
	}
	if strings.Join(gotArgs, " ") != "setup --janela" || !strings.Contains(out.String(), "a configuração está abrindo na janela do EnvGuard. Se não aparecer") || strings.Contains(out.String(), "abriu") {
		t.Fatalf("argumentos %q, saída %q", gotArgs, out.String())
	}
	if _, err := os.Stat(app.DevicePath); !os.IsNotExist(err) {
		t.Fatal("o terminal configurou algo")
	}
}

// T161 (doc 06 §29.7): "Abrir o cofre com a chave de recuperação", started by
// the home after "Perdi meu computador", ends on the Cofre page with the next
// step, without the terminal's path "EnvGuard → Cofre".
func TestRecoverFromHomeNextStep(t *testing.T) {
	canary := "EGCAN-161rv00aa11bb22"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	recov := filepath.Join(t.TempDir(), "recuperacao-antiga.txt")
	mustRun(t, app, 0, "recovery", "create", "--out", recov)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")

	tmpB := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", bare)
	msg, err := appB.recoverFromHome(nil, recov, nil, true)
	if err != nil || !strings.Contains(msg, "Agora tire o acesso do computador perdido: em Computadores com acesso, use Tirar acesso na linha dele.") || !strings.Contains(msg, "Nova chave de recuperação em ") || strings.Contains(msg, "home →") || strings.Contains(msg, canary) {
		t.Fatalf("resultado: %q %v", msg, err)
	}
	if _, err := appB.recoverFromHome(nil, filepath.Join(tmpB, "nao-existe.txt"), nil, false); err == nil {
		t.Fatal("aceitou chave inexistente")
	}
}

// T161 (doc 06 §29.7): the home's address reaches every request of the
// setup's …/seguir, not only the first: the meta refresh and the link "Ir
// para a home" may both ask, and the browser keeps the last answer. With a
// one-shot channel, the second waited until the end and the window showed
// "O EnvGuard não abriu".
func TestSetupHandoffEveryFollowGetsHome(t *testing.T) {
	h := &setupHandoff{ready: make(chan struct{}), gone: make(chan struct{}), start: "/projetos"}
	got := make(chan string, 3)
	for i := 0; i < 3; i++ {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got <- h.next(ctx)
		}()
	}
	h.homeReady("http://127.0.0.1:1/h/x", "")
	h.homeReady("http://127.0.0.1:1/h/y", "") // only the first counts
	for i := 0; i < 3; i++ {
		if u := <-got; u != "http://127.0.0.1:1/h/x/projetos" {
			t.Fatalf("seguir %d = %q", i, u)
		}
	}
	if u := h.next(context.Background()); u != "http://127.0.0.1:1/h/x/projetos" {
		t.Fatalf("depois = %q", u)
	}
}
