package editor

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

type editorServer struct {
	t    *testing.T
	s    *Session
	srv  *httptest.Server
	done <-chan error
}

// startEditor serves s under /e/x, as the release does after the approval.
func startEditor(t *testing.T, ctx context.Context, s *Session) *editorServer {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	path, done, err := s.Continue(ctx, nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/e/x" {
		t.Fatalf("caminho = %q", path)
	}
	return &editorServer{t: t, s: s, srv: srv, done: done}
}

func (e *editorServer) do(method, p string, form url.Values) (int, string, http.Header) {
	e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, e.srv.URL+"/e/x"+p, body)
	if err != nil {
		e.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func (e *editorServer) wait() error {
	e.t.Helper()
	select {
	case err := <-e.done:
		return err
	case <-time.After(5 * time.Second):
		e.t.Fatal("a edição não terminou")
		return nil
	}
}

const twoVars = "A=ENVGUARD_CANARY_gd_a\nB=ENVGUARD_CANARY_gd_b\n"

func sameForm(csrf string) url.Values {
	return url.Values{
		"csrf": {csrf},
		"o0":   {"A"}, "k0": {"A"}, "v0": {"ENVGUARD_CANARY_gd_a"},
		"o1": {"B"}, "k1": {"B"}, "v1": {"ENVGUARD_CANARY_gd_b"},
	}
}

// The page is served only by GET, with the CSP of the editor; the actions
// only by POST with the token of this page.
func TestEditorMethodsAndToken(t *testing.T) {
	s, _ := encSession(t, twoVars)
	s.Save = func([]byte, Changes) error { t.Error("salvou sem token"); return nil }
	e := startEditor(t, context.Background(), s)
	code, page, h := e.do(http.MethodGet, "", nil)
	if code != http.StatusOK || h.Get("Content-Security-Policy") != ScriptCSP() || !strings.Contains(h.Get("Content-Type"), "text/html") {
		t.Fatalf("GET: %d %q", code, h)
	}
	if !strings.Contains(page, `name="csrf" value="`+s.csrf+`"`) {
		t.Error("a página não traz o token")
	}
	if code, _, _ := e.do(http.MethodPost, "", url.Values{}); code != http.StatusMethodNotAllowed {
		t.Errorf("POST na página: %d", code)
	}
	for _, p := range []string{"/save", "/cancel"} {
		if code, _, _ := e.do(http.MethodGet, p, nil); code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", p, code)
		}
		for _, tok := range badTokens(s.csrf) {
			f := sameForm(tok)
			f.Set("v0", "ENVGUARD_CANARY_gd_novo")
			if code, _, _ := e.do(http.MethodPost, p, f); code != http.StatusForbidden {
				t.Errorf("POST %s com token %q: %d", p, tok, code)
			}
		}
	}
	// Export is not offered without Session.Export.
	if code, _, _ := e.do(http.MethodPost, "/exportar", url.Values{"csrf": {s.csrf}}); code != http.StatusNotFound {
		t.Errorf("exportar sem Export: %d", code)
	}
	if strings.Contains(page, `action="/e/x/exportar"`) {
		t.Error("a página oferece exportar sem Export")
	}
}

// A save with changes calls Save once with the new content and names only,
// shows the names on the result page (never a value), and ends the edit.
func TestEditorSaveFlow(t *testing.T) {
	s, id := encSession(t, twoVars)
	var saved []byte
	var got Changes
	calls := 0
	s.Save = func(data []byte, ch Changes) error { calls++; saved, got = data, ch; return nil }
	e := startEditor(t, context.Background(), s)
	f := sameForm(s.csrf)
	f.Set("v0", "ENVGUARD_CANARY_gd_novo")
	f.Set("d1", "1")
	f.Set("nk0", "C")
	f.Set("nv0", "ENVGUARD_CANARY_gd_c")
	code, page, _ := e.do(http.MethodPost, "/save", f)
	if code != http.StatusOK || !strings.Contains(page, "Alterações salvas no .env.enc") {
		t.Fatalf("salvar: %d %s", code, page)
	}
	if strings.Contains(page, "ENVGUARD_CANARY") {
		t.Error("a página do resultado mostra um valor")
	}
	for _, want := range []string{">Alterada</span><span class=\"v\">A<", ">Nova</span><span class=\"v\">C<", ">Removida</span><span class=\"v\">B<"} {
		if !strings.Contains(page, want) {
			t.Errorf("resultado sem %q", want)
		}
	}
	if err := e.wait(); err != nil {
		t.Fatalf("done = %v", err)
	}
	if calls != 1 || strings.Join(got.Changed, ",") != "A" || strings.Join(got.Added, ",") != "C" || strings.Join(got.Removed, ",") != "B" {
		t.Fatalf("Save: %d chamadas, %+v", calls, got)
	}
	fl, err := envfile.ParseEnc(saved)
	if err != nil {
		t.Fatal(err)
	}
	kvs, err := fl.DecryptAll(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(kvs) != 2 || kvs[0] != (envfile.KV{Key: "A", Value: "ENVGUARD_CANARY_gd_novo"}) || kvs[1] != (envfile.KV{Key: "C", Value: "ENVGUARD_CANARY_gd_c"}) {
		t.Fatalf("conteúdo salvo: %+v", kvs)
	}
	if strings.Contains(string(saved), "ENVGUARD_CANARY") {
		t.Fatal("valor em texto puro no arquivo salvo")
	}
	// After the end, nothing else is accepted.
	if code, _, _ := e.do(http.MethodPost, "/save", f); code != http.StatusGone {
		t.Errorf("salvar de novo: %d", code)
	}
	if calls != 1 {
		t.Error("salvou duas vezes")
	}
}

// Saving with nothing changed does not call Save.
func TestEditorSaveNothingChanged(t *testing.T) {
	s, _ := encSession(t, twoVars)
	s.Save = func([]byte, Changes) error { t.Error("Save sem alteração"); return nil }
	e := startEditor(t, context.Background(), s)
	code, page, _ := e.do(http.MethodPost, "/save", sameForm(s.csrf))
	if code != http.StatusOK || !strings.Contains(page, "Nada alterado") || !strings.Contains(page, "Nenhuma alteração. Pode fechar esta janela.") {
		t.Fatalf("%d %s", code, page)
	}
	if err := e.wait(); err != nil {
		t.Fatalf("done = %v", err)
	}
}

// A failed Save says so with the reason, ends the edit with that error and
// shows no value.
func TestEditorSaveFails(t *testing.T) {
	s, _ := encSession(t, twoVars)
	boom := errors.New("o arquivo mudou enquanto a edição estava aberta")
	s.Save = func([]byte, Changes) error { return boom }
	e := startEditor(t, context.Background(), s)
	f := sameForm(s.csrf)
	f.Set("v1", "ENVGUARD_CANARY_gd_outro")
	code, page, _ := e.do(http.MethodPost, "/save", f)
	if code != http.StatusOK || !strings.Contains(page, "Não foi salvo") || !strings.Contains(page, "Não foi salvo: "+boom.Error()) || strings.Contains(page, "ENVGUARD_CANARY") {
		t.Fatalf("%d %s", code, page)
	}
	if err := e.wait(); !errors.Is(err, boom) {
		t.Fatalf("done = %v", err)
	}
}

func TestEditorCancel(t *testing.T) {
	s, _ := encSession(t, twoVars)
	s.Save = func([]byte, Changes) error { t.Error("Save no cancelar"); return nil }
	e := startEditor(t, context.Background(), s)
	code, page, _ := e.do(http.MethodPost, "/cancel", url.Values{"csrf": {s.csrf}})
	if code != http.StatusOK || !strings.Contains(page, "Edição cancelada") || !strings.Contains(page, "Nada foi alterado. Pode fechar esta janela.") {
		t.Fatalf("%d %s", code, page)
	}
	if err := e.wait(); !errors.Is(err, ErrCancelled) {
		t.Fatalf("done = %v", err)
	}
	if code, _, _ := e.do(http.MethodGet, "", nil); code != http.StatusGone {
		t.Errorf("página depois de cancelar: %d", code)
	}
}

// The request that ends (Ctrl+C, the release closing) ends the edit.
func TestEditorContextEnds(t *testing.T) {
	s, _ := encSession(t, twoVars)
	ctx, cancel := context.WithCancel(context.Background())
	e := startEditor(t, ctx, s)
	cancel()
	if err := e.wait(); !errors.Is(err, context.Canceled) {
		t.Fatalf("done = %v", err)
	}
}

// Wrong forms are refused with a message that names the variable (never
// its value), the page comes back with the error and the edit goes on.
func TestEditorFormErrors(t *testing.T) {
	s, _ := encSession(t, twoVars)
	saved := false
	s.Save = func([]byte, Changes) error { saved = true; return nil }
	e := startEditor(t, context.Background(), s)
	cases := []struct {
		name string
		edit func(url.Values)
		want string
	}{
		{"linha trocada", func(f url.Values) { f.Set("o0", "OUTRA") }, "formulário inconsistente; recarregue a página"},
		{"linha faltando", func(f url.Values) { f.Del("o1") }, "formulário inconsistente; recarregue a página"},
		{"nome vazio", func(f url.Values) { f.Set("k0", "  ") }, "o nome da variável A não pode ficar vazio (marque remover)"},
		{"nome inválido", func(f url.Values) { f.Set("k0", "1-A") }, "nome de variável inválido"},
		{"nova sem nome", func(f url.Values) { f.Set("nv3", "ENVGUARD_CANARY_gd_sem_nome") }, "uma variável nova está sem nome"},
		{"nova repetida", func(f url.Values) { f.Set("nk0", "B"); f.Set("nv0", "x") }, "a variável B já existe"},
		{"duas novas iguais", func(f url.Values) { f.Set("nk0", "C"); f.Set("nk1", "C") }, "a variável C já existe"},
		{"nova inválida", func(f url.Values) { f.Set("nk0", "C D") }, "nome de variável inválido"},
	}
	for _, c := range cases {
		f := sameForm(s.csrf)
		c.edit(f)
		code, page, h := e.do(http.MethodPost, "/save", f)
		if code != http.StatusBadRequest || !strings.Contains(page, `<div class="err-msg">`) || !strings.Contains(page, c.want) {
			t.Errorf("%s: %d, sem %q", c.name, code, c.want)
			continue
		}
		if h.Get("Content-Security-Policy") != ScriptCSP() {
			t.Errorf("%s: página de erro sem CSP", c.name)
		}
		if strings.Contains(page, "ENVGUARD_CANARY_gd_sem_nome") {
			t.Errorf("%s: o erro mostra o valor da variável nova", c.name)
		}
	}
	if saved {
		t.Error("salvou um formulário com erro")
	}
	// The edit goes on: a good save still works.
	f := sameForm(s.csrf)
	f.Set("v0", "ENVGUARD_CANARY_gd_ok")
	if code, _, _ := e.do(http.MethodPost, "/save", f); code != http.StatusOK || !saved {
		t.Errorf("salvar depois dos erros: %d %v", code, saved)
	}
}

// More than MaxNewRows new variables are ignored past the limit (the page
// never sends more), never an error that loses the edit.
func TestEditorNewRowsLimit(t *testing.T) {
	s, _ := encSession(t, "A=ENVGUARD_CANARY_lim\n")
	f := url.Values{"o0": {"A"}, "k0": {"A"}, "v0": {"ENVGUARD_CANARY_lim"}}
	f.Set("nk"+strconv.Itoa(MaxNewRows-1), "ULTIMA")
	f.Set("nk"+strconv.Itoa(MaxNewRows), "ALEM")
	_, ch, err := s.apply(postForm(f))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ch.Added, ",") != "ULTIMA" {
		t.Errorf("novas: %v", ch.Added)
	}
}

// Export from the editor: the error stays on the editor page (409) and the
// edit goes on; a started export says the approval is separate.
func TestEditorExport(t *testing.T) {
	s, _ := encSession(t, twoVars)
	fail := true
	calls := 0
	s.Export = func() error {
		calls++
		if fail {
			return errors.New("já há uma exportação aberta")
		}
		return nil
	}
	e := startEditor(t, context.Background(), s)
	_, page, _ := e.do(http.MethodGet, "", nil)
	if !strings.Contains(page, `action="/e/x/exportar"`) {
		t.Error("a página não oferece exportar")
	}
	if code, _, _ := e.do(http.MethodGet, "/exportar", nil); code != http.StatusMethodNotAllowed || calls != 0 {
		t.Errorf("GET exportar: %d chamadas=%d", code, calls)
	}
	if code, _, _ := e.do(http.MethodPost, "/exportar", url.Values{"csrf": {"x"}}); code != http.StatusForbidden || calls != 0 {
		t.Errorf("exportar sem token: %d chamadas=%d", code, calls)
	}
	code, page, _ := e.do(http.MethodPost, "/exportar", url.Values{"csrf": {s.csrf}})
	if code != http.StatusConflict || !strings.Contains(page, "já há uma exportação aberta") {
		t.Errorf("exportar com erro: %d", code)
	}
	fail = false
	code, page, _ = e.do(http.MethodPost, "/exportar", url.Values{"csrf": {s.csrf}})
	if code != http.StatusOK || !strings.Contains(page, "Aprovar a edição não aprova a exportação") || !strings.Contains(page, `<div class="ok-msg">`) {
		t.Errorf("exportar: %d", code)
	}
	// The edit is still open.
	if code, _, _ := e.do(http.MethodGet, "", nil); code != http.StatusOK {
		t.Errorf("editor depois de exportar: %d", code)
	}
	select {
	case err := <-e.done:
		t.Fatalf("a exportação encerrou a edição: %v", err)
	default:
	}
}

// The CSP allows only the editor's script, by its hash, and nothing from
// outside.
func TestScriptCSP(t *testing.T) {
	sum := sha256.Sum256([]byte(pageJS))
	csp := ScriptCSP()
	for _, want := range []string{"default-src 'none'", "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP sem %q: %s", want, csp)
		}
	}
	for _, bad := range []string{"unsafe-eval", "http:", "https:", "*"} {
		if strings.Contains(strings.SplitN(csp, "script-src", 2)[1], bad) {
			t.Errorf("script-src com %q: %s", bad, csp)
		}
	}
}

// The result pages in the home's window: each message for the home.
func TestResultBackMessages(t *testing.T) {
	const home = "http://127.0.0.1:47613/h/x"
	for _, c := range []struct {
		p    resultPage
		want string
	}{
		{resultPage{Kind: "info", Title: "Nada alterado"}, "Nenhuma alteração."},
		{resultPage{Kind: "info", Title: "Edição cancelada"}, "Nada foi alterado."},
		{resultPage{Kind: "ok", Title: "Alterações salvas"}, "O EnvGuard mostra o mesmo resumo, só com nomes."},
		{expiredPage, "Nada foi salvo. Abra o editor de novo pelo EnvGuard."},
		{resultPage{Kind: "error", Title: "Não foi salvo", Message: "Não foi salvo: x"}, "Não foi salvo: x"},
	} {
		p := c.p
		p.back(home)
		if p.Message != c.want || p.Back != home {
			t.Errorf("%s: %q", c.p.Title, p.Message)
		}
	}
	if (Changes{}).Empty() != true || (Changes{Removed: []string{"A"}}).Empty() {
		t.Error("Changes.Empty")
	}
}

// Without recipients, a changed value cannot be encrypted: the error names
// the variable and nothing is saved.
func TestEditorApplyWithoutRecipients(t *testing.T) {
	s, _ := encSession(t, twoVars)
	s.Recips = []age.Recipient{}
	f := sameForm("")
	f.Set("v0", "ENVGUARD_CANARY_gd_semchave")
	_, _, err := s.apply(postForm(f))
	if err == nil || !strings.HasPrefix(err.Error(), "A: ") || strings.Contains(err.Error(), "ENVGUARD_CANARY") {
		t.Fatalf("sem destinatários: %v", err)
	}
}

// badTokens are tokens that must never pass: empty, short, all zeros, a
// prefix of the right one, the right one plus a character, and the right
// one with only the last character changed.
func badTokens(csrf string) []string {
	last := csrf[len(csrf)-1]
	other := byte('0')
	if last == other {
		other = '1'
	}
	return []string{"", "0", strings.Repeat("0", len(csrf)), csrf[:len(csrf)-1], csrf[:8], csrf + "0", csrf[:len(csrf)-1] + string(other)}
}

// A token close to the right one is refused at every action with 403, and
// neither Save nor Export is called, nor the edit ends.
func TestEditorRefusesNearTokens(t *testing.T) {
	s, _ := encSession(t, twoVars)
	s.Back = "/home"
	s.Save = func([]byte, Changes) error { t.Error("salvou com token errado"); return nil }
	s.Export = func() error { t.Error("exportou com token errado"); return nil }
	e := startEditor(t, context.Background(), s)
	for _, p := range []string{"/save", "/cancel", "/exportar"} {
		for _, tok := range badTokens(s.csrf) {
			f := sameForm(tok)
			f.Set("v0", "ENVGUARD_CANARY_gd_quase")
			if code, page, _ := e.do(http.MethodPost, p, f); code != http.StatusForbidden || strings.Contains(page, "ENVGUARD_CANARY") {
				t.Errorf("POST %s com token %q: %d", p, tok, code)
			}
		}
	}
	select {
	case err := <-e.done:
		t.Fatalf("a edição terminou com token errado: %v", err)
	default:
	}
}

// Without recipients, a NEW variable cannot be encrypted either: the error
// names it and never carries its value.
func TestEditorApplyNewVarWithoutRecipients(t *testing.T) {
	s, _ := encSession(t, twoVars)
	s.Recips = []age.Recipient{}
	f := sameForm("")
	f.Set("nk0", "NOVA")
	f.Set("nv0", "ENVGUARD_CANARY_gd_nova")
	_, _, err := s.apply(postForm(f))
	if err == nil || !strings.HasPrefix(err.Error(), "NOVA: ") || strings.Contains(err.Error(), "ENVGUARD_CANARY") {
		t.Fatalf("nova sem destinatários: %v", err)
	}
}
