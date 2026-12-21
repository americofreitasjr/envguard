package homepage

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/americofreitasjr/envguard/internal/gitinfo"
)

// T181 (doc 06 §31.6): the Último uso column says "aberto" for an edit
// approved and closed without saving, "editado" for a save; audits before it
// keep "editor".
func TestLastUseLabels(t *testing.T) {
	for op, want := range map[string]string{"edit-open": "aberto", "edited": "editado", "edit": "editor", "run": "run"} {
		if got := lastOpLabel(op); got != want {
			t.Errorf("%s: %q, quero %q", op, got, want)
		}
	}
}

func regApp(cloneA string) func() RegView {
	return func() RegView {
		return RegView{Projects: []RegProject{{
			ID: "0123456789abcdef", Name: "Aplicativo", Entry: "github.com/acme/app", Machines: 1, Here: true,
			Folders: []RegFolder{{Machine: "DEV", Path: cloneA, Mine: true}},
		}}}
	}
}

// T176 (doc 06 §31.1, decision 69): without a search the cards come closed
// (unless there is one project only); the search finds the name given in
// Renomear and opens the cards that match; the search field is bound to the
// script that filters while typing, which compares only names on the page.
func TestSearchAndClosedCards(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	s.Registry = regApp(cloneA)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Count(page, `<details class="grp" open`) != 0 || strings.Count(page, `<details class="grp"`) < 2 {
		t.Error("sem busca, os cartões deveriam vir recolhidos")
	}
	if !strings.Contains(page, `name="q" value="" placeholder="Buscar projeto, arquivo ou variável" data-eg="buscar"`) {
		t.Error("o campo de busca não está ligado ao filtro ao digitar")
	}
	for _, m := range regexp.MustCompile(`data-busca="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], canary) || strings.Contains(m[1], "envguard:v1:") {
			t.Fatal("o filtro recebeu um valor")
		}
	}
	// The registry name: "Aplicativo" is in no path nor file name.
	page, _ = do(t, http.MethodGet, u+"/projetos?q=aplicativo", http.StatusOK)
	at := strings.Index(page, `<span class="name">Aplicativo</span>`)
	if at < 0 || !open2(page, at) || !strings.Contains(page, ">dev.env.enc<") {
		t.Error("a busca pelo nome do registro não achou o projeto aberto")
	}
	if strings.Contains(page, ">prd.env.enc<") {
		t.Error("a busca pelo nome trouxe arquivos de outro projeto")
	}
}

// T176: a single project comes open.
func TestSingleProjectOpen(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Count(page, `<details class="grp"`) != 1 || strings.Count(page, `<details class="grp" open`) != 1 {
		t.Error("com um projeto só, o cartão deveria vir aberto")
	}
}

// T182 (doc 06 §31.7): a .env or .env.local left in the registered folder
// of this computer lights the Início and the "Com aviso" filter; models do
// not count, nor links; the content is not read (an unreadable file counts).
func TestForgottenEnvInProjectFolder(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	s.Registry = regApp(cloneA)
	u, stop := serve(t, s)
	defer stop()
	home, _ := do(t, http.MethodGet, u, http.StatusOK)
	if strings.Contains(home, ".env sem proteção") {
		t.Fatal("aviso sem arquivo esquecido")
	}
	local := filepath.Join(cloneA, ".env.local")
	if err := os.WriteFile(local, []byte("K=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		_ = os.Chmod(local, 0) // never read: only its name counts
		defer os.Chmod(local, 0o600)
	}
	_ = os.WriteFile(filepath.Join(cloneA, ".env.example"), []byte("K=exemplo\n"), 0o600)
	_ = os.Symlink(filepath.Join(cloneA, "fora"), filepath.Join(cloneA, ".env.prod"))
	_ = os.MkdirAll(filepath.Join(cloneA, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(cloneA, "sub", ".env"), []byte("K=1\n"), 0o600)

	home, _ = do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(home, "<b>.env sem proteção em Aplicativo</b>") || !strings.Contains(home, "Um agente de IA consegue ler esse arquivo (.env.local).") {
		t.Errorf("Início sem o aviso do .env esquecido: %s", between(home, ".env sem", "</div>"))
	}
	if !strings.Contains(home, "Use Adicionar arquivo… e escolha .env.local.") {
		t.Error("sem a dica de Adicionar arquivo…")
	}
	if !strings.Contains(home, `enviar_para=0123456789abcdef#enviar">Adicionar arquivo…`) {
		t.Error("o aviso não leva a Adicionar arquivo…")
	}
	for _, bad := range []string{".env.example", ".env.prod", "sub/.env"} {
		if strings.Contains(between(home, ".env sem proteção", "</div>"), bad) {
			t.Errorf("%s contou", bad)
		}
	}
	page, _ := do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	if !strings.Contains(page, `<span class="name">Aplicativo</span>`) || !strings.Contains(page, "<b>.env sem proteção nesta pasta</b>") {
		t.Error("Com aviso não mostra o projeto com .env esquecido")
	}
	if strings.Contains(page, `Com aviso · 0`) {
		t.Error("a contagem de Com aviso não inclui o .env esquecido")
	}
	// A .env: Proteger, on that folder.
	if err := os.WriteFile(filepath.Join(cloneA, ".env"), []byte("K=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, _ = do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(home, "proteger="+url.QueryEscape(cloneA)+`#proteger">Proteger`) {
		t.Errorf("com .env, o aviso deveria levar a Proteger: %s", between(home, ".env sem", "</a>"))
	}
	// Proteger takes only the .env: .env.local still goes by Adicionar
	// arquivo….
	if !strings.Contains(home, "(.env, .env.local). Para .env.local, use Adicionar arquivo… no projeto.") {
		t.Errorf("com .env e .env.local, falta a dica do .env.local: %s", between(home, ".env sem", "</a>"))
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	if !strings.Contains(between(page, "<b>.env sem proteção nesta pasta</b>", "</div>"), "Para .env.local, use Adicionar arquivo… no projeto.") {
		t.Error("o cartão com .env e .env.local não diz como proteger o .env.local")
	}
}

func between(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i:], to)
	if j < 0 {
		return s[i:]
	}
	return s[i : i+j+len(to)]
}

// cardUpload is a multipart body with the fields in the given order: name
// "arquivo:<file>" is a file, any other name a field.
func cardUpload(t *testing.T, fields [][2]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		if name, ok := strings.CutPrefix(f[0], "arquivo:"); ok {
			fw, _ := w.CreateFormFile("arquivo", name)
			_, _ = fw.Write([]byte(f[1]))
			continue
		}
		_ = w.WriteField(f[0], f[1])
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

// T177 (doc 06 §31.2): "Adicionar arquivo…" on the card opens the upload
// with the project: titled with its name, without the tabs, the project
// right after the anti-CSRF field. The upload comes to Conferir with it
// chosen; an unknown project is refused; the anti-CSRF field is still the
// first part.
func TestAddFileToProject(t *testing.T) {
	s, _, f := uploadServer(t)
	here := t.TempDir()
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "aaaa1111aaaa1111", Name: "loja-api", Entry: "github.com/voce/loja", Folders: []RegFolder{{Machine: "este", Path: here, Mine: true}}, Here: true},
			{ID: "bbbb2222bbbb2222", Name: "Pagamentos", Entry: "github.com/voce/pagamentos"},
		}}
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, `projetos?enviar_para=aaaa1111aaaa1111#enviar">Adicionar arquivo…</a>`) {
		t.Fatal("o cartão não tem Adicionar arquivo…")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	page, _ = do(t, http.MethodGet, u+"/projetos?enviar_para=aaaa1111aaaa1111", http.StatusOK)
	modal := between(page, `id="enviar"`, "</form>")
	if !strings.Contains(modal, "Adicionar arquivos a <b>loja-api</b>") || strings.Contains(modal, "Pasta do projeto</a>") {
		t.Error("o envio pelo cartão deveria ter o nome do projeto e nenhuma aba")
	}
	if !strings.Contains(modal, `<input type="hidden" name="csrf" value="`+csrf+`"><input type="hidden" name="projeto" value="aaaa1111aaaa1111">`) {
		t.Error("o projeto deveria vir logo depois do CSRF")
	}

	// Unknown project: refused, nothing stored.
	body, ctype := cardUpload(t, [][2]string{{"csrf", csrf}, {"projeto", "ffffffffffffffff"}, {"arquivo:dev.env", "A=" + canary + "\n"}})
	if code, page, _ := postUpload(t, u, "", body, ctype); code != http.StatusBadRequest || !strings.Contains(page, "esse projeto não existe mais") {
		t.Errorf("projeto desconhecido = %d", code)
	}
	// The project before the anti-CSRF field: refused.
	body, ctype = cardUpload(t, [][2]string{{"projeto", "aaaa1111aaaa1111"}, {"csrf", csrf}, {"arquivo:dev.env", "A=" + canary + "\n"}})
	if code, _, _ := postUpload(t, u, "", body, ctype); code != http.StatusForbidden {
		t.Errorf("CSRF depois do projeto = %d", code)
	}
	f.mu.Lock()
	stored := len(f.stored)
	f.mu.Unlock()
	if stored != 0 {
		t.Fatalf("recusado e guardado: %d", stored)
	}

	body, ctype = cardUpload(t, [][2]string{{"csrf", csrf}, {"projeto", "aaaa1111aaaa1111"}, {"arquivo:.env.prd", "A=" + canary + "\n"}})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)
	if id == nil || !strings.Contains(page, `<option value="aaaa1111aaaa1111" selected>loja-api</option>`) {
		t.Fatal("Conferir não veio com o projeto escolhido")
	}
	// Guardar: 4 steps in all (Adicionar arquivo… → escolher → Continuar → Guardar).
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {"aaaa1111aaaa1111"}, "tag-0": {"prd"}}
	if code, _ := postForm(t, u+"/enviar/destino?envio="+id[1], form); code != http.StatusOK {
		t.Fatalf("guardar = %d", code)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linked["a-organizar/.env.prd.enc"] != "projeto:aaaa1111aaaa1111" {
		t.Fatalf("ligações = %v", f.linked)
	}
}

// T178 (doc 06 §31.3): after saving in the editor, the home goes back to
// Projetos with the search and the filter of the page, kept by the server
// with the operation; the result is the short sentence. The way back never
// comes from the page: a "volta" field is ignored.
func TestEditBackKeepsSearch(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	const page1 = "http://127.0.0.1:41001/a/primeira"
	const saved = "Salvo em api-pagamentos (.env): 1 alterada, 1 nova. Reinicie o comando para usar os valores novos."
	decided := make(chan struct{})
	s.Edit = func(w *Window, file, key string) (string, error) {
		w.Open(page1)
		<-decided
		return saved, nil
	}
	u, stop := serve(t, s)
	defer stop()
	hu, _ := url.Parse(u)
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := do(t, http.MethodGet, u+"/projetos?q=pagamentos&filtro=aviso", http.StatusOK)
	if !strings.Contains(body, `<input type="hidden" name="q" value="pagamentos"><input type="hidden" name="filtro" value="aviso">`) {
		t.Fatal("o Editar não leva a busca e o filtro")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := c.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}, "q": {"pagamentos"}, "filtro": {"aviso"}, "volta": {"http://evil.example/"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	close(decided)
	r, err := c.Get(u + "/volta")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != hu.Path+"/projetos?filtro=aviso&q=pagamentos" {
		t.Fatalf("volta = %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	if b, _ := do(t, http.MethodGet, u+"/projetos?filtro=aviso&q=pagamentos", http.StatusOK); !strings.Contains(b, saved) {
		t.Fatal("a home não mostrou a frase do salvo")
	}

	// An edit that ends before any page (an error, a file gone) keeps them too.
	s.Edit = func(w *Window, file, key string) (string, error) { return "Nenhuma alteração.", nil }
	resp, err = c.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}, "q": {"pagamentos"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, hu.Path+"/projetos?") || !strings.Contains(loc, "q=pagamentos") || !strings.Contains(loc, "aviso=") {
		t.Fatalf("resultado sem a busca: %s", loc)
	}
}

func TestListQuery(t *testing.T) {
	if got := listQuery("  loja ", "aviso"); got != "filtro=aviso&q=loja" {
		t.Error(got)
	}
	if got := listQuery("", "outro"); got != "" {
		t.Error(got)
	}
	if got := listQuery(strings.Repeat("a", 300), ""); len(got) != len("q=")+200 {
		t.Error(len(got))
	}
	// Cut at 200 bytes, never in the middle of a letter.
	v, _ := url.ParseQuery(listQuery("a"+strings.Repeat("ç", 150), ""))
	if q := v.Get("q"); !utf8.ValidString(q) || len(q) != 199 {
		t.Errorf("busca cortada no meio de uma letra: %q", q)
	}
}

// T179 (doc 06 §31.4): in Conferir, "Escolher a pasta…" of a new project
// keeps what was typed on the lines, opens the folder picker and comes back
// with the folder chosen; the refusals of the picker apply (the root, a
// folder with other projects inside).
func TestUploadNewProjectFolderByPicker(t *testing.T) {
	s, _, f := uploadServer(t)
	parent := t.TempDir()
	here := filepath.Join(parent, "loja")
	_ = os.MkdirAll(here, 0o755)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/voce/loja", Folders: []RegFolder{{Machine: "este", Path: here, Mine: true}}, Here: true},
		}}
	}
	u, stop := serve(t, s)
	defer stop()
	hu, _ := url.Parse(u)
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"dev.env", "A=" + canary + "_1\n"}, part{"hml.env", "A=" + canary + "_2\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, `name="acao" value="escolher-1" formnovalidate>Escolher a pasta…</button>`) {
		t.Fatal("Conferir sem Escolher a pasta…")
	}
	// Enter in a field of Conferir uses the first submit button of the
	// form: Guardar, never "Escolher a pasta…" of the first line.
	conferir := between(page, `/enviar/destino?envio=`, "</form>")
	if m := regexp.MustCompile(`<button[^>]*type="submit"[^>]*>`).FindString(conferir); !strings.Contains(m, `value="guardar"`) {
		t.Errorf("o primeiro botão de Conferir (o do Enter) é %s", m)
	}
	if !strings.Contains(page, "<b>Tag</b>: o ambiente (dev, prd…) usado em <code>envguard run &lt;tag&gt;</code>.</p>") || !strings.Contains(page, "<summary>Mais sobre tag e padrão</summary>") {
		t.Error("a ajuda da tag deveria ser uma linha, com o resto em Mais sobre tag e padrão")
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.PostForm(u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"escolher-1"},
		"projeto-0": {"aaaa1111aaaa1111"}, "tag-0": {"dev"}, "projeto-1": {"nova"}, "tag-1": {"homolog"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := hu.Path + "/projetos?escolher=envio&envio=" + id + "&linha=1#seletor"
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != want {
		t.Fatalf("Escolher a pasta… = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	pick := u + "/projetos?escolher=envio&envio=" + id + "&linha=1"
	// The root and a folder with Loja inside are refused.
	for _, dir := range []string{string(filepath.Separator), parent} {
		pg, _ := do(t, http.MethodGet, pick+"&em="+url.QueryEscape(dir), http.StatusOK)
		if !strings.Contains(pg, "Escolher a pasta do projeto novo") || strings.Contains(pg, `action="`+hu.Path+`/enviar/pasta?envio=`+id+`" style="display:inline"`) {
			t.Errorf("%s: o seletor deveria recusar", dir)
		}
		if !strings.Contains(pg, `<div class="warnbox" style="margin:0">`) {
			t.Errorf("%s: sem o motivo da recusa", dir)
		}
		if strings.Contains(pg, `id="enviar-destino"`) {
			t.Error("o Conferir abriu junto com o seletor")
		}
	}
	if code, _ := postForm(t, u+"/enviar/pasta?envio="+id, url.Values{"csrf": {csrf}, "linha": {"1"}, "pasta": {parent}}); code != http.StatusBadRequest {
		t.Errorf("pasta com outro projeto dentro = %d", code)
	}
	nova := filepath.Join(t.TempDir(), "homolog")
	_ = os.MkdirAll(nova, 0o755)
	pg, _ := do(t, http.MethodGet, pick+"&em="+url.QueryEscape(nova), http.StatusOK)
	if !strings.Contains(pg, `<input type="hidden" name="linha" value="1"><input type="hidden" name="pasta" value="`+nova+`"><button class="btn primary" type="submit">Escolher esta pasta</button>`) {
		t.Fatal("o seletor não oferece a pasta")
	}
	resp, err = c.PostForm(u+"/enviar/pasta?envio="+id, url.Values{"csrf": {csrf}, "linha": {"1"}, "pasta": {nova}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, hu.Path+"/projetos?envio="+id) {
		t.Fatalf("Escolher esta pasta = %d %s", resp.StatusCode, loc)
	}
	pg, _ = do(t, http.MethodGet, u+"/projetos?envio="+id, http.StatusOK)
	for _, want := range []string{
		`<option value="aaaa1111aaaa1111" selected>Loja</option>`, `name="tag-0" value="dev"`, // line 0 kept
		`name="pasta-1" value="` + nova + `"`, `name="tag-1" value="homolog"`, `<option value="nova" selected>`,
	} {
		if !strings.Contains(pg, want) {
			t.Errorf("Conferir perdeu %q", want)
		}
	}
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {"aaaa1111aaaa1111"}, "tag-0": {"dev"}, "projeto-1": {"nova"}, "pasta-1": {nova}, "tag-1": {"homolog"}}
	if code, pg := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusOK {
		t.Fatalf("guardar = %d %s", code, between(pg, "err-msg", "</div>"))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linked["a-organizar/hml.env.enc"] != nova || f.linked["a-organizar/dev.env.enc"] != "projeto:aaaa1111aaaa1111" {
		t.Fatalf("ligações = %v", f.linked)
	}
}

// T180 (doc 06 §31.5, R27): the Feito screen offers to delete a sent file
// still in Downloads only with the same name, size and hash, a regular file
// and not a link; Apagar checks the hash again before deleting and the audit
// gets only the path; a name with ../ uses only its last component; only the
// folders given are looked at (in the WSL, the current Windows user's).
func TestRemoveOriginalAfterUpload(t *testing.T) {
	s, _, _ := uploadServer(t)
	root := t.TempDir()
	dl := filepath.Join(root, "Downloads")
	other := filepath.Join(root, "outro-usuario", "Downloads")
	for _, d := range []string{dl, other} {
		_ = os.MkdirAll(d, 0o755)
	}
	s.Downloads = func() []string { return []string{dl} }
	var mu sync.Mutex
	var removed []string
	s.OriginalRemoved = func(path string) error {
		mu.Lock()
		defer mu.Unlock()
		removed = append(removed, path)
		return nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dev, prd, hml, stg, up, qa := "A="+canary+"_dev\n", "A="+canary+"_prd\n", "A="+canary+"_hml\n", "A="+canary+"_stg\n", "A="+canary+"_up\n", "A="+canary+"_qa\n"
	write(filepath.Join(dl, "dev.env"), dev)                                   // same: offered
	write(filepath.Join(dl, "qa.env"), qa)                                     // same: offered
	write(filepath.Join(dl, "prd.env"), strings.Replace(prd, "prd", "xyz", 1)) // same size, other content
	write(filepath.Join(other, "hml.env"), hml)                                // another user's Downloads
	_ = os.Symlink(filepath.Join(other, "hml.env"), filepath.Join(dl, "stg.env"))
	write(filepath.Join(root, "up.env"), up) // ../up.env from Downloads: never looked at
	write(filepath.Join(other, "stg.env"), stg)

	body, ctype := multipartBody(t, csrf, true, part{"dev.env", dev}, part{"prd.env", prd}, part{"hml.env", hml}, part{"stg.env", stg}, part{"../up.env", up}, part{"qa.env", qa})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	code, _ := postForm(t, u+"/enviar/destino?envio="+id, url.Values{"csrf": {csrf}, "acao": {"guardar"}})
	if code != http.StatusOK {
		t.Fatalf("guardar = %d", code)
	}
	done, _ := do(t, http.MethodGet, u+"/projetos?envio="+id, http.StatusOK)
	if strings.Count(done, "ainda está em Downloads, com o mesmo conteúdo.") != 2 || !strings.Contains(done, "<b>dev.env</b> ainda está em Downloads") || !strings.Contains(done, "<b>qa.env</b> ainda está em Downloads") {
		t.Fatalf("oferta errada: %s", between(done, `id="destino-t"`, `class="actions"`))
	}
	if !strings.Contains(done, "Apague os arquivos originais.") {
		t.Error("os que não foram achados perdem o aviso de hoje")
	}
	if strings.Contains(done, canary) {
		t.Fatal("valor na página")
	}
	idx := regexp.MustCompile(`name="i" value="(\d+)"`).FindAllStringSubmatch(done, -1)
	i, iqa := idx[0][1], idx[1][1]

	// Changed after the offer: Apagar checks again and deletes nothing.
	write(filepath.Join(dl, "qa.env"), strings.Replace(qa, "qa", "QA", 1))
	if code, pg := postForm(t, u+"/enviar/apagar?envio="+id, url.Values{"csrf": {csrf}, "i": {iqa}}); code != http.StatusBadRequest || !strings.Contains(pg, "nada foi apagado") {
		t.Errorf("hash diferente = %d", code)
	}
	if _, err := os.Stat(filepath.Join(dl, "qa.env")); err != nil {
		t.Fatal("apagou um arquivo diferente do enviado")
	}
	if code, _ := postForm(t, u+"/enviar/apagar?envio="+id, url.Values{"i": {i}}); code != http.StatusForbidden {
		t.Errorf("sem CSRF = %d", code)
	}
	code, pg := postForm(t, u+"/enviar/apagar?envio="+id, url.Values{"csrf": {csrf}, "i": {i}})
	if code != http.StatusOK || !strings.Contains(pg, "dev.env foi apagado de Downloads.") {
		t.Fatalf("apagar = %d", code)
	}
	if _, err := os.Stat(filepath.Join(dl, "dev.env")); !os.IsNotExist(err) {
		t.Fatal("o original continua em Downloads")
	}
	for _, keep := range []string{filepath.Join(dl, "prd.env"), filepath.Join(other, "hml.env"), filepath.Join(root, "up.env"), filepath.Join(other, "stg.env")} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s sumiu", keep)
		}
	}
	mu.Lock()
	if len(removed) != 1 || removed[0] != filepath.Join(dl, "dev.env") {
		t.Errorf("auditoria = %v", removed)
	}
	mu.Unlock()
	// No original left to offer: the next Feito drops the upload.
	if pg, _ := do(t, http.MethodGet, u+"/projetos?envio="+id, http.StatusOK); strings.Contains(pg, "ainda está em Downloads") {
		t.Error("oferta depois de apagar")
	}
	s.mu.Lock()
	left := s.uploads[id]
	s.mu.Unlock()
	if left != nil {
		t.Error("o envio continua na memória depois de apagar")
	}
	if code, _ := postForm(t, u+"/enviar/apagar?envio="+id, url.Values{"csrf": {csrf}, "i": {i}}); code != http.StatusBadRequest {
		t.Errorf("apagar de novo = %d", code)
	}
}

func TestOriginalName(t *testing.T) {
	for in, want := range map[string]string{"dev.env": "dev.env", "../dev.env": "dev.env", `..\..\dev.env`: "dev.env", "..": "", "a..env": "", "c:dev.env": ""} {
		if got := originalName(in); got != want {
			t.Errorf("%q: %q, quero %q", in, got, want)
		}
	}
}

// remoteGit answers git questions with a remote that carries a token in the
// address, as "git remote get-url" may.
type remoteGit struct{ root, remote string }

func (g remoteGit) Toplevel(dir string) string {
	if strings.HasPrefix(dir, g.root) {
		return g.root
	}
	return ""
}
func (g remoteGit) Origin(string) string { return g.remote }
func (g remoteGit) FilesState(string, []string) gitinfo.State {
	return gitinfo.State{Uncommitted: map[string]bool{}, Ignored: map[string]bool{}, Untracked: map[string]bool{}}
}
func (g remoteGit) Hooks(string) string { return "" }

// T176 (doc 06 §31.1): the names the filter compares are those the page
// shows: the address of the project's git remote, which is not shown and may
// carry a token, never goes to the page.
func TestSearchNamesWithoutRemote(t *testing.T) {
	s, dir, _ := setup(t)
	s.Git = remoteGit{root: filepath.Join(dir, "api-pagamentos"), remote: "https://ana:" + canary + "-token@github.com/ana/api.git"}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, `data-busca="`) {
		t.Fatal("sem os nomes do filtro")
	}
	if strings.Contains(page, canary) || strings.Contains(page, "github.com/ana/api") {
		t.Error("o endereço do remote foi para a página")
	}
}
