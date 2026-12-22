package homepage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/instance"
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
	if err := s.startOp("", nil, func() { <-release; close(ended) }); err != nil {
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
	if err := s.startOp("", nil, func() { <-block }); err != nil {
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
	if err := s.startOp("", nil, func() { <-block2 }); err != nil {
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
	if !strings.Contains(body, "Fechar o terminal fecha o EnvGuard") || strings.Contains(body, "Fechar esta janela") {
		t.Fatal("fora da janela, o rodapé deveria falar do terminal")
	}
	s.SetInWindow(true)
	body, _ = do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "Fechar esta janela fecha o EnvGuard") || strings.Contains(body, "Fechar o terminal") {
		t.Fatal("na janela, o rodapé deveria falar da janela")
	}
	if !strings.Contains(body, ">Fechar o EnvGuard</button>") {
		t.Fatal("na janela, o menu não tem Fechar o EnvGuard")
	}
}

// fakeApproval serves the status of an approval page (/a/<id>/estado), as
// the release package does; waiting says whether it still waits.
func fakeApproval(t *testing.T, waiting *atomic.Bool) (string, func()) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/a/0abc/estado", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if waiting.Load() {
			_, _ = io.WriteString(w, `{"esperando":true}`)
		} else {
			_, _ = io.WriteString(w, `{"esperando":false}`)
		}
	})
	srv := httptest.NewServer(mux)
	return srv.URL + "/a/0abc", srv.Close
}

// Achados de QA 29, 62, 76, 98 e 129: an operation left open (approval not
// decided, editor or export page abandoned) no longer locks the home without
// a way out. Every page says what is open and until when, links back to it
// (the approval, or the editor once approved) and offers "Cancelar essa
// operação", which ends the action's context: nothing is released and its
// end shows nothing. Then the home takes another action at once.
func TestHomeOpenOperation(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	var waiting atomic.Bool
	waiting.Store(true)
	page, closeApproval := fakeApproval(t, &waiting)
	defer closeApproval()
	ended := make(chan error, 1)
	s.Edit = func(w *Window, file, key string) (string, error) {
		if !w.Open(page) {
			t.Error("a home não aceitou a página de aprovação")
		}
		<-w.Context().Done()
		ended <- w.Context().Err()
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

	// Waiting for the approval: the link goes back to the approval page.
	b, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	for _, want := range []string{"Operação aberta: editar api-pagamentos · .env.enc", "esperando a aprovação", "se encerra sozinha até cerca de", `href="` + page + `"`, "Voltar à operação aberta", "Cancelar essa operação", `name="pagina" value="/cofre"`} {
		if !strings.Contains(b, want) {
			t.Fatalf("aviso da operação aberta sem %q", want)
		}
	}
	// Another action: the error says what to do, with the notice above.
	resp, _ = http.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
	eb, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(eb), "Ainda há outra operação aberta") || !strings.Contains(string(eb), "Cancelar essa operação") {
		t.Fatalf("clique com operação aberta: %d", resp.StatusCode)
	}

	// Approved: the link goes to the editor, at /e/ of the same address.
	waiting.Store(false)
	b, _ = do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	editor := strings.Replace(page, "/a/", "/e/", 1)
	if !strings.Contains(b, "já aprovada") || !strings.Contains(b, `href="`+editor+`"`) {
		t.Fatal("aviso sem o link do editor depois de aprovado")
	}

	// Cancelar: the action's context ends, the page comes back (303) with the
	// notice, and the action's error does not show.
	resp, err = c.PostForm(u+"/operacao/cancelar", url.Values{"csrf": {csrf}, "pagina": {"/cofre"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	hu, _ := url.Parse(u)
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), hu.Path+"/cofre?aviso=") {
		t.Fatalf("cancelar = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	select {
	case err := <-ended:
		if err != context.Canceled {
			t.Fatalf("contexto da ação: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a ação não recebeu o cancelamento")
	}
	b, _ = do(t, http.MethodGet, u+resp.Header.Get("Location")[len(hu.Path):], http.StatusOK)
	// Already approved (achado novo 5): the editor showed the values, so
	// the notice does not say that nothing was released.
	if !strings.Contains(b, `<div class="ok-msg">Editor fechado`) || strings.Contains(b, "Operação aberta") || strings.Contains(b, "não foi concluída") {
		t.Fatalf("depois de cancelar: sem o aviso, ou com a operação ainda aberta: %s", regexp.MustCompile(`(?s)<main>.{0,600}`).FindString(b))
	}
	if b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); strings.Contains(b, "não foi concluída") {
		t.Fatal("o fim da operação cancelada apareceu depois")
	}
	// The home takes another action.
	s.Edit = func(w *Window, file, key string) (string, error) { return "Salvo.", nil }
	if b := postFollow(t, u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}}); !strings.Contains(b, "Salvo.") {
		t.Fatal("a home não aceitou outra ação depois de cancelar")
	}
}

// An action that does not stop when cancelled no longer holds the home: it
// is freed after cancelWait, and the late end of the action shows nothing.
func TestHomeCancelFreesStuckAction(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	defer func(d time.Duration) { cancelWait = d }(cancelWait)
	cancelWait = 50 * time.Millisecond
	release := make(chan struct{})
	s.Edit = func(w *Window, file, key string) (string, error) {
		w.Open("http://127.0.0.1:1/a/0abc")
		<-release // ignores the context
		return "Salvo depois.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, _ := c.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
	resp.Body.Close()
	if b := postFollow(t, u+"/operacao/cancelar", url.Values{"csrf": {csrf}, "pagina": {"/projetos"}}); !strings.Contains(b, "O EnvGuard foi liberado") {
		t.Fatal("cancelar não liberou a home")
	}
	s.mu.Lock()
	busy := s.busy
	s.mu.Unlock()
	if busy {
		t.Fatal("a home continua ocupada depois de cancelar")
	}
	close(release)
	time.Sleep(50 * time.Millisecond)
	if b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); strings.Contains(b, "Salvo depois.") {
		t.Fatal("o resultado da operação cancelada apareceu")
	}
}

// postFollow posts form and follows the redirect, as a browser does.
func postFollow(t *testing.T, u string, form url.Values) string {
	t.Helper()
	resp, err := http.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// T168 (doc 06 §30.6): sem terminal nem janela, o rodapé mostra "Encerrar a
// home"; o POST precisa do token, espera a operação em andamento e encerra;
// com terminal, o rodapé não muda e a rota não existe.
func TestT168QuitHome(t *testing.T) {
	s, _, _ := setup(t)
	s.NoTerminal = true
	// The test installation (§23): the page names its own command.
	restoreInstance := instance.SetForTest(true)
	urls := make(chan string, 1)
	s.Out = io.Discard
	s.OpenBrowser = func(u string) error { urls <- u; return nil }
	returned := make(chan struct{})
	go func() { _ = s.Run(context.Background()); close(returned) }()
	var u string
	select {
	case u = <-urls:
	case <-time.After(5 * time.Second):
		t.Fatal("servidor não abriu")
	}
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "127.0.0.1 · encerra às") || !strings.Contains(body, `/encerrar" style`) || !strings.Contains(body, ">Fechar o EnvGuard</button>") || strings.Contains(body, "Fechar o terminal") {
		t.Fatalf("rodapé sem terminal: %s", body)
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	release := make(chan struct{})
	ended := make(chan struct{})
	if err := s.startOp("", nil, func() { <-release; close(ended) }); err != nil {
		t.Fatal(err)
	}
	resp, err := http.PostForm(u+"/encerrar", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("sem token = %d", resp.StatusCode)
	}
	resp, err = http.PostForm(u+"/encerrar", url.Values{"csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), "O EnvGuard foi fechado") || !strings.Contains(string(page), "Para abrir de novo: <code>envguard-rc</code>") {
		t.Fatalf("resposta do Encerrar (%d): %s", resp.StatusCode, page)
	}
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
	restoreInstance()

	// With a terminal: the footer of today, and Fechar o EnvGuard too (achado
	// do autor no teste da rc.10).
	s2, _, _ := setup(t)
	u2, stop := serve(t, s2)
	defer stop()
	body, _ = do(t, http.MethodGet, u2+"/projetos", http.StatusOK)
	if !strings.Contains(body, ">Fechar o EnvGuard</button>") || !strings.Contains(body, "Fechar o terminal fecha o EnvGuard") {
		t.Fatal("com terminal, o menu não tem Fechar o EnvGuard")
	}
	csrf = csrfRe.FindStringSubmatch(body)[1]
	resp, err = http.PostForm(u2+"/encerrar", url.Values{"csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Encerrar com terminal = %d", resp.StatusCode)
	}
}
