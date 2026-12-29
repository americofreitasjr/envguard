package homepage

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/safefiles"
)

const (
	safeCanary = "ENVGUARD_CANARY_seguro_62"
	pfxID      = "1111aaaa1111aaaa"
)

type fakeSafe struct {
	files    []SafeFile
	stored   map[string]int
	attached [][]string
	calls    []string
	data     []byte
}

// safeServer is attachServer with one secure file, in no project.
func safeServer(t *testing.T) (*Server, *RegView, *fakeSafe) {
	s, reg, _ := attachServer(t)
	f := &fakeSafe{stored: map[string]int{}, files: []SafeFile{{ID: pfxID, Name: "certificado-a1.pfx", Size: "4,2 KB", Sent: "28/12"}}}
	s.Safe = &SafeActions{
		List: func() []SafeFile { return slices.Clone(f.files) },
		Store: func(name string, data []byte) (string, string, error) {
			if strings.HasPrefix(name, "ruim") {
				return "", "", errors.New("está vazio")
			}
			f.stored[name] = len(data)
			return "id-" + name, name, nil
		},
		Attach: func(ids, ps []string) error { f.attached = append(f.attached, ids, ps); return nil },
		Rename: func(id, name string) (string, error) {
			return "", errors.New("já existe um arquivo seguro com este nome")
		},
		SetProjects: func(id string, ps []string) (string, error) {
			f.calls = append(f.calls, id+"="+strings.Join(ps, ","))
			return "ok", nil
		},
		ProjectFiles: func(p string, add []string, drop string) (string, error) {
			f.calls = append(f.calls, p+"+"+strings.Join(add, ",")+"-"+drop)
			return "ok", nil
		},
		Download: func(_ *Window, id string) (string, string, error) {
			return "certificado-a1.pfx", "não deve aparecer", nil
		},
		Replace: func(_ *Window, id string, data []byte) (string, error) {
			f.data = slices.Clone(data)
			return "trocado " + id, nil
		},
		Delete: func(_ *Window, id string) (string, error) { return "", errors.New("pedido negado") },
	}
	return s, reg, f
}

// safeBody is a form with fields and files, in this order.
func safeBody(t *testing.T, kv ...string) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for i := 0; i < len(kv); i += 2 {
		if name, ok := strings.CutPrefix(kv[i], "arquivo:"); ok {
			fw, _ := w.CreateFormFile("arquivo", name)
			_, _ = io.WriteString(fw, kv[i+1])
			continue
		}
		_ = w.WriteField(kv[i], kv[i+1])
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func safePost(t *testing.T, u string, kv ...string) (int, string, *url.URL) {
	t.Helper()
	body, ct := safeBody(t, kv...)
	resp, err := http.Post(u, ct, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Request.URL
}

// T400 (doc 06 §62): the tab, with and without files, and the project's section.
func TestT400SafeTab(t *testing.T) {
	s, reg, f := safeServer(t)
	reg.Projects[0].Safe, reg.Projects[1].Safe = []string{pfxID, "some-que-saiu"}, []string{pfxID}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/seguros", http.StatusOK)
	keyShot("seguros", page)
	tabs := page[strings.Index(page, `aria-label="Segredos"`):]
	at := 0
	for _, w := range []string{">Projetos<", ">Variáveis<", ">Arquivos seguros<", "Certificados, chaves de serviço", `title="Enviar arquivo seguro" aria-label="Enviar arquivo seguro">Enviar<`, "certificado-a1.pfx", "4,2 KB · enviado em 28/12", ">Loja<", ">Painel Web<", ">Baixar<", ">Renomear<", ">Anexar a projetos<", ">Substituir<", ">Excluir<"} {
		i := strings.Index(tabs[at:], w)
		if i < 0 {
			t.Fatalf("falta %s, nesta ordem", w)
		}
		at += i
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?parte=seguros&projeto="+shopID, http.StatusOK)
	keyShot("projeto-seguros", page)
	for _, w := range []string{"Certificados e outros arquivos deste projeto.", "certificado-a1.pfx", `name="tirar" value="` + pfxID + `"`, `name="do-projeto" value="` + shopID + `"`} {
		if !strings.Contains(page, w) {
			t.Errorf("a página do projeto não tem %s", w)
		}
	}
	page, _ = do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, "arquivos seguros") && !strings.Contains(page, "arquivo seguro") {
		t.Error("a lista de projetos não conta os arquivos seguros")
	}
	f.files = nil
	page, _ = do(t, http.MethodGet, u+"/seguros", http.StatusOK)
	keyShot("seguros-vazio", page)
	if !strings.Contains(page, "Nenhum arquivo ainda") || strings.Count(page, ">Enviar arquivo seguro<") != 1 {
		t.Error("sem arquivos, a tela não diz o que fazer uma vez só")
	}
}

// T401: several files of any type, each on its own; the projects marked; the
// original in Downloads can be deleted; nothing of the content on a page.
func TestT401SendSafe(t *testing.T) {
	s, _, f := safeServer(t)
	down := t.TempDir()
	s.Downloads = func() []string { return []string{down} }
	_ = os.WriteFile(filepath.Join(down, "a.pfx"), []byte(safeCanary), 0o600)
	var gone []string
	s.OriginalRemoved = func(p string) error { gone = append(gone, p); return nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/seguros?enviar&projeto="+panelID, http.StatusOK)
	keyShot("seguros-enviar", page)
	if !strings.Contains(page, `value="`+panelID+`" checked`) || strings.Contains(page, `value="`+shopID+`" checked`) || !strings.Contains(page, "Não pede aprovação para enviar.") {
		t.Error("o modal não marca o projeto, ou não diz da aprovação")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	big := strings.Repeat("x", safefiles.MaxSize+1)
	code, page, at := safePost(t, u+"/seguros/enviar", "csrf", csrf, "arquivo:a.pfx", safeCanary, "arquivo:ruim.txt", "x", "arquivo:grande.iso", big, "arquivo:b.zip", "PK\x03\x04", "projeto", shopID, "projeto", panelID)
	keyShot("seguros-enviado", page)
	if code != http.StatusOK || len(f.stored) != 2 || f.stored["a.pfx"] != len(safeCanary) {
		t.Fatalf("%d, guardou %v", code, f.stored)
	}
	for _, w := range []string{"2 arquivos guardados", "✓ a.pfx", "✓ b.zip", "ruim.txt não foi guardado: está vazio", "grande.iso não foi guardado: passa do limite de 10 MB", "<b>a.pfx</b> ainda está em"} {
		if !strings.Contains(page, w) {
			t.Errorf("falta %q", w)
		}
	}
	if strings.Contains(page, safeCanary) {
		t.Error("o conteúdo apareceu na página")
	}
	if len(f.attached) != 2 || !slices.Equal(f.attached[0], []string{"id-a.pfx", "id-b.zip"}) || !slices.Equal(f.attached[1], []string{shopID, panelID}) {
		t.Errorf("anexou %v", f.attached)
	}
	id := at.Query().Get("enviado")
	code, page = postForm(t, u+"/seguros/apagar?envio="+id, url.Values{"csrf": {csrf}, "i": {"0"}})
	if _, err := os.Stat(filepath.Join(down, "a.pfx")); err == nil || len(gone) != 1 || code != http.StatusOK || !strings.Contains(page, "foi apagado") || !strings.Contains(page, "2 arquivos guardados") {
		t.Errorf("apagar o original: %d, %v", code, gone)
	}
	// Nothing stored: the form comes back with the reason and the choice.
	code, page, _ = safePost(t, u+"/seguros/enviar", "csrf", csrf, "arquivo:ruim.txt", "x", "projeto", shopID)
	if code != http.StatusBadRequest || !strings.Contains(page, `id="enviar-seguro"`) || !strings.Contains(page, "está vazio.") || !strings.Contains(page, `value="`+shopID+`" checked`) {
		t.Errorf("recusa: %d", code)
	}
	if code, page, _ = safePost(t, u+"/seguros/enviar", "csrf", csrf); code != http.StatusBadRequest || !strings.Contains(page, "Escolha pelo menos um arquivo.") {
		t.Errorf("sem arquivo: %d", code)
	}
	// No token, a wrong one, or not first: no file is read.
	n := len(f.stored)
	for _, kv := range [][]string{{"arquivo:x", "1"}, {"csrf", "errado", "arquivo:x", "1"}, {"arquivo:x", "1", "csrf", csrf}} {
		for _, p := range []string{"/seguros/enviar", "/seguros/substituir"} {
			if code, _, _ := safePost(t, u+p, kv...); code != http.StatusForbidden {
				t.Errorf("%s %v: %d", p, kv[:1], code)
			}
		}
	}
	if len(f.stored) != n || f.data != nil {
		t.Error("leu um arquivo sem o token")
	}
}

// T402: the file downloaded is told once, with the warning; the other actions
// show their result, and a refusal opens its form again.
func TestT402SafeActions(t *testing.T) {
	s, _, f := safeServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/seguros?substituir="+pfxID, http.StatusOK)
	keyShot("seguros-substituir", page)
	if !strings.Contains(page, "faz o cofre crescer") {
		t.Error("Substituir não avisa que o cofre cresce")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	form := func(kv ...string) url.Values {
		v := url.Values{"csrf": {csrf}, "id": {pfxID}}
		for i := 0; i < len(kv); i += 2 {
			v.Add(kv[i], kv[i+1])
		}
		return v
	}
	_, page = postForm(t, u+"/seguros/baixar", form("do-projeto", shopID))
	keyShot("seguros-baixado", page)
	if !strings.Contains(page, "certificado-a1.pfx baixado") || !strings.Contains(page, "Apague depois de usar.") || strings.Contains(page, "não deve aparecer") {
		t.Error("não disse que baixou, com o aviso")
	}
	if page, _ = do(t, http.MethodGet, u+"/seguros", http.StatusOK); strings.Contains(page, `id="baixado"`) {
		t.Error("o aviso do arquivo baixado voltou")
	}
	if _, page, _ = safePost(t, u+"/seguros/substituir", "csrf", csrf, "id", pfxID, "arquivo:novo.pfx", safeCanary); string(f.data) != safeCanary || !strings.Contains(page, "trocado "+pfxID) || strings.Contains(page, safeCanary) {
		t.Error("não substituiu")
	}
	if code, page, _ := safePost(t, u+"/seguros/substituir", "csrf", csrf, "id", pfxID, "arquivo:novo.pfx", ""); code != http.StatusBadRequest || !strings.Contains(page, `id="substituir-seguro"`) || !strings.Contains(page, "O arquivo escolhido está vazio.") {
		t.Errorf("vazio: %d", code)
	}
	if code, page := postForm(t, u+"/seguros/renomear", form("nome", "outro.pfx")); code != http.StatusBadRequest || !strings.Contains(page, `value="outro.pfx"`) || !strings.Contains(page, "Já existe um arquivo seguro com este nome.") {
		t.Errorf("renomear: %d", code)
	}
	postForm(t, u+"/seguros/projetos", form("projeto", shopID, "projeto", panelID))
	postForm(t, u+"/projeto/seguros?projeto="+shopID, form("projeto", shopID, "seguro", pfxID))
	postForm(t, u+"/projeto/seguros?projeto="+shopID, form("projeto", shopID, "tirar", pfxID))
	if want := []string{pfxID + "=" + shopID + "," + panelID, shopID + "+" + pfxID + "-", shopID + "+-" + pfxID}; !slices.Equal(f.calls, want) {
		t.Errorf("projetos: %v", f.calls)
	}
	if code, page := postForm(t, u+"/seguros/excluir", form()); code != http.StatusBadRequest || !strings.Contains(page, "pedido negado") {
		t.Errorf("excluir: %d", code)
	}
	for _, q := range []string{"renomear", "projetos", "excluir"} {
		page, _ := do(t, http.MethodGet, u+"/seguros?"+q+"="+pfxID, http.StatusOK)
		keyShot("seguros-"+q, page)
		if !strings.Contains(page, `id="`+q+`-seguro"`) {
			t.Errorf("%s não abre", q)
		}
	}
}

// T400 (doc 06 §62.4): before uninstalling, the copy of the vault is offered;
// the secure files are not in it, and the page says so.
func TestT400UninstallSaysTheCopyHasNoSafeFiles(t *testing.T) {
	const note = "Os arquivos seguros não vão na cópia"
	s, _, f := safeServer(t)
	s.Vault = func([]string, []projects.Project) VaultView { return VaultView{Exists: true} }
	s.Uninstall = func([]string) UninstallView { return UninstallView{} }
	u, stop := serve(t, s)
	defer stop()
	if page, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK); !strings.Contains(page, note) {
		t.Error("não avisa que a cópia não tem os arquivos seguros")
	}
	f.files = nil
	if page, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK); strings.Contains(page, note) {
		t.Error("avisa sem haver nenhum")
	}
}
