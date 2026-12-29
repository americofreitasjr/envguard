package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// shopID is the project Loja of attachServer; Painel Web has no folder here.
const (
	shopID  = "0123456789abcdef"
	panelID = "bbbb2222bbbb2222"
)

// attachServer is a home with two projects, three files without a project
// and two SSH keys, one of them in Loja. The projects made and the calls are
// kept in the maps it gives.
func attachServer(t *testing.T) (*Server, *RegView, *fakeOrganize) {
	s, dir, f := uploadServer(t)
	here := filepath.Join(dir, "src", "loja")
	_ = os.MkdirAll(here, 0o755)
	reg := &RegView{Projects: []RegProject{
		{ID: shopID, Name: "Loja", Slug: "loja", Entry: "github.com/acme/loja", Here: true, Folders: []RegFolder{{Machine: "NOTE-ANA", Path: here, Mine: true}}, Keys: []string{"k1"}},
		{ID: panelID, Name: "Painel Web", Slug: "painel-web", Entry: "local/painel-web"},
	}}
	s.Registry = func() RegView { return *reg }
	s.NewProject = func(name, d string) (string, error) {
		p := RegProject{ID: "cccc3333cccc3333", Name: name, Slug: strings.ToLower(name), Entry: "local/" + strings.ToLower(name)}
		if d != "" {
			p.Here, p.Folders = true, []RegFolder{{Path: d, Mine: true}}
		}
		reg.Projects = append(reg.Projects, p)
		return p.ID, nil
	}
	s.ProjectKeys = func(id string, add []string, drop string) (string, error) {
		for i := range reg.Projects {
			if p := &reg.Projects[i]; p.ID == id {
				p.Keys = slices.DeleteFunc(append(p.Keys, add...), func(k string) bool { return k == drop })
			}
		}
		return "ok", nil
	}
	s.SSH = &SSHActions{View: func() SSHView {
		return SSHView{Keys: []SSHKey{
			{ID: "k1", Name: "Servidor da loja", Type: "ed25519", Servers: []SSHServer{{ID: "s1", Name: "web", Addr: "loja.exemplo.com", Port: 22, User: "ana"}}},
			{ID: "k2", Name: "Servidor de testes", Type: "ed25519"},
		}}
	}}
	for _, n := range []string{"dev.env", "prd.env", "hml.env"} {
		_, _, _ = s.UploadStore(n, []byte("A="+canary+"\n"))
	}
	return s, reg, f
}

// encFixture is a protected file of the index of s.
func encFixture(t *testing.T, s *Server) string {
	t.Helper()
	list, _, _ := s.index(s.status(), "")
	for _, p := range list {
		if !p.Missing && p.Problem == "" {
			return p.File
		}
	}
	t.Fatal("sem arquivo protegido na lista")
	return ""
}

// fieldOf is what the page shows from the input called name to the end of its
// label or cell.
func fieldOf(t *testing.T, page, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(page, `name="`+name+`"`)
	if !ok {
		t.Fatalf("sem o campo %s", name)
	}
	end := len(rest)
	for _, e := range []string{"</label>", "</td>", "</div>\n"} {
		if i := strings.Index(rest, e); i >= 0 && i < end {
			end = i
		}
	}
	return rest[:end]
}

// T363 (doc 06 §59): a project is made with a name, and the folder is
// optional; each refusal is under its own field, with what was typed; the
// folder may come from the picker, which keeps the name.
func TestT363NewProjectByName(t *testing.T) {
	s, reg, _ := attachServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?novo=1", http.StatusOK)
	keyShot("novo-projeto", page)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	missing := filepath.Join(t.TempDir(), "nao-existe")
	for _, c := range []struct{ name, dir, field, want string }{
		{"", "", "nome", "escreva o nome do projeto"},
		{"loja", "", "nome", "já existe um projeto chamado Loja"},
		{"Site", missing, "pasta", "a pasta não existe"},
		{"Site", "/", "pasta", "bad"},
	} {
		code, page := postForm(t, u+"/projeto/novo", url.Values{"csrf": {csrf}, "nome": {c.name}, "pasta": {c.dir}})
		_, modal, _ := strings.Cut(page, `id="novo-projeto"`)
		if code != http.StatusBadRequest {
			t.Errorf("%q em %q = %d", c.name, c.dir, code)
		}
		if c.field == "nome" && !strings.Contains(fieldOf(t, modal, "nome"), c.want) {
			t.Errorf("%q: recusa fora do campo do nome", c.name)
		}
		if c.field == "pasta" && (strings.Contains(fieldOf(t, modal, "nome"), "bad") || !strings.Contains(fieldOf(t, modal, "pasta"), c.want)) {
			t.Errorf("%q: recusa fora do campo da pasta", c.dir)
		}
		if !strings.Contains(modal, `name="nome" value="`+c.name+`"`) {
			t.Errorf("o nome %q se perdeu", c.name)
		}
	}
	if len(reg.Projects) != 2 {
		t.Fatal("recusado e criado")
	}
	// Escolher a pasta… keeps the name on the way there and back.
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.PostForm(u+"/projeto/novo", url.Values{"csrf": {csrf}, "nome": {"Site"}, "acao": {"escolher"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "escolher=novo") || !strings.Contains(loc, "nome=Site") || strings.Contains(loc, csrf) {
		t.Fatalf("Escolher a pasta… = %s", loc)
	}
	dir := t.TempDir()
	page, _ = do(t, http.MethodGet, u+"/projetos?escolher=novo&nome=Site&em="+url.QueryEscape(dir), http.StatusOK)
	if !strings.Contains(page, "projetos?novo=1&amp;nome=Site&amp;pasta=") || strings.Contains(page, `id="novo-projeto"`) {
		t.Error("o seletor não volta para Novo projeto com o nome")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?novo=1&nome=Site&pasta="+url.QueryEscape(dir), http.StatusOK)
	if _, m, _ := strings.Cut(page, `id="novo-projeto"`); !strings.Contains(m, `value="Site"`) || !strings.Contains(m, `name="pasta" value="`) {
		t.Error("Novo projeto perdeu o nome ou a pasta")
	}
	// Only the name: made, and its page opens.
	code, page := postForm(t, u+"/projeto/novo", url.Values{"csrf": {csrf}, "nome": {"Site"}, "pasta": {""}})
	if code != http.StatusOK || !strings.Contains(page, "<h1>Site</h1>") || !strings.Contains(page, "Site criado.") || strings.Contains(page, "warnbox aviso") {
		t.Fatalf("criar só com o nome = %d", code)
	}
	keyShot("projeto-vazio", page)
}

// T364: many files go up at once without a project, and at the end they go
// together to a project, also a new one, only with a name.
func TestT364SendThenAttach(t *testing.T) {
	s, _, f := attachServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{"api.dev", "A=" + canary + "1\n"}, part{"api.stg", "A=" + canary + "2\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	keyShot("conferir-envio", page)
	id := envioRe.FindStringSubmatch(page)[1]
	if _, m, _ := strings.Cut(page, `id="enviar-destino"`); strings.Contains(m[:strings.Index(m, "</form>")], "projeto") {
		t.Error("o Conferir ainda pergunta o projeto")
	}
	code, page := postForm(t, u+"/enviar/destino?envio="+id+"&aba=arquivos", url.Values{"csrf": {csrf}, "acao": {"guardar"}, "tag-0": {"dev"}, "tag-1": {"stg"}})
	if code != http.StatusOK || !strings.Contains(page, "Colocar num projeto") || !strings.Contains(page, ">Enviar mais</a>") || !strings.Contains(page, "Escolher depois") {
		t.Fatalf("fim do envio = %d", code)
	}
	keyShot("envio-feito", page)
	page, _ = do(t, http.MethodGet, u+"/projetos?aba=arquivos&ligar=a-organizar/api.dev.enc&ligar=a-organizar/api.stg.enc", http.StatusOK)
	keyShot("anexar-varios", page)
	if !strings.Contains(page, "De qual projeto são estes 2 arquivos?") {
		t.Fatal("a janela não abre com os dois arquivos")
	}
	form := url.Values{"csrf": {csrf}, "arquivo": {"a-organizar/api.dev.enc", "a-organizar/api.stg.enc"}, "projeto": {"nova"},
		"tag:a-organizar/api.dev.enc": {"dev"}, "tag:a-organizar/api.stg.enc": {"stg"}}
	code, page = postForm(t, u+"/organizar/ligar?aba=arquivos", form)
	if _, m, _ := strings.Cut(page, `id="anexar"`); code != http.StatusBadRequest || !strings.Contains(fieldOf(t, m, "projeto-nome"), "escreva o nome do projeto") || strings.Contains(fieldOf(t, m, "tag:a-organizar/api.dev.enc"), "bad") {
		t.Fatalf("projeto novo sem nome = %d, ou fora do campo", code)
	}
	form.Set("projeto-nome", "Entregas")
	code, page = postForm(t, u+"/organizar/ligar?aba=arquivos", form)
	if code != http.StatusOK || !strings.Contains(page, "2 arquivos anexados a Entregas.") {
		t.Fatalf("anexar a um projeto novo = %d", code)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.linked) != 2 || f.linked["a-organizar/api.dev.enc"] != "projeto:cccc3333cccc3333" || f.linked["a-organizar/api.stg.enc"] != "projeto:cccc3333cccc3333" {
		t.Fatalf("ligações = %v", f.linked)
	}
}

// T365: two files with the same environment are refused under the field of
// the second, and none moves; without a project chosen, the refusal is under
// the project.
func TestT365SameEnvironmentRefused(t *testing.T) {
	s, _, f := attachServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	const dev, prd = "a-organizar/dev.env.enc", "a-organizar/prd.env.enc"
	form := url.Values{"csrf": {csrf}, "arquivo": {dev, prd}, "projeto": {shopID}, "tag:" + dev: {"dev"}, "tag:" + prd: {"DEV"}}
	code, page := postForm(t, u+"/organizar/ligar?aba=arquivos", form)
	_, m, _ := strings.Cut(page, `id="anexar"`)
	if code != http.StatusBadRequest || strings.Contains(fieldOf(t, m, "tag:"+dev), "bad") || !strings.Contains(fieldOf(t, m, "tag:"+prd), "o ambiente dev já é de dev.env.enc") {
		t.Fatalf("mesmo ambiente = %d, ou a recusa fora do campo", code)
	}
	keyShot("mesmo-ambiente", page)
	form.Set("tag:"+prd, "prd")
	form.Del("projeto")
	code, page = postForm(t, u+"/organizar/ligar?aba=arquivos", form)
	if _, m, _ = strings.Cut(page, `id="anexar"`); code != http.StatusBadRequest || !strings.Contains(m, `<div class="bad">escolha o projeto`) || strings.Contains(m, `class="err-msg"`) {
		t.Fatalf("sem projeto = %d", code)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.linked) != 0 {
		t.Fatalf("recusado e anexado: %v", f.linked)
	}
}

// T366: the page of a project attaches files and SSH keys, any number, and
// takes them out; a project without a folder shows the command by its name.
func TestT366ProjectPageAttaches(t *testing.T) {
	s, reg, f := attachServer(t)
	enc := encFixture(t, s)
	var detached []string
	s.DetachFile = func(file string) (string, error) {
		detached = append(detached, file)
		return "Saiu.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	keyShot("projetos", list)
	if l := listLine(t, list, "Loja"); !strings.Contains(l, "1 chave SSH") {
		t.Errorf("a lista não conta as chaves: %s", l)
	}
	if l := listLine(t, list, "Painel Web"); !strings.Contains(l, "nada anexado") || strings.Contains(l, "est av") {
		t.Errorf("projeto sem pasta e sem arquivos: %s", l)
	}
	page, _ := do(t, http.MethodGet, u+"/projetos?parte=chaves&projeto="+shopID, http.StatusOK)
	keyShot("projeto", page)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, "Servidor da loja") || !strings.Contains(page, `type="checkbox" name="chave" value="k2"`) || strings.Contains(page, `type="checkbox" name="chave" value="k1"`) {
		t.Error("chaves anexadas e livres trocadas")
	}
	back := "?parte=chaves&projeto=" + shopID
	if code, _ := postForm(t, u+"/projeto/chaves"+back, url.Values{"csrf": {csrf}, "projeto": {shopID}}); code != http.StatusBadRequest {
		t.Errorf("anexar sem marcar = %d", code)
	}
	if code, page := postForm(t, u+"/projeto/chaves"+back, url.Values{"csrf": {csrf}, "projeto": {shopID}, "chave": {"k2"}}); code != http.StatusOK || !strings.Contains(page, `name="tirar" value="k2"`) {
		t.Errorf("anexar chave = %d", code)
	}
	if ssh, _ := do(t, http.MethodGet, u+"/ssh", http.StatusOK); strings.Count(ssh, `<div class="est">Projeto: <a href=`) != 2 {
		t.Error("Chaves SSH não diz em que projetos cada uma está")
	}
	if code, _ := postForm(t, u+"/projeto/chaves"+back, url.Values{"csrf": {csrf}, "projeto": {shopID}, "tirar": {"k1"}}); code != http.StatusOK || !slices.Equal(reg.Projects[0].Keys, []string{"k2"}) {
		t.Errorf("tirar chave = %d, %v", code, reg.Projects[0].Keys)
	}
	// Anexar: only the checked ones go.
	page, _ = do(t, http.MethodGet, u+"/projetos"+back+"&anexar=arquivos", http.StatusOK)
	keyShot("anexar-arquivos", page)
	if !strings.Contains(page, "Anexar variáveis a Loja") || strings.Count(page, `type="checkbox" name="arquivo"`) != 3 {
		t.Fatal("a janela não lista os arquivos sem projeto")
	}
	code, page := postForm(t, u+"/organizar/ligar"+back, url.Values{"csrf": {csrf}, "fixo": {"1"}, "projeto": {shopID}, "arquivo": {"a-organizar/dev.env.enc"}, "tag:a-organizar/dev.env.enc": {"dev"}, "tag:a-organizar/prd.env.enc": {"dev"}})
	if code != http.StatusOK || !strings.Contains(page, "<h1>Loja</h1>") || len(f.linked) != 1 {
		t.Errorf("anexar um = %d %v", code, f.linked)
	}
	code, page = postForm(t, u+"/organizar/ligar"+back, url.Values{"csrf": {csrf}, "fixo": {"1"}, "projeto": {shopID}})
	if code != http.StatusBadRequest || !strings.Contains(page, "marque pelo menos um arquivo") {
		t.Errorf("anexar sem marcar = %d", code)
	}
	if code, _ := postForm(t, u+"/projeto/desanexar"+back, url.Values{"csrf": {csrf}, "desanexar": {enc}}); code != http.StatusOK || !slices.Equal(detached, []string{enc}) {
		t.Errorf("tirar arquivo = %d %v", code, detached)
	}
	// The command by the name, with and without a folder.
	rows := []row{{Base: "dev.env.enc"}, {Base: "prd.env.enc"}}
	rows[0].Tag, rows[1].Tag = "dev", "prd"
	g := group{Project: &reg.Projects[1], Rows: rows}
	if got := g.Command(); got != "envguard run painel-web:dev -- npm start" {
		t.Errorf("sem pasta: %q", got)
	}
	rows[1].Default = true
	if got := g.Command(); got != "envguard run painel-web -- npm start" {
		t.Errorf("sem pasta, com padrão: %q", got)
	}
	if g.State().Warn {
		t.Error("sem pasta virou aviso")
	}
	reg.Projects[1].Slug = ""
	if got := g.Command(); got != "" {
		t.Errorf("nome repetido: %q", got)
	}
}

// TestTelasAttach draws the screens of the manual, with fictitious data.
func TestTelasAttach(t *testing.T) {
	if os.Getenv("EG_TELAS") == "" {
		t.Skip("só para gerar as telas do manual")
	}
	s, reg, _ := attachServer(t)
	here := reg.Projects[0].Folders[0].Path
	src := encFixture(t, s)
	data, _ := os.ReadFile(src)
	for _, env := range []string{"dev", "prd"} {
		f, err := envfile.ParseEnc(data)
		if err != nil {
			t.Fatal(err)
		}
		f.SetTag(env)
		_ = os.WriteFile(filepath.Join(here, env+".env.enc"), f.MarshalEnc(), 0o600)
	}
	_ = os.RemoveAll(filepath.Dir(src))
	s.DetachFile = func(string) (string, error) { return "", nil }
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	s.SetDefault = func(string, string) (string, error) { return "", nil }
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	u, stop := serve(t, s)
	defer stop()
	shot := func(name, q string) {
		page, _ := do(t, http.MethodGet, u+q, http.StatusOK)
		keyShot(name, strings.ReplaceAll(page, here, "/home/ana/src/loja"))
	}
	shot("m-projetos", "/projetos?pasta="+url.QueryEscape(filepath.Dir(here)))
	shot("m-projeto", "/projetos?projeto="+shopID)
	shot("m-arquivos", "/projetos?aba=arquivos")
	shot("m-novo", "/projetos?novo=1")
	shot("m-anexar", "/projetos?aba=arquivos&ligar=a-organizar/dev.env.enc&ligar=a-organizar/prd.env.enc")
	shot("m-anexar-arquivos", "/projetos?projeto="+shopID+"&anexar=arquivos")
	shot("m-ssh", "/ssh")
}

// T367: the Arquivos tab lists every file, with its project or without one;
// only the ones without can be marked; the search works there and stays.
func TestT367FilesTab(t *testing.T) {
	s, _, _ := attachServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	keyShot("arquivos", page)
	n := strings.Count(page, " · sem projeto</div>")
	if n != 3 || strings.Count(page, `<div class="amb">`) <= 3 || strings.Contains(page, `name="ligar"`) || !strings.Contains(page, `aria-current="page">Variáveis <span>`) {
		t.Errorf("aba Variáveis com %d sem projeto", n)
	}
	// Sem projeto shows only them, to mark several and attach together.
	page, _ = do(t, http.MethodGet, u+"/projetos?aba=arquivos&filtro=soltos", http.StatusOK)
	if strings.Count(page, `form="soltos" name="ligar"`) != 3 || strings.Count(page, `<div class="amb">`) != 3 || !strings.Contains(page, "Sem projeto · 3") {
		t.Error("o filtro Sem projeto não mostra só os arquivos sem projeto")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?aba=arquivos&filtro=soltos&q=hml", http.StatusOK)
	if strings.Count(page, `form="soltos" name="ligar"`) != 1 || !strings.Contains(page, `name="aba" value="arquivos"`) {
		t.Error("a busca não vale na aba Variáveis")
	}
	// An action asked there comes back there.
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if _, page := postForm(t, u+"/organizar/ligar?aba=arquivos&filtro=soltos", url.Values{"csrf": {csrf}, "arquivo": {"a-organizar/dev.env.enc"}, "projeto": {shopID}, "tag": {"dev"}}); !strings.Contains(page, `aria-current="page">Variáveis <span>`) || !strings.Contains(page, `name="ligar"`) {
		t.Error("anexar não volta para a aba Variáveis")
	}
}

// T368: sent from a project's page, the files go to it, the default included
// also without a folder here; the environment used is refused in its field.
func TestT368SendToProject(t *testing.T) {
	s, _, f := attachServer(t)
	var marked []string
	s.SetDefault = func(d, file string) (string, error) { return "", errors.New("sem pasta") }
	s.ProjectDefault = func(id, file string) (string, error) { marked = append(marked, id+" "+file); return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?projeto="+panelID+"&enviar_para="+panelID, http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := cardUpload(t, [][2]string{{"csrf", csrf}, {"projeto", panelID}, {"arquivo:api.dev", "A=" + canary + "\n"}, {"arquivo:api.prd", "A=" + canary + "\n"}})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, "Conferir os arquivos de Painel Web") || !strings.Contains(page, `name="padrao-0"`) {
		t.Fatal("o Conferir não diz o projeto, ou sem o ambiente padrão")
	}
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {panelID}, "projeto-1": {panelID}, "tag-0": {"dev"}, "tag-1": {"dev"}, "padrao-0": {"1"}, "padrao-1": {"1"}}
	code, page := postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusBadRequest || strings.Contains(fieldOf(t, page, "tag-0"), "bad") || !strings.Contains(fieldOf(t, page, "tag-1"), "o ambiente dev já é de") || !strings.Contains(page, "só um ambiente padrão por projeto") {
		t.Fatalf("mesmo ambiente no envio = %d", code)
	}
	form.Set("tag-1", "prd")
	form.Del("padrao-1")
	code, page = postForm(t, u+"/enviar/destino?envio="+id, form)
	if code != http.StatusOK || !strings.Contains(page, "<pre>envguard run painel-web -- &lt;comando&gt;</pre>") || !strings.Contains(page, "<pre>envguard run painel-web:prd -- &lt;comando&gt;</pre>") {
		t.Fatalf("guardar no projeto = %d", code)
	}
	if !slices.Equal(marked, []string{panelID + " api.dev.enc"}) || len(f.linked) != 2 {
		t.Errorf("padrão %v, anexados %v", marked, f.linked)
	}
}
