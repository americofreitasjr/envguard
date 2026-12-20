package cli

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// T156 (doc 06 §29.2) com o App de verdade: Excluir, começado na home, leva a
// mesma janela à aprovação (sem abrir janela), que tem só "Negar e voltar";
// depois de aprovar, a página volta à home, que mostra o resultado. Negar
// volta com "Negado." e não exclui.
func TestDeleteFromHomeSameWindow(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_delete_window_5d1b")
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
		AuditPath:   app.auditPath(),
		Status:      app.homeStatus,
		Delete:      app.deleteFiles,
		DeleteInfo:  app.deleteInfo,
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
		code, body := post(t, c, home+"/excluir", url.Values{"csrf": {csrf}, "f": {enc}, "um": {"1"}, "volta": {"http://evil.example/"}})
		m := goRefresh.FindStringSubmatch(body)
		if code != http.StatusOK || m == nil {
			t.Fatalf("Excluir não levou à aprovação (%d): %s", code, body)
		}
		return html.UnescapeString(m[1])
	}
	result := func() string {
		t.Helper()
		resp, err := c.Get(back)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		body, _ := getPage(t, c, home+"/projetos")
		return body
	}

	approval := toApproval()
	page, apCSRF := getPage(t, c, approval)
	if !strings.Contains(page, ">Negar e voltar</button>") || strings.Contains(page, "Voltar para a home (sem aprovar)") || !strings.Contains(page, `data-volta="`+back+`"`) || !strings.Contains(page, `data-nada="Nada foi excluído."`) {
		t.Fatal("a aprovação da exclusão não é a da janela da home")
	}
	_, body := post(t, c, approval+"/deny", url.Values{"csrf": {apCSRF}})
	if !strings.Contains(body, "Nada foi excluído.") {
		t.Errorf("negar a exclusão: %s", body)
	}
	if b := result(); !strings.Contains(b, "Negado.") {
		t.Fatal("a home não mostrou Negado.")
	}
	if _, err := os.Stat(enc); err != nil {
		t.Fatal("excluiu depois de negar")
	}

	approval = toApproval()
	_, apCSRF = getPage(t, c, approval)
	code, _ := totp.Code(noticeTestSecret, time.Now())
	if st, body := post(t, c, approval+"/approve", url.Values{"csrf": {apCSRF}, "code": {code}}); st != http.StatusOK || !strings.Contains(body, back) {
		t.Fatalf("aprovar: %d %s", st, body)
	}
	if b := result(); !strings.Contains(b, "Arquivo excluído.") {
		t.Fatal("a home não mostrou o resultado da exclusão")
	}
	if _, err := os.Stat(enc); !os.IsNotExist(err) {
		t.Fatal("o arquivo não foi excluído")
	}
}

// T156 (doc 06 §29.2): Atualizar still opens its approval in a window of its
// own, and the home learns that page (OwnWindow) for "Voltar à operação
// aberta"; the page still opens.
func TestOwnWindowLearnsApprovalPage(t *testing.T) {
	var own, opened []string
	a := &App{
		ownWindow:   func(u string) { own = append(own, u) },
		OpenBrowser: func(u string) error { opened = append(opened, u); return nil },
	}
	const page = "http://127.0.0.1:41234/a/0abc"
	if err := a.openPage(page); err != nil {
		t.Fatal(err)
	}
	if len(own) != 1 || own[0] != page || len(opened) != 1 || opened[0] != page {
		t.Fatalf("own=%v opened=%v", own, opened)
	}
}
