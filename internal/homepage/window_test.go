package homepage

import (
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T117 (doc 06 §27.3, home): an action that hands its approval page gets, as
// the answer to the click, the page that takes the same window there (meta
// refresh and a link, never a redirect of the form to another port); the home
// opens no window for it (only the action could). The way back is the home's /volta, fixed by the
// home: a "volta" in the request changes nothing. /volta waits for the action
// and shows its result once; a page the action hands meanwhile (the login
// after the passkey page) goes to the same window; once the action is over,
// the window is no longer lent and later pages open on their own.
func TestHomeLendsItsWindow(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	const page1, page2 = "http://127.0.0.1:41001/a/primeira", "http://localhost:41002/a/login"
	wins := make(chan *Window, 1)
	decided := make(chan string)
	s.Edit = func(w *Window, file, key string) (string, error) {
		wins <- w
		if w.Open("https://evil.example/a/x") {
			t.Error("aceitou uma página que não é deste computador")
		}
		if !w.Open(page1) {
			t.Error("a home não aceitou a página de aprovação")
		}
		if next := <-decided; next != "" {
			if !w.Open(next) {
				t.Error("a home não aceitou a página do login")
			}
			<-decided
		}
		return "Negado.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := c.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}, "volta": {"http://evil.example/"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Location") != "" ||
		!strings.Contains(string(b), `<meta http-equiv="refresh" content="0;url=`+page1+`">`) || !strings.Contains(string(b), `href="`+page1+`"`) {
		t.Fatalf("Editar não levou a janela à aprovação (%d): %s", resp.StatusCode, b)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") || strings.Contains(csp, "navigate-to") {
		t.Fatalf("CSP: %s", csp)
	}
	w := <-wins
	if got := w.Back(page1); got != u+"/volta" {
		t.Fatalf("volta = %q, esperado %q", got, u+"/volta")
	}
	if w.Back("http://127.0.0.1:41001/a/outra") != "" || w.Handed() != u+"/volta" {
		t.Fatal("volta para uma página que não veio para a janela da home")
	}
	// Busy: one action at a time.
	if b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); strings.Contains(b, "Negado.") {
		t.Fatal("resultado antes do fim")
	}

	// The passkey page sent the person to the login: /volta takes it to the
	// same window.
	go func() { decided <- page2 }()
	r2, _ := c.Get(u + "/volta")
	b2, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if !strings.Contains(string(b2), `content="0;url=`+page2+`"`) || w.Back(page2) != u+"/volta" {
		t.Fatalf("/volta não levou ao login: %s", b2)
	}
	// Negar: /volta waits for the action and shows "Negado." once, on Projetos.
	go func() { decided <- "" }()
	r3, _ := c.Get(u + "/volta")
	r3.Body.Close()
	hu, _ := url.Parse(u)
	if r3.StatusCode != http.StatusSeeOther || r3.Header.Get("Location") != hu.Path+"/projetos" {
		t.Fatalf("volta = %d %s", r3.StatusCode, r3.Header.Get("Location"))
	}
	if b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); !strings.Contains(b, "Negado.") {
		t.Fatal("a home não mostrou Negado.")
	}
	if b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); strings.Contains(b, "Negado.") {
		t.Fatal("o resultado aparece mais de uma vez")
	}
	if w.Open("http://127.0.0.1:41003/a/depois") {
		t.Fatal("a janela continua emprestada depois do fim da ação")
	}
	do(t, http.MethodPost, u+"/volta", http.StatusMethodNotAllowed)
}

// When the approval page does not come in time, the click answers as before
// ("nova janela") and the page, when it comes, opens on its own.
func TestHomeWindowTimeout(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	defer func(d time.Duration) { approvalWait = d }(approvalWait)
	approvalWait = 50 * time.Millisecond
	late := make(chan bool, 1)
	s.Edit = func(w *Window, file, key string) (string, error) {
		time.Sleep(150 * time.Millisecond)
		late <- w.Open("http://127.0.0.1:41001/a/tarde")
		return "", nil
	}
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := http.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "nova janela") {
		t.Fatalf("sem o aviso da nova janela: %s", b)
	}
	if <-late {
		t.Fatal("a página atrasada foi para a janela da home")
	}
}
