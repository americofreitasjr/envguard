package release

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/request"
)

func render(t *testing.T, d approveData) string {
	t.Helper()
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, d); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Achado 9 da QA: an address that is not of the open request answers 404
// with a page in Portuguese, not the browser's.
func TestNotFoundPage(t *testing.T) {
	w := httptest.NewRecorder()
	writeNotFound(w)
	b := w.Body.String()
	if w.Code != 404 || !strings.Contains(b, `lang="pt-BR"`) || !strings.Contains(b, "Página não encontrada") || !strings.Contains(b, notFoundMsg) {
		t.Fatalf("404: %d %s", w.Code, b)
	}
}

// Achados 10 e 47 da QA: with the name given in the setup, the approval uses
// it before the folder and in the details, like the home.
func TestApprovePageMachineName(t *testing.T) {
	defer func(old string) { machine = old; instance.SetWhere("") }(machine)
	req := &request.Request{Op: "run", File: "/src/api/.env.enc", ProjectRoot: "/src/api", Cwd: "/src/api", Host: "DEV-2024", User: "ana"}
	machine = ""
	if Machine() == "" {
		t.Fatal("sem nome do computador")
	}
	SetMachine("  Notebook da Ana ")
	if Machine() != "Notebook da Ana" {
		t.Fatalf("nome: %q", Machine())
	}
	page := render(t, pageData(req, "x", "y"))
	for _, want := range []string{"Notebook da Ana · /src/api", "Notebook da Ana · DEV-2024 / ana"} {
		if !strings.Contains(page, want) {
			t.Errorf("página sem %q", want)
		}
	}
}

// Achado 12 da QA: a run in a subfolder shows where the command runs, and the
// project's folder next to it.
func TestApprovePageRunInSubfolder(t *testing.T) {
	req := &request.Request{Op: "run", Argv: []string{"pwd"}, File: "/src/api/.env.enc", ProjectRoot: "/src/api", Cwd: "/src/api/src/deep", Default: true}
	d := pageData(req, "x", "y")
	d.Side = "Notebook da Ana"
	page := render(t, d)
	for _, want := range []string{"Notebook da Ana · /src/api/src/deep", "Pasta do projeto", "· padrão"} {
		if !strings.Contains(page, want) {
			t.Errorf("página sem %q", want)
		}
	}
	req.Cwd = "/src/api/"
	if page := render(t, pageData(req, "x", "y")); strings.Contains(page, "Pasta do projeto") {
		t.Error("na raiz do projeto, a pasta aparece duas vezes")
	}
}

// Achado 19 da QA: "PEDIDO POR" has the names apart in the text too (screen
// readers, copy), not only by the CSS.
func TestApprovePageOriginText(t *testing.T) {
	req := &request.Request{Op: "edit", File: "/src/api/.env.enc", Origin: []string{"sh", "sh"}}
	page := render(t, pageData(req, "x", "y"))
	if !strings.Contains(page, "<span>sh</span> <span>sh</span>") {
		t.Fatal("PEDIDO POR sem separador no texto")
	}
}

// Achado 92 da QA: the approval of "A cada pedido" says it in the home's
// words, without "0 (autenticação a cada solicitação)".
func TestApprovePageReauthEveryRequest(t *testing.T) {
	req := &request.Request{Op: "config", Argv: []string{"config", "reauth", "0 (autenticação a cada solicitação)"}}
	page := render(t, pageData(req, "x", "y"))
	if !strings.Contains(page, "A cada pedido") || strings.Contains(page, "solicitação") || strings.Contains(page, "POR</div>") {
		t.Fatal("intervalo 0 com o texto antigo")
	}
	req.Argv[2] = "15 minutos"
	page = render(t, pageData(req, "x", "y"))
	if !strings.Contains(page, "SEM NOVO CÓDIGO OU LOGIN POR") || !strings.Contains(page, "15 minutos") {
		t.Fatal("intervalo de 15 minutos")
	}
}
