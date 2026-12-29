package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// T210 (doc 06 §36.1): Renomear… only on files of the vault; the modal opens
// from the row, saves, and a refusal reopens it with what was typed.
func TestT210RenameFileFromHome(t *testing.T) {
	s, loja, _, _, _, _, _ := groupServer(t)
	vaultFile := filepath.Join(filepath.Dir(filepath.Dir(loja)), "cofre", "github.com", "acme", "app", "dev.env.enc")
	vaultFile = filepath.Clean(vaultFile)
	var mu sync.Mutex
	var got [][2]string
	s.RenameFile = func(file, name string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, [2]string{file, name})
		if name == "prd" {
			return "", errors.New("o projeto já tem prd.enc; escolha outro nome")
		}
		return "dev.env.enc agora se chama " + name + ".enc.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	page := openProject(t, u, list, "app")
	// The page escapes the path as html/template does: lowercase %xx.
	hexRe := regexp.MustCompile(`%[0-9A-F]{2}`)
	esc := func(p string) string {
		return "renomear-arquivo=" + hexRe.ReplaceAllStringFunc(strings.ReplaceAll(url.QueryEscape(p), "+", "%20"), strings.ToLower) + "#renomear-arquivo"
	}
	if !strings.Contains(page, esc(vaultFile)) {
		t.Fatal("arquivo do cofre sem Renomear…")
	}
	if page := openProject(t, u, list, "loja"); strings.Contains(page, esc(filepath.Join(loja, "dev.env.enc"))) {
		t.Fatal("Renomear… num arquivo fora do cofre")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	page, _ = do(t, http.MethodGet, u+"/projetos?renomear-arquivo="+url.QueryEscape(vaultFile), http.StatusOK)
	if !strings.Contains(page, `id="renomear-arquivo"`) || !strings.Contains(page, `value="dev.env"`) {
		t.Fatal("modal Renomear sem o nome atual")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?renomear-arquivo="+url.QueryEscape(filepath.Join(loja, "dev.env.enc")), http.StatusOK)
	if strings.Contains(page, `id="renomear-arquivo"`) {
		t.Fatal("modal Renomear para arquivo fora do cofre")
	}
	code, page := postForm(t, u+"/renomear", url.Values{"csrf": {csrf}, "arquivo": {vaultFile}, "nome": {"prd"}})
	if code != http.StatusBadRequest || !strings.Contains(page, `id="renomear-arquivo"`) || !strings.Contains(page, `value="prd"`) ||
		strings.Count(page, "o projeto já tem prd.enc") != 1 {
		t.Fatalf("recusa do Renomear = %d, modal %v, valor %v, erro %d", code, strings.Contains(page, `id="renomear-arquivo"`), strings.Contains(page, `value="prd"`), strings.Count(page, "o projeto já tem prd.enc"))
	}
	if code, page = postForm(t, u+"/renomear", url.Values{"csrf": {csrf}, "arquivo": {vaultFile}, "nome": {".env"}}); code != http.StatusOK ||
		!strings.Contains(page, "agora se chama .env.enc") || strings.Contains(page, `id="renomear-arquivo"`) {
		t.Fatalf("renomear = %d", code)
	}
	if code, _ := postForm(t, u+"/renomear", url.Values{"arquivo": {vaultFile}, "nome": {"x"}}); code == http.StatusOK {
		t.Fatal("renomear sem CSRF aceito")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[1] != [2]string{vaultFile, ".env"} {
		t.Fatalf("chamadas: %v", got)
	}
	if strings.Contains(page, canary) {
		t.Fatal("valor na página")
	}
}

// T212 (doc 06 §36.2): a model name on Conferir gets the warning and
// "Guardar como" with .env; the name chosen goes to Ligar; empty keeps it;
// another model name is refused on its line.
func TestT212UploadTemplateName(t *testing.T) {
	s, _, _ := uploadServer(t)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "local/loja"}}}
	}
	link := s.OrganizeLink
	var mu sync.Mutex
	names := map[string]string{}
	s.OrganizeLink = func(rel, project, d, name string, at FilePlace, merge bool) (string, error) {
		mu.Lock()
		names[rel] = name
		mu.Unlock()
		return link(rel, project, d, name, at, merge)
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	body, ctype := multipartBody(t, csrf, true, part{".env.example", "A=ENVGUARD_CANARY_tpl_1\n"}, part{".env.sample", "A=ENVGUARD_CANARY_tpl_2\n"}, part{"dev.env", "A=ENVGUARD_CANARY_tpl_3\n"})
	_, page, _ = postUpload(t, u, "", body, ctype)
	id := envioRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, ".env.example é nome de arquivo modelo") || !strings.Contains(page, `name="nome-0" value=".env"`) ||
		!strings.Contains(page, `name="nome-1" value=".env"`) || strings.Contains(page, `name="nome-2"`) {
		i := strings.Index(page, "Conferir")
		t.Fatalf("Conferir sem o aviso de modelo e o Guardar como: %s", page[i:min(len(page), i+3000)])
	}
	form := url.Values{"csrf": {csrf}, "acao": {"guardar"}, "projeto-0": {"aaaa1111aaaa1111"}, "projeto-1": {"aaaa1111aaaa1111"}, "projeto-2": {"aaaa1111aaaa1111"}, "tag-2": {"dev"},
		"nome-0": {".env.template"}, "nome-1": {""}}
	if code, page := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusBadRequest || !strings.Contains(page, ".env.template é nome de arquivo modelo") {
		t.Fatalf("nome de modelo no Guardar como = %d", code)
	} else if i, j := strings.Index(page, `name="nome-0"`), strings.Index(page, ".env.template é nome de arquivo modelo"); j < i || strings.Contains(page[i:j], `name="tag-0"`) {
		t.Fatal("o erro do Guardar como não está embaixo do campo, antes da tag") // teste da rc.14
	}
	form.Set("nome-0", `a\b`)
	if _, page := postForm(t, u+"/enviar/destino?envio="+id, form); !strings.Contains(page, `nome inválido: a\b;`) {
		t.Fatal("a barra invertida veio dobrada no erro")
	}
	form.Set("nome-0", "local.env")
	if code, _ := postForm(t, u+"/enviar/destino?envio="+id, form); code != http.StatusOK {
		t.Fatalf("guardar = %d", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if names["a-organizar/.env.example.enc"] != "local.env.enc" || names["a-organizar/.env.sample.enc"] != "" || names["a-organizar/dev.env.enc"] != "" {
		t.Fatalf("nomes passados ao Ligar: %v", names)
	}
}

// Achado do teste da rc.14: a file name with a space in the command to copy
// comes in quotes, so the pasted line works.
func TestShellArgQuotesNames(t *testing.T) {
	if got := shellArg("hml corrigido.env.enc", "linux"); got != "'hml corrigido.env.enc'" {
		t.Fatalf("linux: %q", got)
	}
	if got := shellArg("dev.env.enc", "windows"); got != "dev.env.enc" {
		t.Fatalf("sem espaço: %q", got)
	}
}
