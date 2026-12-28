package homepage

import (
	"bytes"
	"errors"
	"html"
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

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// fakeOrganize keeps "A organizar" in memory: what was stored (with the bytes
// that reached it), the tags and the links made.
type fakeOrganize struct {
	mu     sync.Mutex
	stored map[string]string // rel -> data
	tags   map[string]string // rel -> tag
	linked map[string]string // rel -> dir
	order  []string
}

// uploadServer is a home whose "A organizar" is fakeOrganize. A link to
// api-pagamentos of a file named .env is a name conflict; tag prd is taken there.
func uploadServer(t *testing.T) (*Server, string, *fakeOrganize) {
	s, dir, _ := setup(t)
	f := &fakeOrganize{stored: map[string]string{}, tags: map[string]string{}, linked: map[string]string{}}
	s.UploadStore = func(name string, data []byte) (string, string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		rel := "a-organizar/" + name + ".enc"
		f.stored[rel] = string(data)
		f.tags[rel] = envfile.SuggestTag(name)
		f.order = append(f.order, rel)
		return rel, f.tags[rel], nil
	}
	s.Organize = func() []OrganizeFile {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []OrganizeFile
		for _, rel := range f.order {
			if _, gone := f.linked[rel]; !gone {
				out = append(out, OrganizeFile{Rel: rel, Name: filepath.Base(rel), Tag: f.tags[rel], Count: 1})
			}
		}
		return out
	}
	s.OrganizeLink = func(rel, project, d, name, tag string, merge bool) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.stored[rel]; !ok {
			return "", errors.New("este arquivo não está em A organizar")
		}
		if filepath.Base(d) == "api-pagamentos" {
			if tag == "prd" {
				return "", errors.New("a tag prd já é de .env.production.enc neste projeto; escolha outra tag")
			}
			if filepath.Base(rel) == ".env.enc" && name == "" && !merge {
				return "", &NameConflict{Name: ".env.enc", Suggest: ".env-2.enc", Added: 1, Replaced: 1}
			}
		}
		if project != "" {
			d = "projeto:" + project
		}
		f.linked[rel], f.tags[rel] = d, tag
		return filepath.Base(rel) + " ligado a " + filepath.Base(d), nil
	}
	s.OrganizeTag = func(rel, tag string) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.tags[rel] = tag
		return "", nil
	}
	s.SetTag = func(file, tag string) (string, error) { return filepath.Base(file) + " agora tem a tag " + tag, nil }
	return s, dir, f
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

// privateTemp points the temporary folder of this test at a folder of its
// own: the system one is shared with the other packages' tests, which run at
// the same time (it failed on Windows in the release of the rc.11).
func privateTemp(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, dir)
	}
}

func tempEntries(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func postForm(t *testing.T, u string, form url.Values) (int, string) {
	t.Helper()
	resp, err := http.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// T66, T70: several files are encrypted into "A organizar" in the request that
// sends them; no temporary file is created; no value appears in any page;
// invalid files are left out. "Guardar" sets tags and links the files that have
// a project; a name conflict leaves the file in "A organizar".
func TestUploadToOrganize(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	t.Setenv("TEMP", os.Getenv("TMPDIR"))
	s, dir, f := uploadServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, `id="enviar"`) || !strings.Contains(body, `enctype="multipart/form-data"`) {
		t.Fatal("modal Enviar arquivos ausente")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	privateTemp(t)
	before := tempEntries(t)

	big := strings.Repeat("# comentário para passar de 32 KB, como um multipart grande\n", 700) + "BIG=" + canary + "big\n"
	b, ct := multipartBody(t, csrf, true,
		part{".env", "DB_PASSWORD=" + canary + "\nNEW_KEY=" + canary + "n\n"},
		part{"dev.env", "API=" + canary + "d\n"},
		part{"prd.env", big},
		part{"notas.txt", "isto não é um env\n"},
	)
	code, page, final := postUpload(t, u, "", b, ct)
	if code != http.StatusOK || !strings.Contains(page, `id="enviar-destino"`) {
		t.Fatalf("envio = %d, sem a tela de conferir", code)
	}
	f.mu.Lock()
	if len(f.stored) != 3 || !strings.Contains(f.stored["a-organizar/prd.env.enc"], canary+"big") {
		t.Fatalf("guardados no envio: %d", len(f.stored))
	}
	f.mu.Unlock()
	if strings.Contains(page, canary) || strings.Contains(page, "NEW_KEY") {
		t.Fatal("a tela de conferir mostra valor ou nome de variável")
	}
	if !strings.Contains(page, "não é um .env válido") || !strings.Contains(page, "Guardar 3 arquivos") {
		t.Fatal("arquivo inválido não ficou de fora")
	}
	if !strings.Contains(page, `name="tag-1" value="dev"`) || !strings.Contains(page, `name="tag-2" value="prd"`) || !strings.Contains(page, `name="tag-0" value=""`) {
		t.Fatal("tag sugerida pelo nome ausente")
	}
	if n := tempEntries(t); n != before {
		t.Fatalf("o envio criou %d arquivo(s) temporário(s)", n-before)
	}
	s.mu.Lock()
	for _, p := range s.uploads {
		for _, uf := range p.files {
			if uf.data != nil {
				t.Fatal("bytes do envio continuam na memória depois de guardar")
			}
		}
	}
	s.mu.Unlock()
	id := envioRe.FindStringSubmatch(final)[1]

	// An invalid tag is refused and nothing moves.
	api := filepath.Join(dir, "api-pagamentos")
	other := t.TempDir()
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "pasta-0": {api}, "pasta-1": {other}, "pasta-2": {""},
		"tag-0": {""}, "tag-1": {"meu dev"}, "tag-2": {"prd"}}
	code, page = postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusBadRequest || !strings.Contains(page, "confira as linhas marcadas") || !strings.Contains(page, "sem espaço") {
		t.Fatalf("tag inválida = %d", code)
	}
	form.Set("tag-1", "Dev")
	code, page = postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusOK || !strings.Contains(page, "1 arquivo guardado") || !strings.Contains(page, "2 ficaram sem projeto") ||
		!strings.Contains(page, "o projeto já tem .env.enc") || !strings.Contains(page, "Apague os arquivos originais") {
		t.Fatalf("tela final inesperada (%d)", code)
	}
	if strings.Contains(page, canary) {
		t.Fatal("tela final mostra valor")
	}
	f.mu.Lock()
	if f.linked["a-organizar/dev.env.enc"] != other || f.tags["a-organizar/dev.env.enc"] != "dev" || len(f.linked) != 1 {
		t.Fatalf("ligações inesperadas: %v", f.linked)
	}
	f.mu.Unlock()
	if !strings.Contains(page, "2 arquivos sem projeto") || !strings.Contains(page, ">Escolher o projeto</a>") {
		t.Fatal("bloco dos arquivos sem projeto ausente")
	}
	// The id is gone after the final screen.
	if code, page = postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusBadRequest || !strings.Contains(page, "expirou") {
		t.Fatalf("reuso do envio = %d", code)
	}
}

// T70: "Ligar a um projeto": a name conflict asks between another name and
// joining (with counts); a taken tag asks for another; then the file moves.
func TestOrganizeLink(t *testing.T) {
	s, dir, f := uploadServer(t)
	u, stop := serve(t, s)
	defer stop()
	_, _, _ = s.UploadStore(".env", []byte("A="+canary+"\n"))
	body, _ := do(t, http.MethodGet, u+"/projetos?ligar=a-organizar/.env.enc", http.StatusOK)
	if !strings.Contains(body, `id="ligar-projeto"`) || !strings.Contains(body, "De qual projeto é .env.enc?") {
		t.Fatal("modal Ligar ausente")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	api := filepath.Join(dir, "api-pagamentos")
	form := url.Values{"csrf": {csrf}, "arquivo": {"a-organizar/.env.enc"}, "pasta": {api}, "tag": {"prd"}}
	code, page := postForm(t, u+"/organizar/ligar", form)
	if code != http.StatusBadRequest || !strings.Contains(page, "escolha outra tag") || !strings.Contains(page, `id="ligar-projeto"`) {
		t.Fatalf("tag repetida = %d", code)
	}
	form.Set("tag", "hml")
	code, page = postForm(t, u+"/organizar/ligar", form)
	if code != http.StatusBadRequest || !strings.Contains(page, "O projeto já tem .env.enc") || !strings.Contains(page, "1 nova, 1 substituída") ||
		!strings.Contains(page, `value=".env-2.enc"`) || !strings.Contains(page, `value="`+api+`"`) {
		t.Fatalf("conflito de nome sem a escolha (%d)", code)
	}
	f.mu.Lock()
	if len(f.linked) != 0 {
		t.Fatal("juntou sem confirmação")
	}
	f.mu.Unlock()
	form.Set("conflito", "juntar")
	if code, page = postForm(t, u+"/organizar/ligar", form); code != http.StatusOK || !strings.Contains(page, "ligado a api-pagamentos") {
		t.Fatalf("juntar = %d", code)
	}
	if strings.Contains(page, `id="org-t"`) || strings.Contains(page, canary) {
		t.Fatal("arquivo continua sem projeto, ou valor na página")
	}
	// "Trocar tag" opens from the list and saves.
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	body, _ = do(t, http.MethodGet, u+"/projetos?tag="+url.QueryEscape(enc), http.StatusOK)
	if !strings.Contains(body, `id="trocar-tag"`) || !strings.Contains(body, "Trocar o nome do ambiente de ") {
		t.Fatal("modal Trocar o nome do ambiente ausente")
	}
	if code, page = postForm(t, u+"/tag", url.Values{"csrf": {csrf}, "arquivo": {enc}, "tag": {"dev"}}); code != http.StatusOK || !strings.Contains(page, "agora tem a tag dev") {
		t.Fatalf("trocar tag = %d", code)
	}
}

// T67: over the limits, without the token (or with it after the files), or from
// another Host, nothing is kept.
func TestUploadRefused(t *testing.T) {
	s, _, f := uploadServer(t)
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
	if n != 0 || len(f.stored) != 0 {
		t.Fatalf("%d envio(s), %d arquivo(s) guardado(s) depois de recusas", n, len(f.stored))
	}
}

// T68: after the files are stored, "Deixar em A organizar", expiry and closing
// the home end the Conferir screen; its id is refused; no bytes stay in memory.
func TestUploadDiscarded(t *testing.T) {
	s, _, f := uploadServer(t)
	u, stop := serve(t, s)
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	send := func(name string) (string, *pendingUpload) {
		t.Helper()
		b, ct := multipartBody(t, csrf, true, part{name, "K=" + canary + "\n"})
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
			t.Fatal("tela de conferir encerrada ainda aparece")
		}
		if code, _ := postForm(t, u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"guardar"}, "pasta-0": {t.TempDir()}}); code != http.StatusBadRequest {
			t.Fatalf("id encerrado aceito: %d", code)
		}
	}
	wiped := func(p *pendingUpload) {
		t.Helper()
		for _, uf := range p.files {
			if uf.data != nil {
				t.Fatal("bytes do envio continuam na memória")
			}
		}
	}

	id, p := send("a.env")
	code, page := postForm(t, u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"deixar"}})
	if code != http.StatusOK || !strings.Contains(page, "ficaram no cofre, cifrados e sem projeto") || !strings.Contains(page, "a.env.enc") {
		t.Fatal("deixar em A organizar não avisou")
	}
	wiped(p)
	gone(id)

	id, p = send("b.env")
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

	_, p = send("c.env")
	stop()
	wiped(p)
	s.mu.Lock()
	n := len(s.uploads)
	s.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if n != 0 || len(f.stored) != 3 || len(f.linked) != 0 {
		t.Fatalf("depois de fechar: %d tela(s), %d guardado(s), %d ligado(s)", n, len(f.stored), len(f.linked))
	}
}

// doc 06 §22.2: "Conferir: tag e projeto" marks the default of the folder; one
// per folder, and only with a project.
func TestUploadMarksDefault(t *testing.T) {
	s, dir, _ := uploadServer(t)
	var mu sync.Mutex
	var marked [][2]string
	s.SetDefault = func(d, file string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		marked = append(marked, [2]string{d, file})
		return "ok", nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"dev.env", "A=ENVGUARD_CANARY_up_d1\n"}, part{"prd.env", "A=ENVGUARD_CANARY_up_p1\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, `name="padrao-0"`) {
		t.Fatal("coluna Padrão ausente")
	}
	proj := t.TempDir()
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "pasta-0": {proj}, "pasta-1": {proj}, "tag-0": {"dev"}, "tag-1": {"prd"}, "padrao-0": {"1"}, "padrao-1": {"1"}}
	if code, page := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusBadRequest || !strings.Contains(page, "só um ambiente padrão por pasta") {
		t.Fatalf("dois padrões na mesma pasta = %d", code)
	}
	form.Del("padrao-1")
	code, page := postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusOK {
		t.Fatalf("guardar = %d", code)
	}
	// T169 (doc 06 §30.7): the commands use the real tag of each file, and
	// none for the default; never "dev" made up.
	if !strings.Contains(page, "<pre>cd "+html.EscapeString(ShellDir(proj))+" &amp;&amp; envguard run -- &lt;comando&gt;</pre>") ||
		!strings.Contains(page, "<pre>cd "+html.EscapeString(ShellDir(proj))+" &amp;&amp; envguard run prd -- &lt;comando&gt;</pre>") ||
		strings.Contains(page, "envguard run dev --") || strings.Contains(page, "nest start") {
		t.Fatalf("exemplos do Enviar: %s", page)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(marked) != 1 || marked[0] != [2]string{proj, "dev.env.enc"} {
		t.Fatalf("padrão marcado = %v", marked)
	}
	_ = dir
}

// With projects in the registry, the Conferir screen chooses the project by
// name, like Ligar; a folder is typed only for a new project.
func TestUploadProjectByName(t *testing.T) {
	s, _, f := uploadServer(t)
	here := t.TempDir()
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/voce/loja", Folders: []RegFolder{{Machine: "este", Path: here, Mine: true}}, Here: true},
			{ID: "bbbb2222bbbb2222", Name: "Pagamentos", Entry: "github.com/voce/pagamentos"},
		}}
	}
	var marked []string
	var mu sync.Mutex
	s.SetDefault = func(d, file string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		marked = append(marked, d+"|"+file)
		return "ok", nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"dev.env", "A=ENVGUARD_CANARY_nm_d1\n"}, part{"prd.env", "A=ENVGUARD_CANARY_nm_p1\n"}, part{"hml.env", "A=ENVGUARD_CANARY_nm_h1\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, `<select name="projeto-0"`) || !strings.Contains(page, `<option value="aaaa1111aaaa1111">Loja</option>`) ||
		!strings.Contains(page, `>Pagamentos</option>`) || !strings.Contains(page, `<option value="nova"`) {
		t.Fatal("projeto não é escolhido pelo nome")
	}
	if strings.Contains(page, `placeholder="Escolher depois"`) {
		t.Fatal("ainda pede o caminho da pasta")
	}
	proj := t.TempDir()
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"},
		"projeto-0": {"aaaa1111aaaa1111"}, "tag-0": {"dev"}, "padrao-0": {"1"},
		"projeto-1": {"bbbb2222bbbb2222"}, "tag-1": {"prd"}, "padrao-1": {"1"},
		"projeto-2": {"nova"}, "pasta-2": {proj}, "tag-2": {"hml"}}
	if code, page := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusBadRequest || !strings.Contains(page, "precisa de uma pasta neste computador") ||
		!strings.Contains(page, `<option value="bbbb2222bbbb2222" selected>`) {
		t.Fatalf("padrão sem pasta aqui = %d", code)
	}
	form.Del("padrao-1")
	form.Set("projeto-3", "cccc")
	if code, _ := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusOK {
		t.Fatalf("guardar = %d", code)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linked["a-organizar/dev.env.enc"] != "projeto:aaaa1111aaaa1111" || f.linked["a-organizar/prd.env.enc"] != "projeto:bbbb2222bbbb2222" || f.linked["a-organizar/hml.env.enc"] != proj {
		t.Fatalf("ligações = %v", f.linked)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(marked) != 1 || marked[0] != here+"|dev.env.enc" {
		t.Fatalf("padrão = %v", marked)
	}
}

// A project that left the registry is refused, and nothing moves.
func TestUploadUnknownProject(t *testing.T) {
	s, _, f := uploadServer(t)
	s.Registry = func() RegView { return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja"}}} }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"dev.env", "A=ENVGUARD_CANARY_nm_x1\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {"ffffffffffffffff"}, "tag-0": {"dev"}}
	if code, page := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusBadRequest || !strings.Contains(page, "não existe mais") {
		t.Fatalf("projeto inexistente = %d", code)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.linked) != 0 {
		t.Fatal("ligou a projeto inexistente")
	}
}

// A new project needs its folder; a form without the project list (made
// before the registry had projects) keeps the folder typed.
func TestUploadNewProjectFolder(t *testing.T) {
	s, _, f := uploadServer(t)
	s.Registry = func() RegView { return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja"}}} }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"dev.env", "A=ENVGUARD_CANARY_nf_d1\n"}, part{"hml.env", "A=ENVGUARD_CANARY_nf_h1\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	dir := t.TempDir()
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {"nova"}, "pasta-0": {""}, "tag-0": {"dev"}, "pasta-1": {dir}, "tag-1": {"hml"}}
	code, page := postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusBadRequest || !strings.Contains(page, "escreva a pasta do projeto novo") || !strings.Contains(page, `<option value="nova" selected>`) {
		t.Fatalf("projeto novo sem pasta = %d", code)
	}
	form.Set("pasta-0", dir)
	if code, _ := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusOK {
		t.Fatalf("guardar = %d", code)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linked["a-organizar/dev.env.enc"] != dir || f.linked["a-organizar/hml.env.enc"] != dir {
		t.Fatalf("ligações = %v", f.linked)
	}
}
