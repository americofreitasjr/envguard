package export

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

type exportServer struct {
	t    *testing.T
	s    *Session
	srv  *httptest.Server
	done <-chan error
}

func startExport(t *testing.T, ctx context.Context, s *Session) *exportServer {
	t.Helper()
	if s.scryptWorkFactor == 0 {
		s.scryptWorkFactor = 10 // fast in tests; the real one is age's default
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	_, done, err := s.Continue(ctx, nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
	if err != nil {
		t.Fatal(err)
	}
	return &exportServer{t: t, s: s, srv: srv, done: done}
}

func (e *exportServer) do(method, p string, form url.Values) (*http.Response, []byte) {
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
	return resp, b
}

func (e *exportServer) wait() error {
	e.t.Helper()
	select {
	case err := <-e.done:
		return err
	case <-time.After(5 * time.Second):
		e.t.Fatal("a exportação não terminou")
		return nil
	}
}

func items() []Item {
	return []Item{
		{ZipPath: "api/.env", Source: "/home/ana/api/.env.enc", Values: []envfile.KV{{Key: "A", Value: "ENVGUARD_CANARY_xg_a"}}},
		{ZipPath: "web/.env.staging", Source: "/home/ana/web/.env.staging.enc", Values: []envfile.KV{{Key: "B", Value: "ENVGUARD_CANARY_xg_b"}, {Key: "C", Value: "ENVGUARD_CANARY_xg_c"}}},
	}
}

func TestContinueWithoutItems(t *testing.T) {
	_, _, err := (&Session{}).Continue(context.Background(), nil, func(string, http.HandlerFunc) {}, "/e/x")
	if err == nil || err.Error() != "nada para exportar" {
		t.Fatalf("sem itens: %v", err)
	}
}

// Each wrong choice on the page has its message, keeps the page open, and
// never echoes the passphrase or a value.
func TestExportFormErrors(t *testing.T) {
	s := &Session{Items: items()}
	recorded := false
	s.Done = func(string, string) error { recorded = true; return nil }
	e := startExport(t, context.Background(), s)
	const pw = "senha-canario-123"
	cases := []struct {
		name  string
		form  url.Values
		want  string
		plain bool
	}{
		{"sem formato", url.Values{}, "Escolha o formato.", false},
		{"formato estranho", url.Values{"formato": {"zip"}}, "Escolha o formato.", false},
		{"senha curta", url.Values{"formato": {FormatEncrypted}, "senha": {"curta"}, "senha2": {"curta"}}, "A senha precisa ter pelo menos 10 caracteres.", false},
		{"senha com 9 letras acentuadas", url.Values{"formato": {FormatEncrypted}, "senha": {"ááááááááá"}, "senha2": {"ááááááááá"}}, "A senha precisa ter pelo menos 10 caracteres.", false},
		{"senhas diferentes", url.Values{"formato": {FormatEncrypted}, "senha": {pw}, "senha2": {pw + "x"}}, "As duas senhas não são iguais.", false},
		{"texto puro sem confirmar", url.Values{"formato": {FormatPlain}}, "Para baixar em texto puro, marque a confirmação do alerta.", true},
		{"texto puro com outro valor", url.Values{"formato": {FormatPlain}, "entendo": {"1"}}, "Para baixar em texto puro, marque a confirmação do alerta.", true},
	}
	for _, c := range cases {
		c.form.Set("csrf", s.csrf)
		resp, b := e.do(http.MethodPost, "/baixar", c.form)
		page := string(b)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(page, `<div class="err-msg">`+c.want) {
			t.Errorf("%s: %d sem %q", c.name, resp.StatusCode, c.want)
			continue
		}
		if resp.Header.Get("Content-Security-Policy") != CSP || resp.Header.Get("Content-Disposition") != "" {
			t.Errorf("%s: cabeçalhos %v", c.name, resp.Header)
		}
		if strings.Contains(page, pw) || strings.Contains(page, "ENVGUARD_CANARY") {
			t.Errorf("%s: a página mostra a senha ou um valor", c.name)
		}
		if got := strings.Contains(page, `value="texto_puro" checked`); got != c.plain {
			t.Errorf("%s: texto puro marcado = %v", c.name, got)
		}
	}
	if recorded {
		t.Error("registrou uma exportação que não aconteceu")
	}
	// The page goes on: a good download still works.
	resp, _ := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}})
	if resp.StatusCode != http.StatusOK || !recorded {
		t.Fatalf("baixar depois dos erros: %d", resp.StatusCode)
	}
	if err := e.wait(); err != nil {
		t.Fatal(err)
	}
}

func TestExportMethodsAndToken(t *testing.T) {
	s := &Session{Items: items()}
	s.Done = func(string, string) error { t.Error("exportou sem token"); return nil }
	e := startExport(t, context.Background(), s)
	if resp, _ := e.do(http.MethodPost, "", url.Values{}); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST na página: %d", resp.StatusCode)
	}
	for _, p := range []string{"/baixar", "/cancelar"} {
		if resp, _ := e.do(http.MethodGet, p, nil); resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", p, resp.StatusCode)
		}
		for _, tok := range badTokens(s.csrf) {
			resp, _ := e.do(http.MethodPost, p, url.Values{"csrf": {tok}, "formato": {FormatPlain}, "entendo": {"sim"}})
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("POST %s com token %q: %d", p, tok, resp.StatusCode)
			}
		}
	}
	resp, b := e.do(http.MethodGet, "", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Security-Policy") != CSP || strings.Contains(string(b), "ENVGUARD_CANARY") {
		t.Errorf("página: %d", resp.StatusCode)
	}
	for _, want := range []string{"<b>api/.env</b>", "1 variável<", "<b>web/.env.staging</b>", "2 variáveis<"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("página sem %q", want)
		}
	}
}

// The plain zip has one dotenv per item, with the values, and is recorded
// before any byte is sent.
func TestExportPlainZip(t *testing.T) {
	now := time.Date(2026, 12, 19, 14, 5, 0, 0, time.UTC)
	s := &Session{Items: items(), Now: func() time.Time { return now }}
	var format, name string
	s.Done = func(f, n string) error { format, name = f, n; return nil }
	e := startExport(t, context.Background(), s)
	resp, b := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("baixar: %d", resp.StatusCode)
	}
	if format != FormatPlain || name != "envguard-export-20261219-1405.zip" {
		t.Errorf("registro: %q %q", format, name)
	}
	h := resp.Header
	if h.Get("Content-Type") != "application/zip" || h.Get("Content-Disposition") != `attachment; filename="`+name+`"` || h.Get("Cache-Control") != "no-store" {
		t.Errorf("cabeçalhos: %v", h)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		c, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(c)
		if !f.Modified.Equal(now) {
			t.Errorf("%s: data %v", f.Name, f.Modified)
		}
	}
	want := map[string]string{
		"api/.env":         string(envfile.FormatPlain(items()[0].Values)),
		"web/.env.staging": string(envfile.FormatPlain(items()[1].Values)),
	}
	if len(got) != len(want) {
		t.Fatalf("entradas: %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, quer %q", k, got[k], v)
		}
	}
	if err := e.wait(); err != nil {
		t.Fatal(err)
	}
}

// The encrypted export opens with the passphrase, and only with it; the
// name ends in .age and the content type does not invite opening it.
func TestExportEncrypted(t *testing.T) {
	const pw = "senha-canario-123"
	for _, single := range []bool{true, false} {
		its := items()
		if single {
			its = its[:1]
		}
		s := &Session{Items: its, Single: single, Now: func() time.Time { return time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC) }}
		var format, name string
		s.Done = func(f, n string) error { format, name = f, n; return nil }
		e := startExport(t, context.Background(), s)
		resp, b := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatEncrypted}, "senha": {pw}, "senha2": {pw}})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("baixar: %d %s", resp.StatusCode, b)
		}
		wantName := "envguard-export-20261219-0800.zip.age"
		if single {
			wantName = "api.env.age"
		}
		if format != FormatEncrypted || name != wantName || resp.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("single=%v: %q %q %q", single, format, name, resp.Header.Get("Content-Type"))
		}
		if bytes.Contains(b, []byte("ENVGUARD_CANARY")) || bytes.Contains(b, []byte(pw)) {
			t.Fatal("o arquivo cifrado traz um valor ou a senha")
		}
		wrong, _ := age.NewScryptIdentity("outra-senha-123")
		if _, err := age.Decrypt(bytes.NewReader(b), wrong); err == nil {
			t.Error("abriu com outra senha")
		}
		id, _ := age.NewScryptIdentity(pw)
		r, err := age.Decrypt(bytes.NewReader(b), id)
		if err != nil {
			t.Fatal(err)
		}
		plain, _ := io.ReadAll(r)
		if single {
			if string(plain) != string(envfile.FormatPlain(its[0].Values)) {
				t.Errorf("conteúdo: %q", plain)
			}
		} else if _, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain))); err != nil {
			t.Errorf("o conteúdo não é um zip: %v", err)
		}
		if err := e.wait(); err != nil {
			t.Fatal(err)
		}
	}
}

// When the audit cannot record the export, nothing is sent.
func TestExportNotRecordedNotSent(t *testing.T) {
	s := &Session{Items: items()}
	boom := errors.New("auditoria indisponível")
	s.Done = func(string, string) error { return boom }
	e := startExport(t, context.Background(), s)
	resp, b := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}})
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(b), "Não foi possível exportar: auditoria indisponível") {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if bytes.Contains(b, []byte("ENVGUARD_CANARY")) || resp.Header.Get("Content-Disposition") != "" {
		t.Fatal("enviou o arquivo sem registrar")
	}
	if err := e.wait(); !errors.Is(err, boom) {
		t.Fatalf("done = %v", err)
	}
	if resp, _ := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}}); resp.StatusCode != http.StatusGone {
		t.Errorf("baixar de novo: %d", resp.StatusCode)
	}
}

func TestExportTimeoutAndContext(t *testing.T) {
	s := &Session{Items: items(), Timeout: 20 * time.Millisecond}
	e := startExport(t, context.Background(), s)
	if err := e.wait(); !errors.Is(err, ErrExpired) {
		t.Fatalf("tempo: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e = startExport(t, ctx, &Session{Items: items()})
	cancel()
	if err := e.wait(); !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto: %v", err)
	}
}

// Canceling ends the export with ErrCancelled and the page says nothing was
// downloaded.
func TestExportCancel(t *testing.T) {
	s := &Session{Items: items()}
	e := startExport(t, context.Background(), s)
	resp, b := e.do(http.MethodPost, "/cancelar", url.Values{"csrf": {s.csrf}})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Exportação cancelada. Nada foi baixado.") || !strings.Contains(string(b), "Pode fechar esta janela") {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if err := e.wait(); !errors.Is(err, ErrCancelled) {
		t.Fatalf("done = %v", err)
	}
	if resp, _ := e.do(http.MethodGet, "", nil); resp.StatusCode != http.StatusGone {
		t.Errorf("página depois de cancelar: %d", resp.StatusCode)
	}
}

func TestUniqueNameAndContentType(t *testing.T) {
	used := map[string]bool{}
	for _, c := range []struct{ in, want string }{
		{".", "arquivo.env"},
		{"", "2-arquivo.env"},
		{"..", "3-arquivo.env"},
		{`api\.env`, "api/.env"},
		{"api/.env", "api-2/.env"},
		{"api/.env", "api-3/.env"},
		{".env", ".env"},
		{".env", "2-.env"},
		{"a/../../x", "4-arquivo.env"},
		{"a/./b/.env", "a/b/.env"},
	} {
		if got := uniqueName(c.in, used); got != c.want {
			t.Errorf("uniqueName(%q) = %q, quer %q", c.in, got, c.want)
		}
	}
	for name, want := range map[string]string{"a.zip": "application/zip", "a.env.txt": "text/plain; charset=utf-8", "a.age": "application/octet-stream", "a.zip.age": "application/octet-stream"} {
		if got := contentType(name); got != want {
			t.Errorf("contentType(%q) = %q", name, got)
		}
	}
}

// The single file from a folder with a dot keeps a name that is never a
// bare dotfile.
func TestSingleNameNeverDotfile(t *testing.T) {
	for _, zp := range []string{".env", ".env.prod", "/.env", "./.env"} {
		s := &Session{Single: true, Items: []Item{{ZipPath: zp}}}
		if n := s.baseName(); strings.HasPrefix(n, ".") || !strings.HasPrefix(n, "projeto") {
			t.Errorf("%q -> %q", zp, n)
		}
	}
}

// Like the editor (QA achado 56): a download that arrives after the export
// closed by time, while the server is still up, must not be served nor
// recorded, since the terminal already said it expired.
func TestExportAfterTimeoutIsRefused(t *testing.T) {
	s := &Session{Items: items(), Timeout: 20 * time.Millisecond}
	recorded := false
	s.Done = func(string, string) error { recorded = true; return nil }
	e := startExport(t, context.Background(), s)
	if err := e.wait(); !errors.Is(err, ErrExpired) {
		t.Fatalf("tempo: %v", err)
	}
	resp, b := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}})
	if resp.StatusCode == http.StatusOK || recorded || bytes.Contains(b, []byte("ENVGUARD_CANARY")) {
		t.Fatalf("a exportação expirada ainda serviu o download (status %s, registrado %v)", resp.Status, recorded)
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
	return []string{"", "x", strings.Repeat("0", len(csrf)), csrf[:len(csrf)-1], csrf[:8], csrf + "0", csrf[:len(csrf)-1] + string(other)}
}

// A wrong token is refused with 403 at every action, Voltar included, and
// nothing is downloaded, recorded or closed.
func TestExportRefusesNearTokens(t *testing.T) {
	s := &Session{Items: items(), Back: "/home"}
	s.Done = func(string, string) error { t.Error("exportou com token errado"); return nil }
	e := startExport(t, context.Background(), s)
	for _, p := range []string{"/baixar", "/cancelar", "/voltar"} {
		for _, tok := range badTokens(s.csrf) {
			resp, b := e.do(http.MethodPost, p, url.Values{"csrf": {tok}, "formato": {FormatPlain}, "entendo": {"sim"}})
			if resp.StatusCode != http.StatusForbidden || bytes.Contains(b, []byte("ENVGUARD_CANARY")) {
				t.Errorf("POST %s com token %q: %d", p, tok, resp.StatusCode)
			}
		}
	}
	select {
	case err := <-e.done:
		t.Fatalf("a exportação terminou com token errado: %v", err)
	default:
	}
	if resp, _ := e.do(http.MethodGet, "", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("a página fechou: %d", resp.StatusCode)
	}
}

// A file with no variables shows "0 variáveis", not "0 variável".
func TestExportPageZeroVariables(t *testing.T) {
	s := &Session{Items: []Item{{ZipPath: "vazio/.env", Source: "/home/ana/vazio/.env.enc"}}}
	e := startExport(t, context.Background(), s)
	resp, b := e.do(http.MethodGet, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "0 variáveis<") || strings.Contains(string(b), "0 variável<") {
		t.Errorf("página com arquivo vazio: %d", resp.StatusCode)
	}
}

// Prova da segunda leva: depois de cancelar, Voltar não cancela de novo nem
// mostra outra página de fim; responde que a exportação acabou.
func TestExportVoltarAfterCloseIsGone(t *testing.T) {
	s := &Session{Items: items(), Back: "http://127.0.0.1:1/h/x"}
	e := startExport(t, context.Background(), s)
	if resp, _ := e.do(http.MethodPost, "/cancelar", url.Values{"csrf": {s.csrf}}); resp.StatusCode != http.StatusOK {
		t.Fatalf("cancelar: %d", resp.StatusCode)
	}
	if err := e.wait(); !errors.Is(err, ErrCancelled) {
		t.Fatalf("done = %v", err)
	}
	resp, b := e.do(http.MethodPost, "/voltar", url.Values{"csrf": {s.csrf}})
	if resp.StatusCode != http.StatusGone || strings.Contains(string(b), "Exportação cancelada") {
		t.Fatalf("voltar depois de cancelar: %d %s", resp.StatusCode, b)
	}
}
