package homepage

import (
	"errors"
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
