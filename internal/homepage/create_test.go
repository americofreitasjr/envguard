package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/editor"
	"github.com/americofreitasjr/envguard/internal/envfile"
)

type created struct {
	project, tag, from string
	data               string
	calls              int
}

// createServer is attachServer with a CreateFile that keeps what it gets; prd
// of Loja exists.
func createServer(t *testing.T) (*Server, *created, string) {
	s, reg, _ := attachServer(t)
	here := reg.Projects[0].Folders[0].Path
	data, err := os.ReadFile(encFixture(t, s))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := envfile.ParseEnc(data)
	f.SetTag("prd")
	file := filepath.Join(here, ".env.prd.enc")
	if err := os.WriteFile(file, f.MarshalEnc(), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Scan = append(s.Scan, here)
	id, _ := age.GenerateX25519Identity()
	c := &created{}
	s.CreateFile = func(project string, at FilePlace, from string, saved func(NewFile)) (*editor.Session, error) {
		tag := at.Tag
		c.calls++
		c.project, c.tag, c.from = project, tag, from
		if tag == "prd" {
			return nil, &PlaceErrors{Tag: "Loja já tem o ambiente prd. Escolha outro nome ou edite o que existe."}
		}
		ses := &editor.Session{New: true, Project: "Loja", FileLabel: tag, File: &envfile.File{}, Values: map[string]string{}, Recips: []age.Recipient{id.Recipient()}}
		if from != "" {
			ses.Names = []string{"DB_PASSWORD"}
		}
		ses.Save = func(data []byte, ch editor.Changes) error {
			c.data = string(data)
			n := NewFile{Name: "dev.env.enc", Tag: tag, Blank: ch.Blank}
			if project == "" {
				n.Rel = "a-organizar/dev.env.enc"
			} else {
				n.Project = "Loja"
			}
			saved(n)
			return nil
		}
		return ses, nil
	}
	return s, c, file
}

// T375 (doc 06 §60): Criar arquivo on the project and on Arquivos; a refused
// environment is said under its field, with what was typed; the editor opens
// in the same window and the end comes back with the notice.
func TestT375CreateFromTheWindow(t *testing.T) {
	s, c, file := createServer(t)
	s.ProtectPlan = func(string) (ProtectPlan, error) { return ProtectPlan{}, ErrNoEnv }
	s.Protect = func(string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()

	page, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	menu, _, _ := strings.Cut(page, "</details>")
	if !strings.Contains(page, `criar=1#criar" title="Novo ambiente" aria-label="Novo ambiente">Novo</a>`) || !strings.Contains(menu, `aba=arquivos#proteger">Proteger uma pasta</a>`) || strings.Contains(page, `class="btn" href="#proteger"`) {
		t.Error("aba Variáveis sem Novo, ou Proteger uma pasta fora de Mais ações")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?projeto="+panelID, http.StatusOK)
	if !strings.Contains(page, `<a class="btn primary" href="`) || !strings.Contains(page, `projeto=`+panelID+`&amp;criar=1#criar" title="Novo ambiente" aria-label="Novo ambiente">Novo</a>`) {
		t.Error("projeto sem arquivos não destaca Novo")
	}

	page, _ = do(t, http.MethodGet, u+"/projetos?projeto="+shopID+"&criar=1", http.StatusOK)
	_, modal, _ := strings.Cut(page, `id="criar"`)
	if !strings.Contains(modal, "de um ambiente de Loja, do zero") || !strings.Contains(modal, `name="ambiente" value="dev"`) || !strings.Contains(modal, "Os mesmos nomes de prd (2 variáveis)") || !strings.Contains(modal, ">Em branco<") {
		t.Fatalf("modal: %.1500s", modal)
	}
	keyShot("criar", page)
	csrf := csrfRe.FindStringSubmatch(page)[1]

	at := u + "/criar?projeto=" + shopID
	code, page := postForm(t, at, url.Values{"csrf": {csrf}, "projeto-id": {shopID}, "ambiente": {"prd"}, "nomes": {""}})
	_, modal, _ = strings.Cut(page, `id="criar"`)
	if code != http.StatusBadRequest || !strings.Contains(fieldOf(t, modal, "ambiente"), "já tem o ambiente prd") || !strings.Contains(modal, `value="prd"`) || !strings.Contains(modal, `<option value="" selected>`) || strings.Count(page, "já tem o ambiente prd") != 1 {
		t.Fatalf("recusa = %d", code)
	}

	calls := c.calls
	outside := filepath.Join(t.TempDir(), "x.env.enc")
	for name, form := range map[string]url.Values{
		"sem token":              {"projeto-id": {shopID}, "ambiente": {"dev"}},
		"arquivo de fora":        {"csrf": {csrf}, "projeto-id": {shopID}, "ambiente": {"dev"}, "nomes": {outside}},
		"arquivo de outro":       {"csrf": {csrf}, "projeto-id": {panelID}, "ambiente": {"dev"}, "nomes": {file}},
		"nomes sem projeto":      {"csrf": {csrf}, "ambiente": {"dev"}, "nomes": {file}},
		"projeto que não existe": {"csrf": {csrf}, "projeto-id": {"nada"}, "ambiente": {"dev"}},
	} {
		if code, _ := postForm(t, u+"/criar", form); code < 400 {
			t.Errorf("%s = %d", name, code)
		}
	}
	if c.calls != calls {
		t.Fatal("um pedido recusado abriu o editor")
	}

	open := func(form url.Values) (string, string) {
		t.Helper()
		form.Set("csrf", csrf)
		resp, err := http.PostForm(u+"/criar", form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		addr := resp.Request.URL.String()
		page, _ := do(t, http.MethodGet, addr, http.StatusOK)
		return addr, page
	}
	ed, page := open(url.Values{"projeto-id": {shopID}, "ambiente": {"hml"}, "nomes": {file}})
	if !strings.Contains(ed, "/criando/") || !strings.Contains(page, "<h1>Novo ambiente</h1>") || !strings.Contains(page, `class="nome-inicial" value="DB_PASSWORD"`) || c.from != file || c.project != shopID {
		t.Fatalf("editor em %s", ed)
	}
	mine := csrfRe.FindStringSubmatch(page)[1]
	if code, _ := postForm(t, ed+"/save", url.Values{"csrf": {csrf}, "nk0": {"A"}, "nv0": {canary}}); code != http.StatusForbidden {
		t.Errorf("gravar com o token de outra página = %d", code)
	}
	req, _ := http.NewRequest(http.MethodGet, ed, nil)
	req.Host = "exemplo.com"
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Error("o editor responde a outro endereço")
	}
	back := strings.Replace(ed, "/criando/", "/criado/", 1)
	code, page = postForm(t, ed+"/save", url.Values{"csrf": {mine}, "nk0": {"DB_PASSWORD"}, "nv0": {canary}, "nk1": {"FALTA"}, "nv1": {""}})
	if code != http.StatusOK || !strings.Contains(page, "Arquivo criado") || !strings.Contains(page, back[strings.Index(back, "/h/"):]) || c.data == "" || strings.Contains(c.data+page, canary) {
		t.Fatalf("gravar = %d", code)
	}
	page, _ = do(t, http.MethodGet, back, http.StatusOK)
	if !strings.Contains(page, "hml criado em Loja, já cifrado no cofre. Ainda sem valor: FALTA.") || !strings.Contains(page, "<h1>Loja</h1>") {
		t.Error("a volta não diz o que foi criado")
	}

	// Without a project, the end offers one.
	ed, page = open(url.Values{"ambiente": {"dev"}})
	postForm(t, ed+"/save", url.Values{"csrf": {csrfRe.FindStringSubmatch(page)[1]}, "nk0": {"A"}, "nv0": {canary}})
	page, _ = do(t, http.MethodGet, strings.Replace(ed, "/criando/", "/criado/", 1), http.StatusOK)
	if !strings.Contains(page, `id="anexar"`) || !strings.Contains(page, "De qual projeto é") {
		t.Error("o fim não oferece um projeto")
	}

	// Canceled: back to where it began, with nothing said to be made.
	ed, page = open(url.Values{"projeto-id": {shopID}, "ambiente": {"dev"}})
	c.data = ""
	postForm(t, ed+"/cancel", url.Values{"csrf": {csrfRe.FindStringSubmatch(page)[1]}})
	page, _ = do(t, http.MethodGet, strings.Replace(ed, "/criando/", "/criado/", 1), http.StatusOK)
	if c.data != "" || strings.Contains(page, "já cifrado no cofre.") || !strings.Contains(page, "<h1>Loja</h1>") {
		t.Error("cancelar")
	}

	// A folder with nothing to protect.
	page, _ = do(t, http.MethodGet, u+"/projetos?aba=arquivos&proteger="+url.QueryEscape("/srv/novo"), http.StatusOK)
	if !strings.Contains(page, "Começar do zero") || !strings.Contains(page, "novo=1") || !strings.Contains(page, "pasta=%2Fsrv%2Fnovo") {
		t.Error("a pasta vazia não oferece começar do zero")
	}
	// The folder goes to Novo projeto, without the search of Proteger uma pasta.
	page, _ = do(t, http.MethodGet, u+"/projetos?novo=1&pasta="+url.QueryEscape(t.TempDir()), http.StatusOK)
	if !strings.Contains(page, `id="novo-projeto"`) || strings.Contains(page, `open" id="proteger"`) || strings.Contains(page, "Pastas procuradas") {
		t.Error("Novo projeto abre com Proteger uma pasta por cima")
	}
}

// Another error of the action is said on the page, not lost.
func TestT375OtherErrorShown(t *testing.T) {
	s, _, _ := createServer(t)
	s.CreateFile = func(string, FilePlace, string, func(NewFile)) (*editor.Session, error) {
		return nil, errors.New("falta conferir quem tem acesso")
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos&criar=1", http.StatusOK)
	code, page := postForm(t, u+"/criar?aba=arquivos", url.Values{"csrf": {csrfRe.FindStringSubmatch(page)[1]}, "ambiente": {"dev"}})
	if code != http.StatusBadRequest || strings.Count(page, "alta conferir quem tem acesso") != 1 {
		t.Fatalf("%d", code)
	}
}
