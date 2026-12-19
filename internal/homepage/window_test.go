package homepage

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/webui"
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

// A click abandoned by the browser (another page of the menu, reload) ends
// the loan: the approval that comes later opens in a window of its own, a
// page already handed but never shown opens on its own too, and the home
// takes other actions once this one ends.
func TestHomeWindowAbandonedClick(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	const page = "http://127.0.0.1:41001/a/abandonada"
	release := make(chan struct{})
	took := make(chan bool, 1)
	s.Edit = func(w *Window, file, key string) (string, error) {
		<-release
		took <- w.Open(page)
		return "", nil
	}
	u, stop := serve(t, s)
	defer stop()
	opened := make(chan string, 2)
	s.OpenBrowser = func(u string) error { opened <- u; return nil }
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u+"/editar", strings.NewReader(url.Values{"csrf": {csrf}, "editar": {enc}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("o clique não foi abandonado")
	}
	time.Sleep(100 * time.Millisecond) // the home sees the abandoned click
	close(release)
	if <-took {
		t.Fatal("a aprovação foi para a janela de um clique abandonado")
	}
	// The action is over: another click is not "outra operação".
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		busy := s.busy
		s.mu.Unlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a home ficou ocupada")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A page handed but never shown: it opens on its own, without way back.
	w := newWindow("http://127.0.0.1:1/h/x/volta")
	if !w.Open(page) {
		t.Fatal("Open")
	}
	s.abandon(w)
	select {
	case got := <-opened:
		if got != page {
			t.Fatalf("abriu %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("a página entregue não abriu na própria janela")
	}
	if w.Back(page) != "" || w.Handed() != "" || w.Open(page) {
		t.Fatal("a janela continuou emprestada depois do clique abandonado")
	}
}

// The Gravando… of the home does not release the form before the home stops
// waiting for the approval page (doc 06 §27.3).
func TestGravandoOutlastsApprovalWait(t *testing.T) {
	m := regexp.MustCompile(`var LIMITE = (\d+);`).FindStringSubmatch(string(webui.Script()))
	if m == nil {
		t.Fatal("LIMITE do Gravando… não encontrado")
	}
	ms, _ := strconv.Atoi(m[1])
	if time.Duration(ms)*time.Millisecond <= approvalWait {
		t.Fatalf("Gravando… solta em %d ms, antes da espera da aprovação (%v)", ms, approvalWait)
	}
}

// Closing the home (its window closed, --fechar, the time limit) waits for
// the action in progress, which may be recifrando the vault after the
// approval; up to ActionWait. Ctrl+C still closes at once.
func TestHomeCloseWaitsForAction(t *testing.T) {
	// serve's Run ends when its ctx is cancelled; here Stop closes it.
	s, _, _ := setup(t)
	stopCh := make(chan struct{})
	s.Stop = stopCh
	s.Out = io.Discard
	s.OpenBrowser = func(string) error { return nil }
	release := make(chan struct{})
	ended := make(chan struct{})
	if err := s.start(func() { <-release; close(ended) }); err != nil {
		t.Fatal(err)
	}
	returned := make(chan struct{})
	go func() { _ = s.Run(context.Background()); close(returned) }()
	close(stopCh)
	select {
	case <-returned:
		t.Fatal("a home encerrou no meio da operação")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("a home não encerrou depois da operação")
	}
	<-ended

	// An action that does not end: the home closes after ActionWait.
	s, _, _ = setup(t)
	stopCh = make(chan struct{})
	s.Stop, s.ActionWait, s.Out = stopCh, 50*time.Millisecond, io.Discard
	s.OpenBrowser = func(string) error { return nil }
	block := make(chan struct{})
	defer close(block)
	if err := s.start(func() { <-block }); err != nil {
		t.Fatal(err)
	}
	returned = make(chan struct{})
	go func() { _ = s.Run(context.Background()); close(returned) }()
	close(stopCh)
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("a home ficou presa numa operação que não termina")
	}

	// Ctrl+C: at once.
	s, _, _ = setup(t)
	s.Out = io.Discard
	s.OpenBrowser = func(string) error { return nil }
	block2 := make(chan struct{})
	defer close(block2)
	if err := s.start(func() { <-block2 }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	returned = make(chan struct{})
	go func() { _ = s.Run(ctx); close(returned) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("Ctrl+C esperou a operação")
	}
}

// SetExpires moves the time the home closes by itself and the time on the
// page (doc 06 §27.7): the home in the application window grows once the
// window shows; a shorter time closes it sooner.
func TestHomeSetExpires(t *testing.T) {
	s, _, _ := setup(t)
	s.Timeout = time.Hour
	u, stop := serve(t, s)
	defer stop()
	at := time.Now().Add(12 * time.Hour)
	s.SetExpires(at)
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(body, at.Format("15:04")) {
		t.Fatalf("a página não mostra a hora nova %s", at.Format("15:04"))
	}

	s2, _, _ := setup(t)
	s2.Timeout = time.Hour
	s2.Out = io.Discard
	s2.OpenBrowser = func(string) error { return nil }
	returned := make(chan struct{})
	go func() { _ = s2.Run(context.Background()); close(returned) }()
	time.Sleep(50 * time.Millisecond)
	s2.SetExpires(time.Now().Add(50 * time.Millisecond))
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("a home não encerrou na hora nova")
	}
}

// In the application window it follows, the side bar says that closing the
// window closes the home; elsewhere, the time and the terminal (doc 06 §27.7).
func TestFooterInWindow(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "Fechar o terminal encerra a home") || strings.Contains(body, "Fechar esta janela") {
		t.Fatal("fora da janela, o rodapé deveria falar do terminal")
	}
	s.SetInWindow(true)
	body, _ = do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "Fechar esta janela encerra a home") || strings.Contains(body, "Fechar o terminal") {
		t.Fatal("na janela, o rodapé deveria falar da janela")
	}
}
