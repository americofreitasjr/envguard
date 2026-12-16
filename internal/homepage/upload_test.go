package homepage

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type sent struct{ dir, enc, data string }

// uploadServer is a home whose UploadProtect records what reached it.
func uploadServer(t *testing.T) (*Server, string, *[]sent, *sync.Mutex) {
	s, dir, _ := setup(t)
	var mu sync.Mutex
	var got []sent
	s.UploadCheck = func(d, enc string, names []string) (string, string, error) {
		if !filepath.IsAbs(d) {
			return "", "", os.ErrInvalid
		}
		if filepath.Base(d) == "api-pagamentos" && enc == ".env.enc" {
			return d, "juntar: 1 nova, 1 substituída", nil
		}
		return d, "novo", nil
	}
	s.UploadProtect = func(d, enc string, data []byte) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, sent{d, enc, string(data)})
		return "Feito.", nil
	}
	return s, dir, &got, &mu
}

type part struct{ name, body string }

func multipartBody(t *testing.T, csrf string, csrfFirst bool, files ...part) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if csrfFirst && csrf != "" {
		_ = w.WriteField("csrf", csrf)
	}
	for _, f := range files {
		fw, err := w.CreateFormFile("arquivo", f.name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(f.body))
	}
	if !csrfFirst && csrf != "" {
		_ = w.WriteField("csrf", csrf)
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func postUpload(t *testing.T, u, host string, body io.Reader, ctype string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, u+"/enviar", body)
	req.Header.Set("Content-Type", ctype)
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Request.URL.String()
}

var envioRe = regexp.MustCompile(`envio=([0-9a-f]{32})`)

func tempEntries(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

// T66: several files reach their destinations from memory; no temporary file is
// created; no value appears in any page; invalid files are left out.
func TestUploadToDestinations(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	t.Setenv("TEMP", os.Getenv("TMPDIR"))
	s, dir, got, mu := uploadServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, `id="enviar"`) || !strings.Contains(body, `enctype="multipart/form-data"`) {
		t.Fatal("modal Enviar arquivos ausente")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	before := tempEntries(t)

	big := strings.Repeat("# comentário para passar de 32 KB, como um multipart grande\n", 700) + "BIG=" + canary + "big\n"
	b, ct := multipartBody(t, csrf, true,
		part{".env", "DB_PASSWORD=" + canary + "\nNEW_KEY=" + canary + "n\n"},
		part{".env.production", "API=" + canary + "p\n"},
		part{"loja.env", big},
		part{"notas.txt", "isto não é um env\n"},
	)
	code, page, final := postUpload(t, u, "", b, ct)
	if code != http.StatusOK || !strings.Contains(page, `id="enviar-destino"`) {
		t.Fatalf("envio = %d, sem a tela de destino", code)
	}
	if strings.Contains(page, canary) || strings.Contains(page, "NEW_KEY") {
		t.Fatal("a tela de destino mostra valor ou nome de variável")
	}
	if !strings.Contains(page, "não é um .env válido") || !strings.Contains(page, "Proteger 3 arquivos") {
		t.Fatal("arquivo inválido não ficou de fora")
	}
	if !strings.Contains(page, `value=".env.production.enc"`) || !strings.Contains(page, `value=".env.loja.enc"`) || strings.Count(page, `value=".env.enc"`) != 1 {
		t.Fatal("nome protegido padrão inesperado")
	}
	if n := tempEntries(t); n != before {
		t.Fatalf("o envio criou %d arquivo(s) temporário(s)", n-before)
	}
	id := envioRe.FindStringSubmatch(final)[1]

	api := filepath.Join(dir, "api-pagamentos")
	other := t.TempDir()
	form := url.Values{"csrf": {csrf}, "acao": {"conferir"},
		"pasta-0": {api}, "pasta-1": {api}, "pasta-2": {other}, "pasta-3": {other}}
	resp, err := http.PostForm(u+"/enviar/destino?envio="+id, form)
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(cb), "juntar: 1 nova, 1 substituída") || !strings.Contains(string(cb), "projeto novo") {
		t.Fatal("conferir não mostrou a situação de cada arquivo")
	}
	mu.Lock()
	if len(*got) != 0 {
		t.Fatal("conferir protegeu")
	}
	mu.Unlock()

	form.Set("acao", "proteger")
	resp, err = http.PostForm(u+"/enviar/destino?envio="+id, form)
	if err != nil {
		t.Fatal(err)
	}
	done, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(done), "3 arquivos protegidos") || !strings.Contains(string(done), "Apague os arquivos originais") {
		t.Fatal("tela final ausente")
	}
	if strings.Contains(string(done), canary) {
		t.Fatal("tela final mostra valor")
	}
	mu.Lock()
	if len(*got) != 3 || (*got)[0].dir != api || (*got)[1].enc != ".env.production.enc" || (*got)[2].dir != other ||
		!strings.Contains((*got)[0].data, canary) || !strings.Contains((*got)[2].data, canary+"big") {
		t.Fatalf("destinos inesperados: %d", len(*got))
	}
	mu.Unlock()
	if n := tempEntries(t); n != before {
		t.Fatal("arquivo temporário depois de proteger")
	}
	// The id is gone: protecting again is refused.
	resp, err = http.PostForm(u+"/enviar/destino?envio="+id, form)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(again), "não existe mais") {
		t.Fatalf("reuso do envio = %d", resp.StatusCode)
	}
	mu.Lock()
	if len(*got) != 3 {
		t.Fatal("o reuso protegeu de novo")
	}
	mu.Unlock()
}

// T67: over the limits, without the token (or with it after the files), or from
// another Host, nothing is kept.
func TestUploadRefused(t *testing.T) {
	s, _, _, _ := uploadServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	one := part{".env", "K=" + canary + "\n"}

	b, ct := multipartBody(t, "", true, one)
	if code, _, _ := postUpload(t, u, "", b, ct); code != http.StatusForbidden {
		t.Errorf("sem token = %d", code)
	}
	b, ct = multipartBody(t, csrf, false, one)
	if code, _, _ := postUpload(t, u, "", b, ct); code != http.StatusForbidden {
		t.Errorf("token depois dos arquivos = %d", code)
	}
	b, ct = multipartBody(t, csrf, true, one)
	if code, _, _ := postUpload(t, u, "evil.example:80", b, ct); code != http.StatusForbidden {
		t.Errorf("outro Host = %d", code)
	}
	b, ct = multipartBody(t, csrf, true, part{".env", "K=" + strings.Repeat("x", maxUploadSize) + "\n"})
	if code, page, _ := postUpload(t, u, "", b, ct); code != http.StatusBadRequest || !strings.Contains(page, "mais de 256 KB") {
		t.Errorf("arquivo grande = %d", code)
	}
	var many []part
	for range maxUploadFiles + 1 {
		many = append(many, one)
	}
	b, ct = multipartBody(t, csrf, true, many...)
	code, page, _ := postUpload(t, u, "", b, ct)
	if code != http.StatusBadRequest || !strings.Contains(page, "no máximo 20 arquivos") || strings.Contains(page, canary) {
		t.Errorf("arquivos demais = %d", code)
	}
	s.mu.Lock()
	n := len(s.uploads)
	s.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d envio(s) guardado(s) depois de recusas", n)
	}
}

// T68: cancel, expiry and closing the home discard the upload; its id is refused.
func TestUploadDiscarded(t *testing.T) {
	s, _, got, _ := uploadServer(t)
	u, stop := serve(t, s)
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	send := func() (string, *pendingUpload) {
		t.Helper()
		b, ct := multipartBody(t, csrf, true, part{".env", "K=" + canary + "\n"})
		_, _, final := postUpload(t, u, "", b, ct)
		id := envioRe.FindStringSubmatch(final)[1]
		s.mu.Lock()
		defer s.mu.Unlock()
		return id, s.uploads[id]
	}
	gone := func(id string) {
		t.Helper()
		page, _ := do(t, http.MethodGet, u+"/projetos?envio="+id, http.StatusOK)
		if strings.Contains(page, `id="enviar-destino"`) {
			t.Fatal("envio descartado ainda aparece")
		}
		resp, err := http.PostForm(u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"proteger"}, "pasta-0": {t.TempDir()}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("id descartado aceito: %d", resp.StatusCode)
		}
	}
	wiped := func(p *pendingUpload) {
		t.Helper()
		for _, f := range p.files {
			if f.data != nil {
				t.Fatal("bytes do envio continuam na memória")
			}
		}
	}

	id, p := send()
	resp, err := http.PostForm(u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"cancelar"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Envio cancelado") {
		t.Fatal("cancelar não avisou")
	}
	wiped(p)
	gone(id)

	// Expiry: the 10-minute timer fires (brought forward here).
	id, p = send()
	s.mu.Lock()
	p.timer.Reset(time.Millisecond)
	s.mu.Unlock()
	waitFor(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.uploads[id] == nil
	})
	wiped(p)
	gone(id)

	id, p = send()
	stop()
	wiped(p)
	s.mu.Lock()
	n := len(s.uploads)
	s.mu.Unlock()
	if n != 0 || len(*got) != 0 {
		t.Fatalf("depois de fechar: %d envio(s), %d protegido(s)", n, len(*got))
	}
	_ = id
}

// Two files of one upload to the same protected file are refused (the second
// would replace the values of the first): dev.env and prd.env of one project.
func TestUploadSameDestination(t *testing.T) {
	s, _, got, mu := uploadServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	b, ct := multipartBody(t, csrf, true, part{"dev.env", "K=" + canary + "d\n"}, part{"prd.env", "K=" + canary + "p\n"})
	_, page, final := postUpload(t, u, "", b, ct)
	if !strings.Contains(page, `value=".env.dev.enc"`) || !strings.Contains(page, `value=".env.prd.enc"`) {
		t.Fatal("dev.env e prd.env deveriam sugerir nomes diferentes")
	}
	id := envioRe.FindStringSubmatch(final)[1]
	api := t.TempDir()
	resp, err := http.PostForm(u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"proteger"},
		"pasta-0": {api}, "pasta-1": {api}, "nome-0": {".env.enc"}, "nome-1": {".env.enc"}})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(out), "dev.env já vai para .env.enc") {
		t.Fatalf("destino repetido = %d", resp.StatusCode)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*got) != 0 {
		t.Fatal("protegeu com destino repetido")
	}
}
