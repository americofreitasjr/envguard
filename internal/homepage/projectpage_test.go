package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// withProtect turns on Proteger uma pasta, where the search of folders is.
func withProtect(s *Server) {
	s.ProtectPlan = func(dir string) (ProtectPlan, error) { return ProtectPlan{Dir: dir}, nil }
	s.Protect = func(string) (string, error) { return "", nil }
}

// withUpload turns on Adicionar ambiente.
func withUpload(s *Server) {
	s.UploadStore = func(string, []byte) (string, string, error) { return "", "", nil }
	s.Organize = func() []OrganizeFile { return nil }
	s.OrganizeLink = func(string, string, string, string, FilePlace, bool) (string, error) { return "", nil }
	s.OrganizeTag = func(string, string) (string, error) { return "", nil }
}

// T311 (doc 06 §53): the line of a project says its worst state, and only
// the button that solves it.
func TestT311WorstState(t *testing.T) {
	here := &RegProject{ID: "a", Here: true}
	away := &RegProject{ID: "a"}
	at := time.Now()
	ok := row{Project: projects.Project{Dir: "/src/a", Root: "/src/a"}, Base: ".env.enc"}
	used := ok
	used.LastTime, used.Last = at, "há 5 min · run"
	older := ok
	older.LastTime, older.Last = at.Add(-time.Hour), "há 1 h · editado"
	warned := ok
	warned.Warn = []string{"valor sem cifra"}
	gone := ok
	gone.Missing = true
	env := &forgotten{ID: "a", Names: []string{".env"}, EnvDir: "/src/a"}
	local := &forgotten{ID: "a", Names: []string{".env.local"}}
	for name, c := range map[string]struct {
		g    group
		want groupState
	}{
		".env antes de tudo":        {group{Project: away, Plain: env, Rows: []row{warned}}, groupState{Warn: true, Text: "Há um .env sem proteção nesta pasta", Protect: "/src/a"}},
		"outro nome":                {group{Project: here, Plain: local, Rows: []row{ok}}, groupState{Warn: true, Text: "Há um arquivo sem proteção nesta pasta: .env.local", Upload: "a"}},
		"sem pasta não é aviso":     {group{Project: away, Rows: []row{ok}}, groupState{Text: "Protegido"}},
		"sem pasta, fora da lista":  {group{NoFolder: true, Rows: []row{ok}}, groupState{Warn: true, Text: "Escolha onde cada um fica neste computador"}},
		"não assinado":              {group{Project: &RegProject{ID: "a", Here: true, Unsigned: true}, Rows: []row{ok}}, groupState{Warn: true, Text: "Confira o nome e o ambiente padrão"}},
		"ambiente padrão que sumiu": {group{Project: here, Stale: "x.enc", Rows: []row{ok}}, groupState{Warn: true, Text: "O ambiente padrão não existe mais"}},
		"aviso de um arquivo":       {group{Project: here, Rows: []row{ok, warned}}, groupState{Warn: true, Text: ".env.enc: valor sem cifra"}},
		"só arquivos que sumiram":   {group{Rows: []row{gone}}, groupState{Warn: true, Text: "Os arquivos não existem mais"}},
		"vazio":                     {group{Project: here}, groupState{}},
		"nunca usado":               {group{Project: here, Rows: []row{ok}}, groupState{Text: "Protegido"}},
		"o uso mais recente":        {group{Project: here, Rows: []row{older, used, gone}}, groupState{Text: "Protegido · último uso há 5 min · run"}},
	} {
		if got := c.g.State(); got != c.want {
			t.Errorf("%s: %+v, quero %+v", name, got, c.want)
		}
	}
}

// T311: the same, on the page: one button at most, besides Abrir.
func TestT311ListButtons(t *testing.T) {
	s, _, site, cloneA, _, _, _ := groupServer(t)
	withProtect(s)
	withUpload(s)
	reg := regApp(cloneA)
	s.Registry = func() RegView {
		v := reg()
		v.Projects = append(v.Projects, RegProject{ID: "bbbb2222bbbb2222", Name: "Antigo", Entry: "local/antigo"})
		return v
	}
	_ = os.WriteFile(filepath.Join(site, ".env"), []byte("K=1\n"), 0o600)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	for name, want := range map[string]string{"site": ">Proteger</a>"} {
		if line := listLine(t, page, name); !strings.Contains(line, want) || strings.Count(line, `class="btn primary"`) != 1 {
			t.Errorf("%s sem %s: %s", name, want, line)
		}
	}
	if line := listLine(t, page, "Aplicativo"); !strings.Contains(line, `est ok">✓ Protegido`) || strings.Contains(line, "btn primary") {
		t.Errorf("projeto protegido com botão, ou sem o estado: %s", line)
	}
	only, _ := do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	n := strings.Count(only, `<div class="li" data-busca`)
	if n == 0 || !strings.Contains(page, "Com aviso · "+string(rune('0'+n))+"<") || strings.Contains(only, `<div class="name">Aplicativo</div>`) {
		t.Errorf("Com aviso mostra %d projetos e conta outro número", n)
	}
}

// T312: every action of the table of §53 is still there, with the same
// address as before, and comes back to the project.
func TestT312EveryActionInReach(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	withProtect(s)
	withUpload(s)
	reg := regApp(cloneA)
	s.Registry = func() RegView {
		v := reg()
		v.Projects = append(v.Projects, RegProject{ID: "bbbb2222bbbb2222", Name: "Antigo", Entry: "local/antigo"})
		return v
	}
	s.NewProject = func(string, string) (string, error) { return "", nil }
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	none := func(*Window, []string) (string, error) { return "", nil }
	s.Export, s.Delete = none, none
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	s.SetTag = func(string, string) (string, error) { return "", nil }
	s.RenameFile = func(string, string) (string, error) { return "", nil }
	s.VaultMove = func(string) (string, error) { return "", nil }
	s.VaultRemove = func(*Window, string) (string, error) { return "", nil }
	s.FoundFolders = func([]string) map[string]string { return nil }
	s.LinkAll = func([]LinkPair) (string, error) { return "", nil }
	s.Organize = func() []OrganizeFile {
		return []OrganizeFile{{Rel: "a-organizar/dev.env.enc", File: "/cofre/a-organizar/dev.env.enc", Name: "dev.env.enc", Tag: "dev", Count: 1}}
	}
	u, stop := serve(t, s)
	defer stop()
	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	for _, want := range []string{` title="Novo projeto" aria-label="Novo projeto">Novo</a>`, "Não lembra onde está?", ">Enviar arquivos</a>", ">Escolher as pastas de vários projetos</a>", ">Baixar uma cópia de vários projetos</a>", ">Excluir vários arquivos</a>",
		"1 arquivo sem projeto"} {
		if !strings.Contains(list, want) {
			t.Errorf("a lista não tem %q", want)
		}
	}
	files, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	for _, want := range []string{">Proteger uma pasta</a>", ` title="Enviar arquivos .env" aria-label="Enviar arquivos .env">Enviar</a>`, ">Anexar a um projeto</a>", ">Baixar uma cópia</a>", ">Excluir o arquivo</a>"} {
		if !strings.Contains(files, want) {
			t.Errorf("a aba Variáveis não tem %q", want)
		}
	}
	const id = "0123456789abcdef"
	proj := openProject(t, u, list, "Aplicativo")
	for text, q := range map[string]string{
		"Anexar":                        "anexar=arquivos#anexar",
		"Renomear o projeto":            "renomear=" + id + "#renomear",
		"Baixar uma cópia dos segredos": "exportar_projeto=" + id + "#exportar",
		"Juntar com outro projeto":      "juntar=" + id + "#juntar",
		"Excluir o projeto do cofre":    "remover=github.com%2Facme%2Fapp#remover-cofre",
		"Adicionar pasta":               "escolher=projeto#seletor",
		"Trocar o nome do ambiente":     "#trocar-tag",
		"Renomear o arquivo":            "#renomear-arquivo",
		"Baixar uma cópia":              "#exportar",
		"Excluir este ambiente":         "#excluir-um",
	} {
		m := regexp.MustCompile(`href="[^"]*/projetos\?projeto=` + id + `&amp;([^"]*)"(?: title="[^"]*" aria-label="[^"]*")?>` + text + `</a>`).FindStringSubmatch(proj)
		if m == nil || !strings.Contains(m[1], q) {
			t.Errorf("%s: %v, quero %s", text, m, q)
			continue
		}
		// The modal opens over the project, and ✕ and Cancelar go back to it.
		q, hash, _ := strings.Cut(strings.ReplaceAll(m[1], "&amp;", "&"), "#")
		body, _ := do(t, http.MethodGet, u+"/projetos?projeto="+id+"&"+q, http.StatusOK)
		at := strings.Index(body, `id="`+hash+`" role="dialog"`)
		if at < 0 || !strings.Contains(body[at:], `/projetos?projeto=`+id+`#"`) || !strings.Contains(body, "<h1>Aplicativo</h1>") {
			t.Errorf("%s não abre sobre a página do projeto, ou não volta para ela", text)
		}
	}
	for _, want := range []string{`>Editar valores</button>`, `href="#pastas-projeto">Pastas do projeto</a>`, `/projeto/remover-pasta?projeto=` + id, ">Tirar da lista</button>"} {
		if !strings.Contains(proj, want) {
			t.Errorf("o projeto não tem %q", want)
		}
	}
	// A file still in its folder: Mover para o cofre.
	if proj := openProject(t, u, list, "loja"); !strings.Contains(proj, ">Mover para o cofre</button>") || !strings.Contains(proj, ">Usar como ambiente padrão</button>") {
		t.Error("arquivo na pasta sem Mover para o cofre ou Usar como ambiente padrão")
	}
}

// T313: the command of the project, with a default, without one and without
// a folder here; an action comes back to the page of the project, also when
// it is refused; a project that is gone shows the list.
func TestT313CommandAndWayBack(t *testing.T) {
	s, _, _, _, _, _, _ := groupServer(t)
	s.RenameProject = func(id, name string) (string, error) { return "Agora se chama " + name + ".", nil }
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "bbbb2222bbbb2222", Name: "Antigo", Entry: "local/antigo"}}}
	}
	u, stop := serve(t, s)
	defer stop()
	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if p := openProject(t, u, list, "loja"); !strings.Contains(p, "<code>envguard run dev -- npm start</code>") {
		t.Error("com ambiente padrão, o comando deveria ser o dele")
	}
	p := openProject(t, u, list, "Antigo")
	if strings.Contains(p, "Usar no terminal") || strings.Contains(p, "npm start") || strings.Contains(p, "warnbox aviso") {
		t.Error("sem arquivos, a página não deveria ter comando; sem pasta, não é aviso")
	}
	csrf := csrfRe.FindStringSubmatch(p)[1]
	back := "/projetos?projeto=bbbb2222bbbb2222"
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.PostForm(u+"/projeto/renomear?projeto=bbbb2222bbbb2222", url.Values{"csrf": {csrf}, "projeto": {"bbbb2222bbbb2222"}, "nome": {"Novo"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "/projetos?") || !strings.Contains(loc, "projeto=bbbb2222bbbb2222") {
		t.Errorf("concluir volta para %q, quero %s", loc, back)
	}
	if code, body := postValues(t, u+"/projeto/renomear?projeto=bbbb2222bbbb2222", url.Values{"csrf": {csrf}, "projeto": {"bbbb2222bbbb2222"}, "nome": {""}}); code == http.StatusBadRequest && !strings.Contains(body, "<h1>Antigo</h1>") {
		t.Error("a recusa não mostra a página do projeto")
	}
	if body, _ := do(t, http.MethodGet, u+"/projetos?projeto=ffffffffffffffff", http.StatusOK); !strings.Contains(body, `<div class="name">loja</div>`) {
		t.Error("projeto que não existe mais deveria mostrar a lista")
	}

	at := func(dir, tag, base string, def bool) row {
		return row{Project: projects.Project{Dir: dir, Tag: tag}, Base: base, Default: def}
	}
	for want, g := range map[string]group{
		"envguard run prd -- npm start":            {Rows: []row{at("/a", "dev", "a.enc", false), at("/a", "prd", "b.enc", true)}},
		"envguard run dev -- npm start":            {Rows: []row{at("/a", "dev", "a.enc", false), at("/a", "", ".env.enc", false)}},
		"envguard run -- npm start":                {Rows: []row{at("/a", "", ".env.enc", true)}},
		"envguard run -f hml.env.enc -- npm start": {Rows: []row{at("/a", "", "hml.env.enc", false), at("/a", "", "x.enc", false)}},
		"": {Rows: []row{at("", "dev", "a.enc", true)}},
	} {
		if got := g.Command(); got != want {
			t.Errorf("comando %q, quero %q", got, want)
		}
	}
}

// T315: the menus are named for a screen reader, and neither the list nor
// the page of a project has a value.
func TestT315MenusAndNoValue(t *testing.T) {
	s, _, _, _, _, _, _ := groupServer(t)
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	proj := openProject(t, u, list, "loja")
	for _, want := range []string{`aria-label="Mais ações do ambiente dev"`, `aria-label="Mais ações do arquivo api.env.enc"`, `<details class="mais" data-eg="menu"><summary`} {
		if !strings.Contains(proj, want) {
			t.Errorf("menu sem %q", want)
		}
	}
	for _, page := range []string{list, proj} {
		if strings.Contains(page, canary) || strings.Contains(page, "envguard:v1:") {
			t.Fatal("a página mostra valor ou cifra")
		}
	}
}

// The search inside Proteger uma pasta lists the folders with a plain .env,
// each with Proteger, and never opens the file.
func TestSearchPlainInProtect(t *testing.T) {
	s, dir, _ := setup(t)
	withProtect(s)
	src := filepath.Join(dir, "fontes")
	withEnv, without := filepath.Join(src, "loja"), filepath.Join(src, "site")
	_ = os.MkdirAll(withEnv, 0o755)
	_ = os.MkdirAll(without, 0o755)
	_ = os.WriteFile(filepath.Join(withEnv, ".env"), []byte("K="+canary+"\n"), 0)
	s.FoundFolders = func([]string) map[string]string { return map[string]string{withEnv: "", without: ""} }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?pasta="+url.QueryEscape(src), http.StatusOK)
	if !strings.Contains(page, `class="modal open" id="proteger"`) || !strings.Contains(page, `aria-label="Proteger loja"`) || strings.Contains(page, `aria-label="Proteger site"`) || !strings.Contains(page, "1 pasta tem .env sem proteção.") {
		t.Error("a busca não mostra só a pasta com .env, em Proteger uma pasta")
	}
	if strings.Contains(page, canary) {
		t.Fatal("a busca mostra um valor")
	}
}
