package homepage

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// T162 (doc 06 §29.8): once approved, the notice of the open operation shows
// when the editor really closes, as the editor told it (Window.SetDeadline,
// at its opening and at each "Mais 10 minutos"), not approval + 10 minutes.
func TestOpenOperationUsesEditorDeadline(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	var waiting atomic.Bool
	waiting.Store(true)
	page, closeApproval := fakeApproval(t, &waiting)
	defer closeApproval()
	deadline := time.Now().Add(33 * time.Minute)
	s.Edit = func(w *Window, file, key string) (string, error) {
		w.Open(page)
		w.SetDeadline(deadline)
		<-w.Context().Done()
		return "", errors.New("context canceled")
	}
	u, stop := serve(t, s)
	defer stop()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := c.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waiting.Store(false)
	b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(b, "já aprovada") || !strings.Contains(b, "até cerca de "+deadline.Format("15:04")) {
		t.Fatal("o aviso não usa o prazo do editor")
	}
	resp, err = c.PostForm(u+"/operacao/cancelar", url.Values{"csrf": {csrf}, "pagina": {"/projetos"}})
	if err == nil {
		resp.Body.Close()
	}
}

// T156 e T157 (doc 06 §29.2, §29.3): Configuração, Excluir, Desinstalar e
// Regravar lend the home's window: the click goes to the approval in the same
// window (no window of its own), each takes the lock of the home, the notice
// names the operation and offers "Voltar à operação aberta" and Cancelar,
// which ends the action's context without approving anything.
func TestHomeOperationsLendWindow(t *testing.T) {
	type op struct {
		path, page, what string
		form             url.Values
	}
	s, dir, _ := setup(t)
	api := filepath.Join(dir, "api-pagamentos", ".env.enc")
	s.Scan = []string{filepath.Join(dir, "varrer")}
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	reg := s.Registry
	s.Registry = func() RegView {
		v := RegView{}
		if reg != nil {
			v = reg()
		}
		v.Tampered = true
		return v
	}
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "Linux"} }
	s.Uninstalled = func() string { return "" }
	var waiting atomic.Bool
	waiting.Store(true)
	page, closeApproval := fakeApproval(t, &waiting)
	defer closeApproval()
	ended := make(chan error, 1)
	lent := func(w *Window) (string, error) {
		if !w.Open(page) {
			t.Error("a home não aceitou a página de aprovação")
		}
		<-w.Context().Done()
		ended <- w.Context().Err()
		return "", errors.New("context canceled")
	}
	s.SetWindow = func(w *Window, _ int) (string, error) { return lent(w) }
	s.PasskeyAdd = func(w *Window, _, _ string) (string, error) { return lent(w) }
	s.PasskeyRemove = func(w *Window, _ string) (string, error) { return lent(w) }
	s.NewRecovery = func(w *Window, _ string) (string, error) { return lent(w) }
	s.IncludeRecovery = lent
	s.Delete = func(w *Window, _ []string) (string, error) { return lent(w) }
	s.Resign = lent
	s.UninstallRun = func(w *Window, _, _ bool) error { _, _ = lent(w); return nil }
	u, stop := serve(t, s)
	defer stop()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	for _, o := range []op{
		{"/config/intervalo", "/configuracao", "trocar o intervalo sem novo código", url.Values{"segundos": {"300"}}},
		{"/config/passkey/cadastrar", "/configuracao", "cadastrar uma passkey", url.Values{"tipo": {"celular"}}},
		{"/config/passkey/remover", "/configuracao", "remover uma passkey", url.Values{"id": {"AQ"}}},
		{"/config/recuperacao", "/configuracao", "criar a chave de recuperação", url.Values{}},
		{"/config/incluir-recuperacao", "/configuracao", "incluir a chave de recuperação no cofre", url.Values{}},
		{"/excluir", "/projetos", "excluir 1 arquivo", url.Values{"f": {api}, "um": {"1"}}},
		{"/projetos/regravar", "/projetos", "gravar de novo as pastas deste computador", url.Values{}},
		{"/desinstalar/remover", "/desinstalar", "desinstalar o EnvGuard", url.Values{"modo": {"programa"}}},
	} {
		o.form.Set("csrf", csrf)
		resp, err := c.PostForm(u+o.path, o.form)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `content="0;url=`+page+`"`) || strings.Contains(string(b), "nova janela") {
			t.Fatalf("%s: não levou a mesma janela à aprovação (%d): %s", o.path, resp.StatusCode, b)
		}
		b2, _ := do(t, http.MethodGet, u+o.page, http.StatusOK)
		for _, want := range []string{"Operação aberta: " + o.what, "Voltar à operação aberta", "Cancelar essa operação"} {
			if !strings.Contains(b2, want) {
				t.Errorf("%s: aviso sem %q", o.path, want)
			}
		}
		// The lock: another action waits.
		resp, _ = http.PostForm(u+"/config/intervalo", url.Values{"csrf": {csrf}, "segundos": {"900"}})
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: outra ação com a operação aberta = %d", o.path, resp.StatusCode)
		}
		resp, err = c.PostForm(u+"/operacao/cancelar", url.Values{"csrf": {csrf}, "pagina": {o.page}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		select {
		case <-ended:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: Cancelar não encerrou a ação", o.path)
		}
		b3, _ := do(t, http.MethodGet, u+o.page, http.StatusOK)
		if strings.Contains(b3, "Operação aberta") {
			t.Fatalf("%s: a operação continuou aberta depois de Cancelar", o.path)
		}
	}
}
