package cli

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/totp"
)

var (
	goRefresh   = regexp.MustCompile(`<meta http-equiv="refresh" content="0;url=([^"]+)">`)
	backRefresh = regexp.MustCompile(`<meta http-equiv="refresh" content="1;url=([^"]+)">`)
)

// T117 (doc 06 §27.3, from the home to the approval and back): Editar on the
// home answers with the page that takes the same window to the approval,
// instead of opening a window; the approval is the one the edit serves, with
// its own page and click; Negar goes back to the home, which shows
// "Negado."; Autorizar goes to the editor, and Cancelar there goes back to
// the home. The way back is the home's address, fixed by the process, never
// one sent by a page. A request from the terminal still opens its own window.
func TestSameWindowFromHome(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_same_window_7c2e")
	dev := mustDevice(t, app)
	dev.Config.Method, dev.Config.TOTPSecret, dev.Config.TimeoutSec = keystore.MethodTOTP, noticeTestSecret, 10
	if err := keystore.Update(app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	enc, _ := filepath.Abs(".env.enc")
	var mu sync.Mutex
	var windows []string
	app.OpenBrowser = func(u string) error { mu.Lock(); windows = append(windows, u); mu.Unlock(); return nil }
	opened := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), windows...) }

	homes := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	srv := &homepage.Server{
		AuditPath:   app.auditPath(),
		Status:      app.homeStatus,
		Edit:        app.editFromHome,
		OpenBrowser: func(u string) error { homes <- u; return nil },
		Out:         io.Discard,
	}
	ended := make(chan struct{})
	go func() { _ = srv.Run(ctx); close(ended) }()
	defer func() { cancel(); <-ended }()
	var home string
	select {
	case home = <-homes:
	case <-time.After(5 * time.Second):
		t.Fatal("a home não abriu")
	}
	back := home + "/volta"
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) (int, string, http.Header) {
		t.Helper()
		resp, err := c.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header
	}
	page, _ := getPage(t, c, home+"/projetos")
	open := regexp.MustCompile(`href="([^"]+)" aria-label="Abrir `).FindStringSubmatch(page)
	if open == nil {
		t.Fatal("a lista não tem Abrir")
	}
	hu, _ := url.Parse(home)
	page, csrf := getPage(t, c, "http://"+hu.Host+strings.ReplaceAll(open[1], "&amp;", "&"))
	if !strings.Contains(page, "/editar") {
		t.Fatal("a home não oferece Editar")
	}
	// Editar: the answer is a page (not a redirect of the form) that goes to
	// the approval; no window is opened. A "volta" sent by the page is ignored.
	toApproval := func() string {
		t.Helper()
		code, body := post(t, c, home+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}, "chave": {"OTHER"}, "volta": {"http://evil.example/"}})
		m := goRefresh.FindStringSubmatch(body)
		if code != http.StatusOK || m == nil {
			t.Fatalf("Editar não levou à aprovação (%d): %s", code, body)
		}
		u := html.UnescapeString(m[1])
		if !strings.HasPrefix(u, "http://127.0.0.1:") || strings.HasPrefix(u, home) || !strings.Contains(body, `href="`+m[1]+`"`) {
			t.Fatalf("endereço da aprovação: %s", u)
		}
		if w := opened(); len(w) != 0 {
			t.Fatalf("abriu janela para a aprovação: %v", w)
		}
		return u
	}
	backHome := func(result string) {
		t.Helper()
		code, _, h := get(back)
		hu, _ := url.Parse(home)
		if code != http.StatusSeeOther || h.Get("Location") != hu.Path+"/projetos" {
			t.Fatalf("volta = %d %s", code, h.Get("Location"))
		}
		_, body, _ := get(home + "/projetos")
		if !strings.Contains(body, result) {
			t.Fatalf("a home não mostrou %q", result)
		}
		if strings.Contains(body, "ENVGUARD_CANARY") {
			t.Fatal("o EnvGuard mostra valor")
		}
	}

	// Negar: back to the home, with "Negado.".
	approval := toApproval()
	ap, apCSRF := getPage(t, c, approval)
	if !strings.Contains(ap, "Negar") {
		t.Fatal("não é a página de aprovação")
	}
	code, body := post(t, c, approval+"/deny", url.Values{"csrf": {apCSRF}})
	m := backRefresh.FindStringSubmatch(body)
	if code != http.StatusOK || m == nil || html.UnescapeString(m[1]) != back || strings.Contains(body, "evil") {
		t.Fatalf("Negar não voltou à home (%d): %s", code, body)
	}
	backHome("Negado.")

	// Autorizar: the editor, at the variable clicked; Cancelar goes back.
	approval = toApproval()
	_, apCSRF = getPage(t, c, approval)
	totpCode, _ := totp.Code(noticeTestSecret, time.Now())
	resp, err := c.PostForm(approval+"/approve", url.Values{"csrf": {apCSRF}, "code": {totpCode}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	editorPath := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(editorPath, "/e/") {
		t.Fatalf("Autorizar não foi ao editor: %d %s", resp.StatusCode, editorPath)
	}
	u, _ := url.Parse(approval)
	editor := "http://" + u.Host + editorPath
	edPage, edCSRF := getPage(t, c, editor)
	if !strings.Contains(edPage, `aria-label="Valor de OTHER" autofocus>`) {
		t.Fatal("o editor não abriu na variável clicada")
	}
	code, body = post(t, c, editor+"/cancel", url.Values{"csrf": {edCSRF}})
	if m := backRefresh.FindStringSubmatch(body); code != http.StatusOK || m == nil || html.UnescapeString(m[1]) != back || !strings.Contains(body, "Voltar ao EnvGuard") {
		t.Fatalf("Cancelar no editor não voltou à home (%d): %s", code, body)
	}
	backHome("Edição cancelada")
	if w := opened(); len(w) != 0 {
		t.Fatalf("abriu janela: %v", w)
	}

	// From the terminal: a window of its own, which closes itself (no "volta").
	var wg sync.WaitGroup
	defer wg.Wait()
	app.OpenBrowser = func(u string) error {
		mu.Lock()
		windows = append(windows, u)
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, csrf := getPage(t, c, u)
			req, _ := http.NewRequest(http.MethodPost, u+"/deny", strings.NewReader(url.Values{"csrf": {csrf}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-EnvGuard", "fetch")
			resp, err := c.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if strings.Contains(string(b), "volta") || !strings.Contains(string(b), `"negado"`) {
				t.Errorf("pedido do terminal: %s", b)
			}
		}()
		return nil
	}
	mustRun(t, app, 3, "edit")
	if w := opened(); len(w) != 1 {
		t.Fatalf("o pedido do terminal não abriu a própria janela: %v", w)
	}
}
