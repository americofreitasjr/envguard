package homepage

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func postValues(t *testing.T, u string, form url.Values) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// T96 with the registry (doc 06 §24.6): one block per project with its
// folders, this machine's first; files of the project's entry under it.
func TestProjectsByRegistry(t *testing.T) {
	s, _, _, cloneA, cloneB, _, _ := groupServer(t)
	var mu sync.Mutex
	var added [][2]string
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{
			ID: "0123456789abcdef", Name: "Aplicativo", Entry: "github.com/acme/app", Default: "dev.env.enc", Machines: 2, Here: true,
			Folders: []RegFolder{{Machine: "DEV · Windows", Path: cloneA, Mine: true}, {Machine: "Notebook", Path: "/home/ana/src/app"}},
		}}, Migrate: &MigratePlan{Rows: []MigrateRow{{Entry: "local/antigo", Name: "antigo"}}}}
	}
	s.AddFolder = func(id, dir string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		added = append(added, [2]string{id, dir})
		return "ok", nil
	}
	s.RenameProject = func(id, name string) (string, error) { return "renomeado", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	at := strings.Index(page, `<span class="name">Aplicativo</span>`)
	if at < 0 {
		t.Fatal("bloco do projeto ausente")
	}
	end := strings.Index(page[at:], "</details>") + at
	block := page[at:end]
	for _, want := range []string{"2 pastas em 2 computadores", "DEV · Windows", cloneA, "Notebook", "este computador", "Adicionar pasta deste computador", ">dev.env.enc<", `<span class="tag ok">padrão</span>`} {
		if !strings.Contains(block, want) {
			t.Errorf("bloco sem %q", want)
		}
	}
	// The vault file appears once, under the project, not under each clone.
	if strings.Count(page, ">dev.env.enc<") != 2 || strings.Contains(page, `<span class="path">`+cloneB+`</span>`) {
		t.Error("o arquivo do projeto apareceu fora do bloco")
	}
	if !strings.Contains(page, `href="#migrar"`) || !strings.Contains(page, `id="migrar"`) {
		t.Error("aviso da migração ausente")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if code, _ := postValues(t, u+"/projeto/pasta", url.Values{"csrf": {csrf}, "projeto": {"ffffffffffffffff"}, "pasta": {cloneB}}); code != http.StatusBadRequest {
		t.Errorf("projeto fora da lista: %d", code)
	}
	if code, _ := postValues(t, u+"/projeto/pasta", url.Values{"csrf": {csrf}, "projeto": {"0123456789abcdef"}, "pasta": {"relativa"}}); code != http.StatusBadRequest {
		t.Errorf("pasta relativa: %d", code)
	}
	if code, body := postValues(t, u+"/projeto/pasta", url.Values{"csrf": {csrf}, "projeto": {"0123456789abcdef"}, "pasta": {cloneB}}); code != http.StatusOK {
		t.Fatalf("adicionar pasta: %d %s", code, body)
	}
	mu.Lock()
	if len(added) != 1 || added[0][1] != cloneB {
		t.Errorf("chamadas: %v", added)
	}
	mu.Unlock()
	if code, _ := postValues(t, u+"/projeto/renomear", url.Values{"projeto": {"0123456789abcdef"}, "nome": {"X"}}); code != http.StatusForbidden {
		t.Errorf("sem csrf: %d", code)
	}
}

// T109: the folder picker lists only folders (no files, no hidden ones, no
// links), navigates by links without script and offers to choose.
func TestFolderPicker(t *testing.T) {
	s, dir, _ := setup(t)
	root := filepath.Join(dir, "escolher")
	for _, d := range []string{"loja/.git", "painel", ".oculta"} {
		_ = os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	_ = os.WriteFile(filepath.Join(root, "arquivo.txt"), []byte("x"), 0o600)
	_ = os.Symlink(dir, filepath.Join(root, "atalho"))
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "0123456789abcdef", Name: "Painel", Entry: "local/painel",
			Folders: []RegFolder{{Path: filepath.Join(root, "painel"), Mine: true}}}}}
	}
	u, stop := serve(t, s)
	defer stop()
	pu, _ := url.Parse(u)
	page, _ := do(t, http.MethodGet, u+"/projetos?escolher=projeto&projeto=0123456789abcdef&em="+url.QueryEscape(root), http.StatusOK)
	if !strings.Contains(page, `id="seletor"`) {
		t.Fatal("seletor ausente")
	}
	for _, bad := range []string{"arquivo.txt", ".oculta", ">atalho<"} {
		if strings.Contains(page, bad) {
			t.Errorf("listou %s", bad)
		}
	}
	if !strings.Contains(page, `<span class="grow">loja</span><span class="tag neutral">git</span>`) {
		t.Error("loja sem o selo git")
	}
	if !strings.Contains(page, `<span class="grow">painel</span><span class="tag ok">Painel</span>`) {
		t.Error("pasta do projeto sem o nome dele")
	}
	esc := func(p string) string { return strings.ToLower(url.QueryEscape(p)) }
	low := strings.ToLower(page)
	if !strings.Contains(low, strings.ToLower(pu.Path)+"/projetos?escolher=projeto&amp;projeto=0123456789abcdef&amp;em="+esc(filepath.Join(root, "loja"))) {
		t.Error("link para entrar na pasta ausente")
	}
	if strings.Count(page, "<script") != 1 {
		t.Error("o seletor não usa script próprio")
	}
	if !strings.Contains(page, `name="pasta" value="`+root+`"`) {
		t.Error("Escolher esta pasta ausente")
	}
	// Unknown purpose or project: no picker.
	page, _ = do(t, http.MethodGet, u+"/projetos?escolher=outra&em="+url.QueryEscape(root), http.StatusOK)
	if strings.Contains(page, `id="seletor"`) {
		t.Error("seletor com finalidade desconhecida")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?escolher=cofre&em="+url.QueryEscape(root), http.StatusOK)
	if !strings.Contains(strings.ToLower(page), strings.ToLower(pu.Path)+"/projetos?pasta="+esc(root)) {
		t.Error("Procurar nesta pasta ausente em Projetos")
	}
}

// Ligar a um projeto lists the projects by name; the choice goes by id.
func TestOrganizeLinkByName(t *testing.T) {
	s, _, _ := uploadServer(t)
	var mu sync.Mutex
	var got [2]string
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "0123456789abcdef", Name: "Loja", Entry: "github.com/acme/loja"}}}
	}
	s.OrganizeLink = func(rel, project, dir, name, tag string, merge bool) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		got = [2]string{project, dir}
		return "ligado", nil
	}
	u, stop := serve(t, s)
	defer stop()
	_, _, _ = s.UploadStore(".env", []byte("A="+canary+"\n"))
	body, _ := do(t, http.MethodGet, u+"/projetos?ligar=a-organizar/.env.enc", http.StatusOK)
	for _, want := range []string{"<b>Loja</b>", "sem pasta neste computador", `name="projeto" value="0123456789abcdef" required>`, `value="nova" required>`, "Projeto novo"} {
		if !strings.Contains(body, want) {
			t.Errorf("modal sem %q", want)
		}
	}
	// Nothing comes chosen, and the place in the vault does not show.
	if strings.Contains(body, " checked>") || strings.Contains(body, "github.com/acme/loja") {
		t.Error("o modal Ligar já vem com um projeto escolhido ou mostra a entrada do cofre")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	form := url.Values{"csrf": {csrf}, "arquivo": {"a-organizar/.env.enc"}}
	if code, page := postValues(t, u+"/organizar/ligar", form); code != http.StatusBadRequest || !strings.Contains(page, "escolha o projeto") || !strings.Contains(page, `id="ligar-projeto"`) {
		t.Errorf("ligar sem escolher = %d", code)
	}
	form.Set("projeto", "0123456789abcdef")
	form.Set("pasta", "/ignorada")
	if code, _ := postValues(t, u+"/organizar/ligar", form); code != http.StatusOK {
		t.Fatalf("ligar = %d", code)
	}
	mu.Lock()
	if got != [2]string{"0123456789abcdef", ""} {
		t.Errorf("chamada: %v", got)
	}
	mu.Unlock()
	form.Set("projeto", "ffffffffffffffff")
	if code, _ := postValues(t, u+"/organizar/ligar", form); code != http.StatusBadRequest {
		t.Errorf("projeto desconhecido = %d", code)
	}
}

// T112 (page): the alert left by the background sending shows on the next
// page, once.
func TestNoticeOnNextPage(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	msg := "Não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo."
	s.Notice = func() string {
		mu.Lock()
		defer mu.Unlock()
		m := msg
		msg = ""
		return m
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, "Elas foram descartadas; faça de novo.") {
		t.Fatal("alerta ausente")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Contains(page, "faça de novo") {
		t.Fatal("o alerta aparece uma vez só")
	}
}
