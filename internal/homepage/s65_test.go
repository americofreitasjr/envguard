package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// bigServer is appsServer with Shop at eight files: worker (dev, hml, prd,
// stg), and one without an application, not encrypted as it should be.
func bigServer(t *testing.T) (*Server, map[string]string) {
	t.Helper()
	s, paths, _ := appsServer(t)
	data, err := os.ReadFile(paths["api-dev"])
	if err != nil {
		t.Fatal(err)
	}
	reg := s.Registry
	add := map[string]RegFile{}
	for _, tag := range []string{"dev", "hml", "prd", "stg", ""} {
		f, _ := envfile.ParseEnc(data)
		f.SetTag(tag)
		app, name := "worker", "worker-"+tag
		if tag == "" {
			app, name = "", "solto"
		}
		file := filepath.Join(filepath.Dir(paths["api-dev"]), name+".env.enc")
		body := f.MarshalEnc()
		if tag == "hml" {
			body = append(body, []byte("CANARIO_ABERTO=valor-ficticio-aberto\n")...)
		}
		if err := os.WriteFile(file, body, 0o600); err != nil {
			t.Fatal(err)
		}
		paths[name] = file
		add[file] = RegFile{File: file, App: app, Folder: paths["api"], Own: true}
	}
	s.Registry = func() RegView {
		v := reg()
		v.Projects = append([]RegProject(nil), v.Projects...)
		for i := range v.Projects {
			if v.Projects[i].ID == appsID {
				v.Projects[i].Files = append([]RegFile(nil), v.Projects[i].Files...)
				for _, f := range add {
					v.Projects[i].Files = append(v.Projects[i].Files, f)
				}
			}
		}
		return v
	}
	return s, paths
}

var appRe = regexp.MustCompile(`<details class="aplic"( open)?><summary><h3 class="apl">([^<]*)</h3>(.*?)</summary>`)

// openApps says which applications the page shows, and which are open.
func openApps(page string) (all, open string) {
	for _, m := range appRe.FindAllStringSubmatch(page, -1) {
		all += m[2] + ","
		if m[1] != "" {
			open += m[2] + ","
		}
	}
	return
}

const (
	eachApp  = "Sem aplicação,api,site,worker,"
	shopPage = "/projetos?projeto=" + appsID
)

// T420 (doc 06 §65.1): the page of a project has a tab for each kind of
// secret, with how many; an unknown one is Variáveis.
func TestT420ProjectTabs(t *testing.T) {
	s, _ := bigServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+shopPage, http.StatusOK)
	if !strings.Contains(page, `class="on" aria-current="page">Variáveis <span>8</span>`) || !strings.Contains(page, `parte=chaves&amp;projeto=`+appsID+`">Chaves SSH <span>0</span>`) {
		t.Error("abas sem a quantidade")
	}
	if !strings.Contains(page, "Usar no terminal") || strings.Contains(page, "Nenhuma chave neste projeto") {
		t.Error("Variáveis mostra outra aba")
	}
	page, _ = do(t, http.MethodGet, u+shopPage+"&parte=chaves", http.StatusOK)
	if !strings.Contains(page, `class="on" aria-current="page">Chaves SSH`) || !strings.Contains(page, "Nenhuma chave neste projeto") || strings.Contains(page, "Usar no terminal") || strings.Contains(page, `class="aplic"`) {
		t.Error("a aba Chaves SSH não mostra só as chaves")
	}
	// Mais ações and the answer of an action stay on the tab.
	if !strings.Contains(page, "parte=chaves&amp;projeto="+appsID+"&amp;renomear=") {
		t.Error("Mais ações sai da aba")
	}
	for _, other := range []string{"seguros", "outra"} { // no safe files here
		page, _ = do(t, http.MethodGet, u+shopPage+"&parte="+other, http.StatusOK)
		if !strings.Contains(page, `class="on" aria-current="page">Variáveis`) {
			t.Errorf("parte=%s não abre Variáveis", other)
		}
	}
}

// T421 (doc 06 §65.2): with many files the applications start closed, with the
// environments and the warnings on the line; with few, all open.
func TestT421AppsFold(t *testing.T) {
	s, _ := bigServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+shopPage, http.StatusOK)
	keyShot("projeto-abas", page)
	if all, open := openApps(page); all != eachApp || open != "" {
		t.Errorf("aplicações %q, abertas %q", all, open)
	}
	for _, m := range appRe.FindAllStringSubmatch(page, -1) {
		if m[2] == "worker" && (!strings.Contains(m[3], "valor sem cifra") || !strings.Contains(m[3], ">stg<")) {
			t.Errorf("a linha recolhida esconde o aviso ou os ambientes: %s", m[3])
		}
		if m[2] == "api" && strings.Contains(m[3], "valor sem cifra") {
			t.Error("o aviso está na aplicação errada")
		}
	}
	page, _ = do(t, http.MethodGet, u+shopPage+"&todas=1", http.StatusOK)
	if _, open := openApps(page); open != eachApp || !strings.Contains(page, "Recolher todas") {
		t.Errorf("Abrir todas abriu %q", open)
	}

	small, _, _ := appsServer(t)
	us, stops := serve(t, small)
	defer stops()
	page, _ = do(t, http.MethodGet, us+shopPage, http.StatusOK)
	if _, open := openApps(page); open != "api,site," || !strings.Contains(page, `name="busca"`) || strings.Contains(page, "Abrir todas") {
		t.Errorf("projeto pequeno: abertas %q", open)
	}
}

// T422 (doc 06 §65.1): the search goes by names, opens only what matched and
// never shows a value.
func TestT422SearchInProject(t *testing.T) {
	s, _ := bigServer(t)
	u, stop := serve(t, s)
	defer stop()
	for q, want := range map[string]string{"SITE": "site,", "stg": "worker,", "solto": "Sem aplicação,", "canario_aberto": "worker,", "valor-ficticio": "", "%zz": ""} {
		page, _ := do(t, http.MethodGet, u+shopPage+"&busca="+url.QueryEscape(q), http.StatusOK)
		if all, open := openApps(page); all != want || open != want {
			t.Errorf("busca %q: %q, abertas %q; quero %q", q, all, open, want)
		}
		if (want == "") != strings.Contains(page, "Nada encontrado com essa busca.") {
			t.Errorf("busca %q sem dizer o resultado", q)
		}
		if strings.Contains(page, "valor-ficticio-aberto") {
			t.Fatal("a página mostra um valor")
		}
	}
	page, _ := do(t, http.MethodGet, u+shopPage+"&busca=canario_aberto", http.StatusOK)
	if !strings.Contains(page, "<summary>CANARIO_ABERTO</summary>") || !strings.Contains(page, "1 resultado.") {
		t.Error("a busca não diz a variável que achou, ou quantos resultados")
	}
	// The search has its own form: the one of the files posts to /editar.
	if !regexp.MustCompile(`(?s)name="busca"[^>]*><button class="btn" type="submit">Buscar</button></form>.*<form method="post" action="[^"]*/editar`).MatchString(page) {
		t.Error("a busca está dentro do formulário dos arquivos")
	}
	page, _ = do(t, http.MethodGet, u+shopPage+"&busca="+url.QueryEscape(`"><b id=x>`), http.StatusOK)
	if strings.Contains(page, `<b id=x>`) {
		t.Error("busca sem escape")
	}
}

// T423 (doc 06 §65.2): after an action the page is on the same tab, with the
// application of the file open, also when the file changed application.
func TestT423BackToTheSamePlace(t *testing.T) {
	s, paths := bigServer(t)
	s.DetachFile = func(string) (string, error) { return "Saiu.", nil }
	s.ProjectKeys = func(string, []string, string) (string, error) { return "Anexada.", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+shopPage, http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	action := regexp.MustCompile(`formaction="[^"]*(/projeto/desanexar[^"]*)" name="desanexar" value="` + regexp.QuoteMeta(paths["site-dev"]) + `"`).FindStringSubmatch(page)
	if action == nil {
		t.Fatal("sem Tirar deste projeto")
	}
	_, page = postForm(t, u+strings.ReplaceAll(action[1], "&amp;", "&"), url.Values{"csrf": {csrf}, "desanexar": {paths["site-dev"]}})
	if _, open := openApps(page); open != "site," || !strings.Contains(page, "Saiu.") {
		t.Errorf("depois de tirar, abertas %q", open)
	}
	// The modal of a file, cancelled or saved, comes back to it.
	link := regexp.MustCompile(`href="[^"]*(/projetos\?[^"]*lugar=` + regexp.QuoteMeta(url.QueryEscape(paths["worker-stg"])) + `)#lugar"`).FindStringSubmatch(page)
	if link == nil {
		t.Fatal("sem Aplicação, ambiente e pasta")
	}
	page, _ = do(t, http.MethodGet, u+strings.ReplaceAll(link[1], "&amp;", "&"), http.StatusOK)
	if _, open := openApps(page); open != "worker," || !strings.Contains(page, `/projetos?aberta=worker&amp;projeto=`+appsID+`#">Cancelar`) {
		t.Errorf("com o modal, abertas %q", open)
	}
	_, page = postForm(t, u+"/lugar?aberta=worker&projeto="+appsID, url.Values{"csrf": {csrf}, "arquivo": {paths["worker-stg"]}, "aplicacao": {"site"}, "ambiente": {"stg"}})
	if _, open := openApps(page); open != "site," {
		t.Errorf("depois de mudar de aplicação, abertas %q", open)
	}
	_, page = postForm(t, u+"/projeto/chaves?parte=chaves&projeto="+appsID, url.Values{"csrf": {csrf}, "projeto": {appsID}, "chave": {"k1"}})
	if !strings.Contains(page, `class="on" aria-current="page">Chaves SSH`) || !strings.Contains(page, "Anexada.") {
		t.Error("anexar uma chave saiu da aba")
	}
	// What waits for an approval keeps the place, too.
	r, _ := http.NewRequest(http.MethodPost, "http://x/exportar?aberta=api&parte=chaves&busca=dev&todas=1&projeto="+appsID, nil)
	if got := projectsPage(r); got != "/projetos?aberta=api&busca=dev&parte=chaves&projeto="+appsID+"&todas=1" {
		t.Errorf("volta da aprovação: %s", got)
	}
}

// T424 (doc 06 §65.5): a button with a single word says the whole action when
// the mouse is over it and to who does not see the screen.
func TestT424ShortButtonsHaveTips(t *testing.T) {
	short := regexp.MustCompile(`<(?:a|button)\b([^>]*)>(Novo|Nova|Trazer|Anexar|Enviar)</(?:a|button)>`)
	tip := regexp.MustCompile(` title="([^"]+)" aria-label="([^"]+)"`)
	seen := 0
	for _, name := range []string{"homepage.html", "safe.html", "ssh.html"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range short.FindAllStringSubmatch(string(b), -1) {
			if strings.Contains(m[1], `type="submit"`) {
				continue // inside a modal, whose title says it
			}
			seen++
			w := tip.FindStringSubmatch(m[1])
			if w == nil || w[1] != w[2] || !strings.HasPrefix(w[1], m[2]+" ") {
				t.Errorf("%s: %s sem a dica: %s", name, m[2], m[1])
			}
		}
	}
	if seen < 9 {
		t.Errorf("só %d botões curtos", seen)
	}
}
