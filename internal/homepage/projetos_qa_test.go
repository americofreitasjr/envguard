package homepage

import (
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Adicionar pasta (doc 06 §24.6, §24.7, R35): the root and the home folder
// are refused; a folder of another project needs the confirmation that names
// it; links and hidden folders are not opened by the address; ~ is the home
// folder; an error keeps the picker open, with the error once.
func TestAddFolderGuards(t *testing.T) {
	s, _, _ := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	loja, painel := filepath.Join(home, "loja"), filepath.Join(home, "painel")
	for _, d := range []string{loja, painel, filepath.Join(home, ".oculta"), filepath.Join(home, "proj", "sub")} {
		_ = os.MkdirAll(d, 0o755)
	}
	_ = os.Symlink(loja, filepath.Join(home, "atalho"))
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "local/loja", Here: true, Folders: []RegFolder{{Path: loja, Mine: true}}},
			{ID: "bbbb2222bbbb2222", Name: "Painel", Entry: "local/painel"},
		}}
	}
	var mu sync.Mutex
	var added []string
	s.AddFolder = func(id, dir string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		added = append(added, id+"|"+dir)
		return dir + " agora é uma pasta.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	pick := u + "/projetos?escolher=projeto&projeto=bbbb2222bbbb2222&em="
	page, _ := do(t, http.MethodGet, pick+url.QueryEscape(home), http.StatusOK)
	if !strings.Contains(page, "não pode ser a pasta de um projeto") || strings.Contains(page, "Escolher esta pasta") {
		t.Error("a pasta pessoal aparece como escolha")
	}
	page, _ = do(t, http.MethodGet, pick+url.QueryEscape(loja), http.StatusOK)
	if !strings.Contains(page, "Esta pasta já é de Loja.") || !strings.Contains(page, `name="tirar" value="aaaa1111aaaa1111"`) || !strings.Contains(page, "Tirar de Loja e escolher") {
		t.Error("a pasta de outro projeto não pede confirmação")
	}
	for _, bad := range []string{filepath.Join(home, "atalho"), filepath.Join(home, ".oculta")} {
		page, _ = do(t, http.MethodGet, pick+url.QueryEscape(bad), http.StatusOK)
		if !strings.Contains(page, `<span class="grow path mono">`+home+`</span>`) || (!strings.Contains(page, "atalhos") && !strings.Contains(page, "ocultas")) {
			t.Errorf("o seletor abriu %s", bad)
		}
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	post := func(form url.Values) (int, string) {
		form.Set("csrf", csrf)
		form.Set("projeto", "bbbb2222bbbb2222")
		return postValues(t, u+"/projeto/pasta", form)
	}
	for _, dir := range []string{"/", home, filepath.Dir(home), filepath.Join(home, "atalho"), filepath.Join(home, ".oculta")} {
		if code, page := post(url.Values{"pasta": {dir}}); code != http.StatusBadRequest || !strings.Contains(page, `id="seletor"`) {
			t.Errorf("pasta %s aceita (%d) ou o seletor fechou", dir, code)
		}
	}
	code, page := post(url.Values{"pasta": {loja}})
	if code != http.StatusBadRequest || !strings.Contains(page, "já é uma pasta de Loja") || !strings.Contains(page, "Tirar de Loja e escolher") {
		t.Fatalf("pasta de outro projeto sem confirmação = %d", code)
	}
	if strings.Count(page, "já é uma pasta de Loja") != 1 {
		t.Error("o erro aparece mais de uma vez")
	}
	if code, _ := post(url.Values{"pasta": {loja}, "tirar": {"aaaa1111aaaa1111"}}); code != http.StatusOK {
		t.Fatalf("pasta confirmada = %d", code)
	}
	if code, _ := post(url.Values{"pasta": {"~/proj/sub"}}); code != http.StatusOK {
		t.Fatalf("pasta com ~ = %d", code)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"bbbb2222bbbb2222|" + loja, "bbbb2222bbbb2222|" + filepath.Join(home, "proj", "sub")}
	if strings.Join(added, ",") != strings.Join(want, ",") {
		t.Fatalf("pastas adicionadas = %v", added)
	}
}

// Renomear refuses the name of another project; Renomear and Juntar keep
// their modal open with the error, shown once.
func TestRenameJoinErrorsStayInModal(t *testing.T) {
	s, _, _ := setup(t)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "local/loja"},
			{ID: "bbbb2222bbbb2222", Name: "Pagamentos", Entry: "local/pagamentos"},
		}}
	}
	var mu sync.Mutex
	renamed := 0
	s.RenameProject = func(id, name string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		renamed++
		return "Loja agora se chama " + name + ".", nil
	}
	s.JoinProject = func(into, from string) (string, error) {
		return "", errAs("os dois projetos têm .env.enc; exclua um deles antes de juntar")
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?juntar=aaaa1111aaaa1111", http.StatusOK)
	if strings.Contains(page, "local/pagamentos") || strings.Contains(page, "renomeie") {
		t.Error("Juntar mostra a entrada do cofre ou manda renomear")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	code, page := postValues(t, u+"/projeto/renomear", url.Values{"csrf": {csrf}, "projeto": {"aaaa1111aaaa1111"}, "nome": {" pagamentos "}})
	if code != http.StatusBadRequest || !strings.Contains(page, `id="renomear"`) || !strings.Contains(page, `value=" pagamentos "`) ||
		strings.Count(page, "já existe um projeto chamado Pagamentos") != 1 {
		t.Fatalf("nome repetido = %d", code)
	}
	code, page = postValues(t, u+"/projeto/juntar", url.Values{"csrf": {csrf}, "projeto": {"aaaa1111aaaa1111"}, "outro": {"bbbb2222bbbb2222"}})
	if code != http.StatusBadRequest || !strings.Contains(page, `id="juntar"`) || strings.Count(page, "exclua um deles antes de juntar") != 1 {
		t.Fatalf("juntar com conflito = %d", code)
	}
	code, page = postValues(t, u+"/projeto/renomear", url.Values{"csrf": {csrf}, "projeto": {"aaaa1111aaaa1111"}, "nome": {"Loja Nova"}})
	if code != http.StatusOK || strings.Contains(page, `id="renomear"`) {
		t.Fatalf("renomear = %d, ou o modal continuou aberto", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if renamed != 1 {
		t.Fatalf("renomeou %d vezes", renamed)
	}
}

type errAs string

func (e errAs) Error() string { return string(e) }

// With a search or a filter, registry projects without a matching file do not
// show, and an empty result says so; without them, an empty project says it
// has no files instead of an empty table.
func TestProjectsFilterHidesEmpty(t *testing.T) {
	s, _, _ := setup(t)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Vazio", Entry: "local/vazio"}}}
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, `<span class="name">Vazio</span>`) || !strings.Contains(page, "Nenhum arquivo neste projeto") {
		t.Error("projeto vazio sem a frase de vazio")
	}
	for _, q := range []string{"?q=xyz", "?filtro=aviso"} {
		page, _ = do(t, http.MethodGet, u+"/projetos"+q, http.StatusOK)
		if strings.Contains(page, `<span class="name">Vazio</span>`) || !strings.Contains(page, "Nenhum arquivo com esses filtros.") {
			t.Errorf("%s: projeto vazio aparece ou falta a frase de vazio", q)
		}
	}
}

// Conferir: a folder that does not exist is refused on its line; a file sent
// again keeps its own name in the project (not the -2 of A organizar); the
// final screen names the project, not its place in the vault; only invalid
// files say that nothing was stored.
func TestUploadNamesAndFolders(t *testing.T) {
	s, _, f := uploadServer(t)
	here := t.TempDir()
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Painel Web", Entry: "local/painel-web", Here: true, Folders: []RegFolder{{Path: here, Mine: true}}}}}
	}
	var mu sync.Mutex
	var names []string
	link := s.OrganizeLink
	s.OrganizeLink = func(rel, project, d, name, tag string, merge bool) (string, error) {
		mu.Lock()
		names = append(names, name)
		mu.Unlock()
		if _, err := link(rel, project, d, name, tag, merge); err != nil {
			return "", err
		}
		return filepath.Base(rel) + " ligado a local/painel-web", nil
	}
	store := s.UploadStore
	s.UploadStore = func(name string, data []byte) (string, string, error) {
		rel, tag, err := store(name, data)
		if name == "qa.env" {
			rel = "a-organizar/qa-2.env.enc"
			f.mu.Lock()
			f.stored[rel] = string(data)
			f.mu.Unlock()
		}
		return rel, tag, err
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"qa.env", "A=ENVGUARD_CANARY_qa_1\n"}, part{"stage.env", "A=ENVGUARD_CANARY_st_1\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	missing := filepath.Join(t.TempDir(), "nao", "existe") // absolute on every system
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {"aaaa1111aaaa1111"}, "tag-0": {"qa"}, "projeto-1": {"nova"}, "pasta-1": {missing}, "tag-1": {"stage"}}
	code, page := postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusBadRequest || !strings.Contains(page, "a pasta não existe: "+html.EscapeString(missing)) || !strings.Contains(page, "confira as linhas marcadas") {
		t.Fatalf("pasta inexistente = %d", code)
	}
	if strings.Count(page, "confira as linhas marcadas") != 1 {
		t.Error("o erro aparece mais de uma vez")
	}
	form.Set("projeto-1", "")
	code, page = postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusOK || !strings.Contains(page, "✓ qa.env.enc ligado a Painel Web") || strings.Contains(page, "local/painel-web") {
		t.Fatalf("tela final (%d) sem o nome do projeto", code)
	}
	mu.Lock()
	if len(names) != 1 || names[0] != "qa.env.enc" {
		t.Errorf("nomes pedidos = %q", names)
	}
	mu.Unlock()

	body, ctype = multipartBody(t, csrf, true, part{"vazio.env", "# nada\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	if !strings.Contains(page, "Nada foi guardado") || !strings.Contains(page, "Enviar outros arquivos") || strings.Contains(page, "já estão cifrados") {
		t.Error("envio sem arquivos válidos diz que eles estão no cofre")
	}
}

// The search applies to "A organizar" and to the Excluir list; the Excluir
// list names the project by its registry name; Ligar answers with the name.
func TestOrganizeFilteredAndNamed(t *testing.T) {
	s, _, _ := uploadServer(t)
	s.Delete = func(*Window, []string) (string, error) { return "", nil }
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja API Ação", Entry: "local/loja"}}}
	}
	link := s.OrganizeLink
	s.OrganizeLink = func(rel, project, d, name, tag string, merge bool) (string, error) {
		if _, err := link(rel, project, d, name, tag, merge); err != nil {
			return "", err
		}
		return filepath.Base(rel) + " ligado a local/loja", nil
	}
	u, stop := serve(t, s)
	defer stop()
	_, _, _ = s.UploadStore("dev.env", []byte("A="+canary+"\n"))
	_, _, _ = s.UploadStore("prd.env", []byte("A="+canary+"\n"))
	page, _ := do(t, http.MethodGet, u+"/projetos?q=prd", http.StatusOK)
	if !strings.Contains(page, "A organizar · 1") || strings.Contains(page, "dev.env.enc") {
		t.Error("a busca não filtrou A organizar nem o Excluir")
	}
	if !strings.Contains(page, "Marcados: ") {
		t.Error("Excluir sem o contador de marcados")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	code, page := postValues(t, u+"/organizar/ligar", url.Values{"csrf": {csrf}, "arquivo": {"a-organizar/dev.env.enc"}, "projeto": {"aaaa1111aaaa1111"}, "tag": {"dev"}})
	if code != http.StatusOK || !strings.Contains(page, "dev.env.enc ligado a Loja API Ação") {
		t.Fatalf("ligar = %d, sem o nome do projeto", code)
	}
}

// The Excluir list names a registry project by its name, not by the folder.
func TestDeleteListUsesProjectName(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	s.Delete = func(*Window, []string) (string, error) { return "", nil }
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "0123456789abcdef", Name: "Loja API Ação", Entry: "github.com/acme/app", Here: true,
			Folders: []RegFolder{{Path: cloneA, Mine: true}}}}}
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, `<b>Loja API Ação</b><br><span class="mono">dev.env.enc</span>`) {
		t.Error("Excluir não usa o nome do projeto")
	}
}
