package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Doc 06 §66 (issue #59): the same tab is the same page in Segredos and in a
// project, and an action ends where it started.

func navServer(t *testing.T) (*Server, *RegView, *fakeSafe) {
	s, reg, f := safeServer(t)
	reg.Projects[0].Safe, reg.Projects[1].Safe = []string{pfxID}, []string{pfxID}
	reg.Projects[1].Keys = []string{"k1"}
	s.Export = func(*Window, []string) (string, error) { return "", nil }
	old := s.SSH.View
	s.SSH.View = func() SSHView {
		v := old()
		v.Local = []SSHLocal{{Name: "id_loja"}}
		return v
	}
	s.SSH.Create = func(n string) (string, string, error) { return "k9", "Chave " + n + " criada.", nil }
	s.SSH.Bring = func(file, _, _ string) (string, string, error) {
		if file == "ruim" {
			return "", "", errors.New("a senha não confere")
		}
		return "k8", "Chave trazida.", nil
	}
	s.SSH.Test = func(*Window, string, string) (string, error) { return "Conectou.", nil }
	return s, reg, f
}

var (
	wordRe = regexp.MustCompile(`(?s)<(?:a|button|summary)\b[^>]*>([^<]+)</(?:a|button|summary)>`)
	menuRe = regexp.MustCompile(`(?s)<aside>.*?</aside>`)
)

// actions are the words of the links and buttons between from and to.
func actions(t *testing.T, page, from, to string) []string {
	t.Helper()
	_, page, ok := strings.Cut(page, from)
	if page, _, _ = strings.Cut(page, to); !ok {
		t.Fatalf("sem %s na página", from)
	}
	var out []string
	for _, m := range wordRe.FindAllStringSubmatch(page, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

func without(list []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return slices.Contains(drop, s) })
}

// T425: Projetos is an item of the menu, above Segredos, which has three tabs
// with how many; the addresses from before open the right one.
func TestT425Menu(t *testing.T) {
	s, _, _ := navServer(t)
	u, stop := serve(t, s)
	defer stop()
	for path, on := range map[string]string{"/projetos": "Projetos", "/projetos?projeto=" + shopID: "Projetos", "/projetos?projeto=" + shopID + "&parte=chaves": "Projetos",
		"/projetos?aba=arquivos": "Segredos", "/seguros": "Segredos", "/ssh": "Segredos"} {
		page, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		menu := menuRe.FindString(page)
		if strings.Count(menu, `class="on"`) != 1 || !strings.Contains(menu, `class="on">`+on+`</a>`) {
			t.Errorf("%s: o menu não marca %s", path, on)
		}
		if a, b := strings.Index(menu, ">Projetos</a>"), strings.Index(menu, ">Segredos</a>"); a < 0 || b < a {
			t.Error("Projetos não está acima de Segredos")
		}
		if on != "Segredos" {
			continue
		}
		tabs := page[strings.Index(page, `<nav class="partes" aria-label="Segredos">`):]
		tabs = tabs[:strings.Index(tabs, "</nav>")]
		for _, w := range []string{"Arquivos seguros <span>1</span>", "Chaves SSH <span>2</span>"} {
			if !strings.Contains(tabs, w) {
				t.Errorf("%s: as abas não têm %s: %s", path, w, tabs)
			}
		}
		if strings.Count(tabs, "<a ") != 3 || strings.Count(tabs, "aria-current") != 1 {
			t.Errorf("%s: abas %s", path, tabs)
		}
	}
}

// T426: the same actions in the two places; only Anexar and Tirar deste
// projeto are of the project.
func TestT426SameActions(t *testing.T) {
	s, _, _ := navServer(t)
	u, stop := serve(t, s)
	defer stop()
	for _, tab := range []struct{ all, part, bar, row, end, first string }{
		{"/ssh", "chaves", `id="chaves">`, `id="chave-k1">`, "</section>", "Levar aos servidores"},
		{"/seguros", "seguros", `id="seguros">`, `id="seguro-` + pfxID + `">`, "</details>", "Baixar"},
	} {
		all, _ := do(t, http.MethodGet, u+tab.all, http.StatusOK)
		one, _ := do(t, http.MethodGet, u+"/projetos?parte="+tab.part+"&projeto="+shopID, http.StatusOK)
		keyShot("s66-"+tab.part, all)
		keyShot("s66-projeto-"+tab.part, one)
		names := []string{"Loja", "Painel Web"}
		a, b := without(actions(t, all, tab.row, tab.end), names...), without(actions(t, one, tab.row, tab.end), names...)
		if !slices.Contains(b, "Tirar deste projeto") || !slices.Equal(a, without(b, "Tirar deste projeto")) || a[0] != tab.first {
			t.Errorf("%s: em Segredos %q, no projeto %q", tab.part, a, b)
		}
		a, b = without(actions(t, all, tab.bar, "</span></div>"), "Todos", "Sem projeto · 1"), actions(t, one, tab.bar, "</span></div>")
		if !slices.Contains(b, "Anexar") || !slices.Equal(a, without(b, "Anexar")) {
			t.Errorf("%s: no topo, em Segredos %q, no projeto %q", tab.part, a, b)
		}
	}
}

func TestT426SameActionsVariables(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	s.Registry = regApp(cloneA)
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	none := func(*Window, []string) (string, error) { return "", nil }
	s.Export, s.Delete = none, none
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	s.SetTag = func(string, string) (string, error) { return "", nil }
	s.RenameFile = func(string, string) (string, error) { return "", nil }
	s.DetachFile = func(string) (string, error) { return "Saiu.", nil }
	withUpload(s)
	u, stop := serve(t, s)
	defer stop()
	all, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	one, _ := do(t, http.MethodGet, u+"/projetos?projeto=0123456789abcdef", http.StatusOK)
	row := regexp.MustCompile(`(?s)<div class="amb"><div class="grow"><div class="envl"><b class="mono">dev\.env\.enc</b>.*?</details></span>`)
	inAll := ""
	for _, r := range row.FindAllString(all, -1) {
		if strings.Contains(r, ">Aplicativo</a>") {
			inAll = r
		}
	}
	a, b := actions(t, inAll, "<span class=\"acts\">", "</span>"), actions(t, row.FindString(one), "<span class=\"acts\">", "</span>")
	for i := range a {
		a[i] = strings.Replace(a[i], "Tirar do projeto", "Tirar deste projeto", 1)
	}
	if len(a) < 6 || a[0] != "Editar valores" || !slices.Equal(a, b) {
		t.Errorf("em Segredos %q, no projeto %q", a, b)
	}
	// Every modal of the line opens over Segredos, too.
	for _, m := range regexp.MustCompile(`href="[^"]*(/projetos\?[^"#]*)#([a-z-]+)"`).FindAllStringSubmatch(inAll, -1) {
		if !strings.Contains(m[1], "aba=arquivos") {
			t.Errorf("%s sai de Segredos", m[1])
			continue
		}
		page, _ := do(t, http.MethodGet, u+strings.ReplaceAll(m[1], "&amp;", "&"), http.StatusOK)
		if !strings.Contains(page, `class="modal open" id="`+m[2]+`"`) {
			t.Errorf("%s não abre em Segredos", m[2])
		}
	}
}

// T427: a key made or brought in a project stays in it, and the page is the
// project's from beginning to end.
func TestT427KeysInProject(t *testing.T) {
	s, reg, _ := navServer(t)
	u, stop := serve(t, s)
	defer stop()
	const q = "?parte=chaves&projeto=" + shopID
	at := `/projetos` + strings.ReplaceAll(q, "&", "&amp;")
	page, _ := do(t, http.MethodGet, u+"/projetos"+q+"&nova=1", http.StatusOK)
	keyShot("s66-nova-no-projeto", page)
	if !strings.Contains(page, "Fica no projeto <b>Loja</b>.") || !strings.Contains(page, `/ssh/nova`+strings.ReplaceAll(q, "&", "&amp;")+`"`) || !strings.Contains(page, at+`">Cancelar</a>`) {
		t.Error("Nova não diz o projeto, ou não volta para ele")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	inProject := func(page string) bool {
		return strings.Contains(page, "<h1>Loja</h1>") && strings.Contains(page, `aria-current="page">Chaves SSH`)
	}
	_, page = postForm(t, u+"/ssh/nova"+q, url.Values{"csrf": {csrf}, "nome": {"nova"}})
	if !inProject(page) || !strings.Contains(page, "Ela já está no projeto Loja.") || !slices.Contains(reg.Projects[0].Keys, "k9") {
		t.Errorf("Nova: chaves da Loja %v", reg.Projects[0].Keys)
	}
	_, page = postForm(t, u+"/ssh/trazer"+q, url.Values{"csrf": {csrf}, "arquivo": {"id_loja"}})
	if !inProject(page) || !slices.Contains(reg.Projects[0].Keys, "k8") {
		t.Errorf("Trazer: chaves da Loja %v", reg.Projects[0].Keys)
	}
	code, page := postForm(t, u+"/ssh/trazer"+q, url.Values{"csrf": {csrf}, "arquivo": {"ruim"}})
	if code != http.StatusBadRequest || !inProject(page) || !strings.Contains(page, `class="modal open" id="ssh-trazer"`) || !strings.Contains(page, "a senha não confere") {
		t.Errorf("Trazer recusado: %d", code)
	}
	// In Segredos nothing is attached.
	n := len(reg.Projects[0].Keys)
	if _, page = postForm(t, u+"/ssh/nova", url.Values{"csrf": {csrf}, "nome": {"solta"}}); len(reg.Projects[0].Keys) != n || strings.Contains(page, "já está no projeto") {
		t.Error("a chave criada em Segredos foi para um projeto")
	}
	// The key exists even when attaching fails, and the page says so.
	s.ProjectKeys = func(string, []string, string) (string, error) { return "", errors.New("sem espaço no disco") }
	if _, page = postForm(t, u+"/ssh/nova"+q, url.Values{"csrf": {csrf}, "nome": {"x"}}); !strings.Contains(page, "Chave x criada. Ela ficou sem projeto: ") {
		t.Error("não disse que a chave ficou sem projeto")
	}
	for path, want := range map[string]string{
		"/ssh/testar" + q:                       "/projetos" + q,
		"/ssh/testar?q=loja":                    "/ssh?q=loja",
		"/ssh/testar":                           "/ssh",
		"/ssh/testar?parte=chaves&projeto=nada": "/ssh",
	} {
		r, _ := http.NewRequest(http.MethodPost, "http://x"+path, nil)
		if got := s.tabBack(r, sshPage); got != want {
			t.Errorf("%s volta para %s, quero %s", path, got, want)
		}
	}
}

// T428: a secure file sent in a project stays in it, and Concluir too.
func TestT428SafeInProject(t *testing.T) {
	s, _, f := navServer(t)
	u, stop := serve(t, s)
	defer stop()
	const q = "?parte=seguros&projeto=" + shopID
	page, _ := do(t, http.MethodGet, u+"/projetos"+q+"&enviar=1", http.StatusOK)
	keyShot("s66-enviar-no-projeto", page)
	if !strings.Contains(page, "Fica no projeto <b>Loja</b>.") || strings.Contains(page, `type="checkbox" name="projeto"`) {
		t.Error("Enviar não diz o projeto")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	_, page, at := safePost(t, u+"/seguros/enviar"+q, "csrf", csrf, "arquivo:a.pfx", safeCanary)
	if len(f.attached) != 2 || !slices.Equal(f.attached[1], []string{shopID}) {
		t.Errorf("anexou %v", f.attached)
	}
	if !strings.HasSuffix(at.Path, "/projetos") || at.Query().Get("projeto") != shopID || !strings.Contains(page, "no projeto <b>Loja</b>") || !strings.Contains(page, `parte=seguros&amp;projeto=`+shopID+`">Concluir</a>`) {
		t.Errorf("depois de enviar: %s", at)
	}
	code, page := postForm(t, u+"/seguros/renomear"+q, url.Values{"csrf": {csrf}, "id": {pfxID}, "nome": {"outro.pfx"}})
	if code != http.StatusBadRequest || !strings.Contains(page, "<h1>Loja</h1>") || !strings.Contains(page, `value="outro.pfx"`) {
		t.Errorf("renomear recusado: %d", code)
	}
	if _, page = postForm(t, u+"/seguros/baixar"+q, url.Values{"csrf": {csrf}, "id": {pfxID}}); !strings.Contains(page, "certificado-a1.pfx baixado") {
		t.Error("baixar no projeto não disse que baixou")
	}
}

// T429: Excluir says the other projects and offers to only take it out of
// this one; in Segredos, only says where it is used.
func TestT429DeleteUsedElsewhere(t *testing.T) {
	s, reg, _ := navServer(t)
	u, stop := serve(t, s)
	defer stop()
	for path, want := range map[string]string{
		"/projetos?parte=chaves&projeto=" + shopID: "Também é usada em Painel Web.",
		"/ssh": "É usada em Loja e Painel Web.",
		"/projetos?parte=seguros&projeto=" + shopID + "&excluir=" + pfxID: "Também é usado em Painel Web.",
		"/seguros?excluir=" + pfxID:                                       "É usado em Loja e Painel Web.",
	} {
		page, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if !strings.Contains(page, want) || strings.Contains(page, ">Só tirar de Loja</button>") != strings.HasPrefix(path, "/projetos") {
			t.Errorf("%s: sem %q, ou com a saída no lugar errado", path, want)
		}
	}
	reg.Projects[1].Keys = nil
	page, _ := do(t, http.MethodGet, u+"/projetos?parte=chaves&projeto="+shopID, http.StatusOK)
	if strings.Contains(page, "Também é usada") || strings.Contains(page, "Só tirar de") {
		t.Error("avisa de outros projetos sem haver")
	}
}

// T430: the search of every tab goes by names and keeps the place; Sem projeto
// shows what is still to be organized.
func TestT430SearchTabs(t *testing.T) {
	s, reg, f := navServer(t)
	f.files = append(f.files, SafeFile{ID: "0f0f0f0f0f0f0f0f", Name: "solto.p12"})
	u, stop := serve(t, s)
	defer stop()
	for path, want := range map[string][2]string{
		"/ssh?q=exemplo.com":     {"Servidor da loja", "Servidor de testes"},
		"/ssh?filtro=soltos":     {"Servidor de testes", "Servidor da loja"},
		"/ssh?q=painel":          {"Servidor da loja", "Servidor de testes"},
		"/seguros?q=P12":         {"solto.p12", "certificado-a1.pfx"},
		"/seguros?filtro=soltos": {"solto.p12", "certificado-a1.pfx"},
		"/projetos?parte=chaves&busca=web&projeto=" + shopID: {"Servidor da loja", "Nenhuma chave com essa busca"},
	} {
		page, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		list := page
		if i := strings.Index(page, `<div class="modal" id="anexar`); i > 0 {
			list = page[:i]
		}
		if !strings.Contains(list, want[0]) || strings.Contains(list, want[1]) {
			t.Errorf("%s: quero %q sem %q", path, want[0], want[1])
		}
	}
	page, _ := do(t, http.MethodGet, u+"/projetos?parte=chaves&busca=nada&projeto="+shopID, http.StatusOK)
	if !strings.Contains(page, "Nenhuma chave com essa busca.") || !strings.Contains(page, `name="parte" value="chaves"`) || !strings.Contains(page, `name="projeto" value="`+shopID+`"`) {
		t.Error("a busca no projeto não diz que não achou, ou perde o lugar")
	}
	page, _ = do(t, http.MethodGet, u+"/ssh?q="+url.QueryEscape(`"><b id=x>`), http.StatusOK)
	if strings.Contains(page, "<b id=x>") {
		t.Error("busca sem escape")
	}
	reg.Projects[1].Keys = []string{"k1", "k2"}
	if page, _ = do(t, http.MethodGet, u+"/ssh?filtro=soltos", http.StatusOK); !strings.Contains(page, "Todas as chaves têm projeto.") {
		t.Error("Sem projeto vazio não diz que está tudo organizado")
	}
}

// T431: Projetos desta chave marks the ones of the key and sends the choice.
func TestT431ProjectsOfKey(t *testing.T) {
	s, _, _ := navServer(t)
	got := ""
	s.SSH.SetProjects = func(id string, ps []string) (string, error) {
		got = id + "=" + strings.Join(ps, ",")
		return "Guardado.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	const q = "?parte=chaves&projeto=" + shopID
	page, _ := do(t, http.MethodGet, u+"/projetos"+q+"&projetos=k1", http.StatusOK)
	keyShot("s66-projetos-da-chave", page)
	if !strings.Contains(page, `id="projetos-chave"`) || strings.Count(page, `" checked> <span><b>`) != 2 {
		t.Error("Projetos desta chave não marca os da chave")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	_, page = postForm(t, u+"/ssh/projetos"+q, url.Values{"csrf": {csrf}, "chave": {"k1"}, "projeto": {panelID}})
	if got != "k1="+panelID || !strings.Contains(page, "Guardado.") || !strings.Contains(page, "<h1>Loja</h1>") {
		t.Errorf("guardou %q", got)
	}
	if page, _ = do(t, http.MethodGet, u+"/ssh?projetos=nada", http.StatusOK); strings.Contains(page, "modal open") {
		t.Error("abriu o modal de uma chave que não existe")
	}
}
