package homepage

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// appsServer is attachServer with Shop, kept in the vault: api (dev, prd) in a
// folder and site (dev) in another.
func appsServer(t *testing.T) (*Server, map[string]string, *[]FilePlace) {
	s, reg, _ := attachServer(t)
	data, err := os.ReadFile(encFixture(t, s))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	vaultDir := filepath.Join(root, "cofre")
	entry := filepath.Join(vaultDir, "local", "shop")
	paths := map[string]string{"api": filepath.Join(root, "api"), "site": filepath.Join(root, "site")}
	_ = os.MkdirAll(entry, 0o700)
	if err := exec.Command("git", "init", "-q", vaultDir).Run(); err != nil {
		t.Skip("sem git")
	}
	p := RegProject{ID: "dddd4444dddd4444", Name: "Shop", Slug: "shop", Entry: "local/shop", Here: true}
	for _, c := range []struct{ app, tag string }{{"site", "dev"}, {"api", "prd"}, {"api", "dev"}} {
		_ = os.MkdirAll(paths[c.app], 0o755)
		f, _ := envfile.ParseEnc(data)
		f.SetTag(c.tag)
		name := filepath.Join(entry, c.app+"-"+c.tag+".env.enc")
		if err := os.WriteFile(name, f.MarshalEnc(), 0o600); err != nil {
			t.Fatal(err)
		}
		paths[c.app+"-"+c.tag] = name
		p.Files = append(p.Files, RegFile{File: name, App: c.app, Folder: paths[c.app], Own: true})
	}
	p.Folders = []RegFolder{{Machine: "NOTE-ANA", Path: paths["api"], Mine: true, Own: true}, {Machine: "NOTE-ANA", Path: paths["site"], Mine: true, Own: true}}
	reg.Projects = append(reg.Projects, p)
	s.VaultMap = func([]string) (string, map[string][]string) { return vaultDir, map[string][]string{"local/shop": nil} }
	var got []FilePlace
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	s.SetPlace = func(file string, at FilePlace) (string, error) {
		got = append(got, at)
		if at.App == "api" && at.Tag == "dev" {
			return "", &PlaceErrors{Tag: "Shop já tem api · dev. Escolha outra aplicação ou outro ambiente."}
		}
		return "Shop: " + appTag(at.App, at.Tag), nil
	}
	return s, paths, &got
}

const appsID = "dddd4444dddd4444"

// T389 (doc 06 §61.1): the page of a project with applications groups the
// files by them, each with its folder, and gives the commands that work.
func TestT389ProjectWithApplications(t *testing.T) {
	s, paths, _ := appsServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?projeto="+appsID, http.StatusOK)
	keyShot("projeto-aplicacoes", page)
	at := 0
	for _, want := range []string{"2 aplicações · 3 arquivos de variáveis", "Na pasta de cada aplicação.", "run shop/api:dev -- npm start", `<h3 class="apl">api</h3>`, paths["api"], `<h3 class="apl">site</h3>`, paths["site"]} {
		i := strings.Index(page[at:], want)
		if i < 0 {
			t.Fatalf("a página não tem %q nesta ordem", want)
		}
		at += i
	}
	if strings.Count(page, `class="apl"`) != 2 || strings.Contains(page, "#pastas-projeto") {
		t.Error("aplicações repetidas, ou pastas do projeto onde só há pastas de arquivos")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	if !strings.Contains(page, "Shop · api") || !strings.Contains(page, `form="ed-solto" name="editar"`) {
		t.Error("Variáveis sem a aplicação, ou sem Editar valores nos arquivos sem projeto")
	}
	// Without applications the page stays as it was.
	page, _ = do(t, http.MethodGet, u+"/projetos?projeto="+shopID, http.StatusOK)
	if strings.Contains(page, `class="apl"`) || strings.Contains(page, "aplicações") {
		t.Error("um projeto sem aplicações fala delas")
	}
}

// T390 (doc 06 §61.1): Aplicação, ambiente e pasta opens with what the file
// has; a refusal is under its field with what was typed; the folder picker
// keeps the form and comes back to it.
func TestT390PlaceModal(t *testing.T) {
	s, paths, got := appsServer(t)
	u, stop := serve(t, s)
	defer stop()
	at := u + "/projetos?projeto=" + appsID + "&lugar=" + url.QueryEscape(paths["site-dev"])
	page, _ := do(t, http.MethodGet, at, http.StatusOK)
	keyShot("lugar", page)
	if !strings.Contains(page, "Do arquivo site · dev, em Shop.") || !strings.Contains(fieldOf(t, page, "aplicacao"), `value="site"`) || !strings.Contains(fieldOf(t, page, "pasta-arquivo"), paths["site"]) {
		t.Fatal("o modal não vem com o que o arquivo tem")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	form := url.Values{"csrf": {csrf}, "arquivo": {paths["site-dev"]}, "aplicacao": {"api"}, "ambiente": {"dev"}, "pasta-arquivo": {paths["api"]}}
	_, page = postForm(t, u+"/lugar?projeto="+appsID, form)
	_, modal, _ := strings.Cut(page, `id="lugar"`)
	if !strings.Contains(fieldOf(t, modal, "ambiente"), "Shop já tem api · dev") || !strings.Contains(fieldOf(t, modal, "aplicacao"), `value="api"`) {
		t.Error("a recusa não está no campo, ou perdeu o que foi escrito")
	}
	form.Set("acao", "escolher")
	form.Set("aplicacao", "loja nova")
	_, page = postForm(t, u+"/lugar?projeto="+appsID, form)
	if len(*got) != 1 || !strings.Contains(page, "Escolher a pasta do arquivo") {
		t.Fatalf("Escolher a pasta não abriu o seletor (%d gravações)", len(*got))
	}
	if !strings.Contains(page, "Escolher esta pasta") || !strings.Contains(page, "aplicacao=loja&#43;nova") && !strings.Contains(page, "aplicacao=loja+nova") {
		t.Error("o seletor não leva o que foi escrito")
	}
	back := at + "&aplicacao=loja&ambiente=hml&pasta-arquivo=" + url.QueryEscape(paths["api"])
	page, _ = do(t, http.MethodGet, back, http.StatusOK)
	if !strings.Contains(fieldOf(t, page, "aplicacao"), `value="loja"`) || !strings.Contains(fieldOf(t, page, "pasta-arquivo"), paths["api"]) {
		t.Error("a volta do seletor perdeu o formulário")
	}
	form.Del("acao")
	form.Set("aplicacao", "loja")
	if code, _ := postForm(t, u+"/lugar?projeto="+appsID, form); code != http.StatusOK || len(*got) != 2 || (*got)[1] != (FilePlace{App: "loja", Tag: "dev", Folder: paths["api"]}) {
		t.Errorf("gravou %+v (%d)", *got, code)
	}
	// Never a file out of the page.
	if page, _ := do(t, http.MethodGet, u+"/projetos?projeto="+appsID+"&lugar=/etc/passwd", http.StatusOK); strings.Contains(page, `id="lugar"`) {
		t.Error("abriu o modal de um arquivo fora do projeto")
	}
}

// T391 (doc 06 §61.1): attaching and sending take the application; the same
// pair is refused under the field, and the same environment in another
// application is not.
func TestT391AttachWithApplication(t *testing.T) {
	s, _, _ := appsServer(t)
	var got []FilePlace
	s.OrganizeLink = func(_, _, _, _ string, at FilePlace, _ bool) (string, error) {
		got = append(got, at)
		return "anexado", nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos&ligar=a-organizar/dev.env.enc", http.StatusOK)
	keyShot("anexar-aplicacao", page)
	if !strings.Contains(page, `<span class="path">api, site</span>`) || !strings.Contains(page, "Ele passa a ser um arquivo desse projeto.") {
		t.Error("o modal não mostra as aplicações do projeto")
	}
	form := url.Values{"csrf": {csrfRe.FindStringSubmatch(page)[1]}, "arquivo": {"a-organizar/dev.env.enc"}, "projeto": {appsID}, "tag:a-organizar/dev.env.enc": {"dev"}, "app:a-organizar/dev.env.enc": {"API"}}
	_, page = postForm(t, u+"/organizar/ligar?aba=arquivos", form)
	if len(got) != 0 || !strings.Contains(page, "Shop já tem api · dev") {
		t.Errorf("o par repetido passou: %+v", got)
	}
	form.Set("app:a-organizar/dev.env.enc", "fila")
	postForm(t, u+"/organizar/ligar?aba=arquivos", form)
	if len(got) != 1 || got[0] != (FilePlace{App: "fila", Tag: "dev"}) {
		t.Errorf("anexou %+v", got)
	}
}
