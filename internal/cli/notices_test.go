package cli

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

const noticeTestSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

// denyingTOTP opens a real approval page and denies it, as a person would.
func denyingTOTP(t *testing.T) func(cfg keystore.Config, cont release.Continuation) release.Releaser {
	return func(cfg keystore.Config, cont release.Continuation) release.Releaser {
		cfg.Method, cfg.TOTPSecret, cfg.TimeoutSec = keystore.MethodTOTP, noticeTestSecret, 5
		return &release.TOTP{Config: cfg, Out: &strings.Builder{}, Continue: cont, OpenBrowser: func(u string) error {
			go func() {
				c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
				resp, err := c.Get(u)
				if err != nil {
					t.Error(err)
					return
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				page := string(b)
				i := strings.Index(page, `name="csrf" value="`)
				if i < 0 {
					t.Error("página sem csrf")
					return
				}
				csrf := page[i+len(`name="csrf" value="`):]
				csrf = csrf[:strings.IndexByte(csrf, '"')]
				r, err := c.PostForm(u+"/deny", url.Values{"csrf": {csrf}})
				if err == nil {
					r.Body.Close()
				}
			}()
			return nil
		}}
	}
}

type noticeRecorder struct {
	mu  sync.Mutex
	got []notify.Notice
}

func (r *noticeRecorder) notify(_ context.Context, n notify.Notice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, n)
	return nil
}

func (r *noticeRecorder) wait(n int) []notify.Notice {
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.mu.Lock()
		got := append([]notify.Notice(nil), r.got...)
		r.mu.Unlock()
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// T82: run and edit from the terminal notify; the home's edit does not; with
// the notices off, nothing. The notice has names only.
func TestApprovalNoticeFromTerminalOnly(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_AVISO"
	setupInit(t, tmp, app, canary)
	rec := &noticeRecorder{}
	app.Notify = rec.notify
	app.Releaser = func(cfg keystore.Config) release.Releaser { return denyingTOTP(t)(cfg, nil) }
	app.EditReleaser = denyingTOTP(t)

	mustRun(t, app, 3, "run", "--", "npm", "run", "dev")
	got := rec.wait(1)
	if len(got) != 1 {
		t.Fatalf("run: %d avisos", len(got))
	}
	n := got[0]
	if n.File != ".env.enc" || n.Op != "run · npm run dev" || !strings.HasPrefix(n.URL, "http://127.0.0.1:") || !strings.Contains(n.URL, "/a/") {
		t.Errorf("aviso do run: %+v", n)
	}
	if _, err := notify.ParseApprovalURL(notify.LaunchURI(n.URL)); err != nil {
		t.Errorf("o link do aviso não passa no __abrir: %v", err)
	}
	if strings.Contains(notify.ToastXML(n), canary) {
		t.Fatal("valor no aviso")
	}

	mustRun(t, app, 3, "edit")
	if got := rec.wait(2); len(got) != 2 || got[1].Op != "edit" {
		t.Fatalf("edit: %+v", got)
	}

	_ = app.editFile(".env.enc", originHome)
	time.Sleep(200 * time.Millisecond)
	if got := rec.wait(2); len(got) != 2 {
		t.Fatalf("edit pelo EnvGuard avisou: %+v", got)
	}

	if err := app.setNotices(false); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 3, "run", "--", "npm", "run", "dev")
	time.Sleep(200 * time.Millisecond)
	if got := rec.wait(2); len(got) != 2 {
		t.Fatalf("avisos desligados, mas avisou: %+v", got)
	}
	events, _ := audit.ReadAll(app.AuditPath)
	found := false
	for _, ev := range events {
		if ev.Type == "config" && ev.Fields["approval_notice"] == false {
			found = true
			if s := shortField(ev); s != "avisos de aprovação desligados" {
				t.Errorf("auditoria: %q", s)
			}
		}
	}
	if !found {
		t.Error("desligar não ficou na auditoria")
	}
	if dev := app.loadDeviceQuiet(); dev == nil || !dev.Config.NoApprovalNotice {
		t.Error("desligar não foi gravado no arquivo do computador")
	}
}

// T81: a notice that fails changes nothing in the request.
func TestApprovalNoticeFailureIsSilent(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_AVISO")
	app.Notify = func(context.Context, notify.Notice) error { return notify.ErrNotRegistered }
	app.Releaser = func(cfg keystore.Config) release.Releaser { return denyingTOTP(t)(cfg, nil) }
	app.Exec = func(argv, env []string) (int, error) { t.Fatal("rodou sem aprovação"); return 0, nil }
	out.Reset()
	mustRun(t, app, 3, "run", "--", "cmd")
	time.Sleep(100 * time.Millisecond)
	if strings.Contains(out.String(), "registrado") || strings.Contains(out.String(), "aviso de aprovação") {
		t.Errorf("erro do aviso na tela: %q", out.String())
	}
}

func TestNoticeOf(t *testing.T) {
	n := noticeOf(&request.Request{Op: "run", Vault: "loja-api/dev.env.enc", File: "/home/ana/.envguard/cofre/loja-api/dev.env.enc", Tag: "dev", Argv: []string{"nest", "start", "--watch"}})
	if n.Project != "loja-api" || n.File != "dev.env.enc" || n.Tag != "dev" || n.Op != "run · nest start --watch" {
		t.Errorf("%+v", n)
	}
	n = noticeOf(&request.Request{Op: "edit", ProjectRoot: "/home/ana/loja/", File: "/home/ana/loja/.env.enc"})
	if n.Project != "loja" || n.Op != "edit" {
		t.Errorf("%+v", n)
	}
}

func TestNoticeSide(t *testing.T) {
	if s := noticeSide(install.Info{Side: "WSL (Ubuntu)", WSL: true}); s != "WSL Ubuntu" {
		t.Errorf("WSL: %q", s)
	}
	if s := noticeSide(install.Info{Side: "Windows"}); s != "" {
		t.Errorf("Windows: %q", s)
	}
	if s := noticeSide(install.Info{Side: "Linux"}); s != "" {
		t.Errorf("Linux: %q", s)
	}
}

// T84: __abrir refuses anything but a waiting approval page, silently.
func TestOpenApprovalCommand(t *testing.T) {
	app, out, _ := newTestApp(t, t.TempDir())
	var opened []string
	app.OpenBrowser = func(u string) error { opened = append(opened, u); return nil }
	for _, arg := range []string{"envguard:https://example.com/a/" + strings.Repeat("ab", 16), "envguard:http://127.0.0.1:1/a/" + strings.Repeat("ab", 16), "envguard:file:///etc/passwd"} {
		if code := app.Main([]string{"__abrir", arg}); code == 0 {
			t.Errorf("%q aceito", arg)
		}
	}
	if code := app.Main([]string{"__abrir"}); code != 2 {
		t.Errorf("sem endereço: %d", code)
	}
	if len(opened) != 0 || out.Len() != 0 {
		t.Errorf("abriu %q, saída %q", opened, out.String())
	}
}

func TestIconCommand(t *testing.T) {
	app, _, _ := newTestApp(t, t.TempDir())
	dir := t.TempDir()
	if code := app.Main([]string{"__icone", "png", dir + "/i/envguard.png"}); code != 0 {
		t.Fatal(code)
	}
	if b, _ := os.ReadFile(dir + "/i/envguard.png"); string(b[:4]) != "\x89PNG" {
		t.Error("png")
	}
	if code := app.Main([]string{"__icone", "svg", dir + "/x"}); code != 2 {
		t.Error("formato desconhecido aceito")
	}
}

// T83: "Ligar avisos do Windows" only in WSL without the Windows installation.
func TestNoticesView(t *testing.T) {
	app, _, _ := newTestApp(t, t.TempDir())
	wsl := notify.Env{GOOS: "linux", WSL: true}
	app.NoticeEnv = &wsl
	app.WSLState = func() (notify.WSLState, bool) { return notify.WSLState{}, true }
	if v := app.noticesView(); v.Where != "WSL" || !v.CanRegisterWSL || !v.On {
		t.Errorf("só WSL: %+v", v)
	}
	app.WSLState = func() (notify.WSLState, bool) {
		return notify.WSLState{WindowsInstalled: true, Registered: true}, true
	}
	if v := app.noticesView(); v.CanRegisterWSL || !v.Registered {
		t.Errorf("com o Windows instalado: %+v", v)
	}
	// T174 (doc 06 §30.12): the older WSL, whose shortcut opens this WSL's
	// home, says so; with wslg.exe, or with the Windows installation, not.
	app.WSLState = func() (notify.WSLState, bool) {
		return notify.WSLState{Registered: true, FromWSL: true, NoWSLG: true}, true
	}
	if v := app.noticesView(); !v.OldWSL {
		t.Errorf("WSL antigo: %+v", v)
	}
	app.WSLState = func() (notify.WSLState, bool) { return notify.WSLState{Registered: true, FromWSL: true}, true }
	if v := app.noticesView(); v.OldWSL {
		t.Errorf("WSL com wslg: %+v", v)
	}
	app.WSLState = func() (notify.WSLState, bool) {
		return notify.WSLState{WindowsInstalled: true, Registered: true, NoWSLG: true}, true
	}
	if v := app.noticesView(); v.OldWSL {
		t.Errorf("WSL antigo com o Windows instalado: %+v", v)
	}
	app.NoticeEnv = &notify.Env{GOOS: "darwin"}
	if v := app.noticesView(); v.Unsupported == "" {
		t.Errorf("mac: %+v", v)
	}
	app.NoticeEnv = &notify.Env{GOOS: "linux", Getenv: func(string) string { return "" }}
	if v := app.noticesView(); v.Unsupported == "" || v.CanRegisterWSL {
		t.Errorf("linux sem área de trabalho: %+v", v)
	}
}
