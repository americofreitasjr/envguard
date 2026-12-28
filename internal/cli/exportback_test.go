package cli

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// T163 (doc 06 §29.9): Exportar on the home ends the home's operation right
// after the download; the export page's "Voltar ao EnvGuard" is a link to the
// home's way back; the home shows "Cópia baixada" from the export's own result
// (the exported event), never from the address; going back without
// exporting (here, Negar) does not show "Cópia baixada".
func TestExportFromHomeEndsWithDownload(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_export_back_3f1a")
	dev := mustDevice(t, app)
	dev.Config.Method, dev.Config.TOTPSecret, dev.Config.TimeoutSec = keystore.MethodTOTP, noticeTestSecret, 10
	if err := keystore.Update(app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	enc, _ := filepath.Abs(".env.enc")
	app.OpenBrowser = func(u string) error { t.Errorf("abriu janela: %s", u); return nil }
	homes := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	srv := &homepage.Server{
		AuditPath: app.auditPath(),
		Status:    app.homeStatus,
		Export: func(w *homepage.Window, files []string) (string, error) {
			return app.exportFromHome(context.Background(), w, files)
		},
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
	_, csrf := getPage(t, c, home+"/projetos")
	toApproval := func() string {
		t.Helper()
		code, body := post(t, c, home+"/exportar", url.Values{"csrf": {csrf}, "f": {enc}, "volta": {"http://evil.example/?exportado=1"}})
		m := goRefresh.FindStringSubmatch(body)
		if code != http.StatusOK || m == nil {
			t.Fatalf("Exportar não levou à aprovação (%d): %s", code, body)
		}
		return html.UnescapeString(m[1])
	}
	homeAfter := func() string {
		t.Helper()
		resp, err := c.Get(back)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("volta = %d", resp.StatusCode)
		}
		body, _ := getPage(t, c, home+"/projetos")
		return body
	}

	// Back without exporting: no "Cópia baixada".
	approval := toApproval()
	_, apCSRF := getPage(t, c, approval)
	post(t, c, approval+"/deny", url.Values{"csrf": {apCSRF}})
	if body := homeAfter(); strings.Contains(body, "Cópia baixada") || !strings.Contains(body, "Negado.") {
		t.Fatal("voltar sem exportar mostrou Exportado ou não disse Negado")
	}

	// Download: the operation ends with it.
	approval = toApproval()
	_, apCSRF = getPage(t, c, approval)
	code, _ := totp.Code(noticeTestSecret, time.Now())
	resp, err := c.PostForm(approval+"/approve", url.Values{"csrf": {apCSRF}, "code": {code}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	u, _ := url.Parse(approval)
	page := "http://" + u.Host + resp.Header.Get("Location")
	body, exCSRF := getPage(t, c, page)
	if !strings.Contains(body, `href="`+back+`">Voltar ao EnvGuard</a>`) || !strings.Contains(body, `data-volta="`+back+`"`) {
		t.Fatalf("a exportação não tem o link para a home: %s", body)
	}
	resp, err = c.PostForm(page+"/baixar", url.Values{"csrf": {exCSRF}, "formato": {"texto_puro"}, "entendo": {"sim"}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	start := time.Now()
	body = homeAfter()
	if time.Since(start) > 5*time.Second || !strings.Contains(body, "Cópia baixada") || strings.Contains(body, "Operação aberta") || strings.Contains(body, "ENVGUARD_CANARY") {
		t.Fatalf("a home não voltou livre com Cópia baixada (%s)", time.Since(start))
	}
	// The export's server is down: the link is the home's, which still answers.
	if _, err := c.Get(page); err == nil {
		time.Sleep(3 * time.Second)
		if _, err := c.Get(page); err == nil {
			t.Error("o servidor da exportação continua de pé depois do download")
		}
	}
}
