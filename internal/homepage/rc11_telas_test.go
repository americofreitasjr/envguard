package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/webui"
)

// Achados das telas da v0.5.0-rc.11 (manual): textos e visual.

// Achado 3: the result of an action shown once is not lost when the page
// reloads by itself (Enviando…): it stays until a page that does not reload
// shows it.
func TestResultSurvivesPageThatReloads(t *testing.T) {
	s, _, _ := setup(t)
	sending := true
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Remote: "git@github.com:ana/cofre.git", Readable: 1, Sending: sending}
	}
	u, stop := serve(t, s)
	defer stop()
	msg := "Seus segredos voltaram: este computador abre o cofre. Agora tire o acesso do computador perdido."
	s.Later(msg, nil)
	for i := 0; i < 2; i++ {
		if body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); !strings.Contains(body, msg) || !strings.Contains(body, `data-eg="acompanhar"`) {
			t.Fatalf("visita %d durante o envio: sem o resultado", i)
		}
	}
	sending = false
	if body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); !strings.Contains(body, msg) {
		t.Fatal("depois do envio: sem o resultado")
	}
	if body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); strings.Contains(body, msg) {
		t.Fatal("o resultado apareceu de novo numa página que não recarrega")
	}
}

// Achado 5: inside the home, the messages of the terminal say "em Cofre",
// never "no EnvGuard: Cofre".
func TestMessagesSayWhereInTheHome(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()
	s.Later("loja-api · .env.enc no cofre. O cofre ainda não tem cópia fora deste computador. Conecte um repositório privado no EnvGuard: Cofre.", nil)
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if strings.Contains(body, "na home:") || !strings.Contains(body, "Conecte um repositório privado em Cofre.") || !strings.Contains(body, "loja-api · .env.enc") {
		t.Fatalf("mensagem no EnvGuard: %s", body)
	}
}

// Achado 5: Início says "1 evento", not "1 eventos".
func TestAuditCountSingular(t *testing.T) {
	s, _, _ := setup(t)
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	_ = audit.Open(path).Append("init", "", map[string]any{"file": "/x/.env.enc"})
	s.AuditPath = path
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(body, "Cadeia íntegra: 1 evento.") || strings.Contains(body, "1 eventos") {
		t.Fatal("contagem da auditoria no singular")
	}
}

// Achado 5: Excluir… of a file in A organizar does not speak of a project.
func TestDeleteOrganizeFileText(t *testing.T) {
	s, dir, _ := setup(t)
	f := filepath.Join(dir, "cofre", "a-organizar", "dev.env.enc")
	s.Organize = func() []OrganizeFile {
		return []OrganizeFile{{Rel: "a-organizar/dev.env.enc", File: f, Name: "dev.env.enc"}}
	}
	s.OrganizeLink = func(string, string, string, string, FilePlace, bool) (string, error) { return "", nil }
	s.Delete = func(*Window, []string) (string, error) { return "", nil }
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos?excluir="+url.QueryEscape(f), http.StatusOK)
	if !strings.Contains(body, `id="excluir-um"`) || !strings.Contains(body, "Os outros arquivos sem projeto ficam.") || strings.Contains(body, "Os outros ambientes do projeto ficam.") {
		t.Fatal("modal Excluir de A organizar fala de projeto")
	}
}

// Achado 5: no text ends with an ellipsis followed by a period ("Exportar….").
func TestNoEllipsisAndPeriod(t *testing.T) {
	forgotten, err := os.ReadFile("forgotten.go")
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{"homepage.html": pageHTML, "setup.html": setupHTML(t), "forgotten.go": string(forgotten)} {
		if strings.Contains(src, "….") {
			t.Errorf("%s tem \"….\"", name)
		}
	}
}

// Achado 6: in A organizar, Exportar… and Excluir… use the classes of the
// single look (never the browser's blue link); so does "Ir para a home" at
// the end of the setup.
func TestLinksUseProductClasses(t *testing.T) {
	org := regexp.MustCompile(`(?s)\{\{define "arquivos-lista"\}\}.*?\{\{/\*`).FindString(pageHTML)
	if org == "" {
		t.Fatal("ações de A organizar não encontradas")
	}
	if strings.Contains(regexp.MustCompile(`(?s)<div class="menu">.*?</div>`).ReplaceAllString(strings.ReplaceAll(org, `<a href="{{.URL}}">{{.Project}}</a>`, ""), ""), `<a href=`) {
		t.Errorf("link sem classe em A organizar: %s", org)
	}
	if !strings.Contains(setupHTML(t), `<a class="btn" href="{{.Base}}/seguir">Ir para o EnvGuard</a>`) {
		t.Error("Ir para o EnvGuard sem a classe do botão")
	}
}

// Achado 6: the box of a modal without fields takes the focus without the
// browser's black outline; the Procurar bar fits 1280 px (flexible fields).
func TestModalBoxFocusAndSearchBar(t *testing.T) {
	if !strings.Contains(string(webui.Style()), ".modal .box:focus { outline:none; }") {
		t.Error("a caixa do modal mostra o contorno de foco do navegador")
	}
	if strings.Contains(pageHTML, ".bar input[name=q] { width:320px; }") || !strings.Contains(pageHTML, ".bar input[name=q] { flex:1 1 260px;") {
		t.Error("a busca de Projetos tem largura fixa: Procurar quebra a linha em 1280 px")
	}
}

// Achado 6: "Repositório privado criado no GitHub" shows once, in the modal.
func TestCreatedRepoNoticeOnce(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Readable: 1}
	}
	s.GhReady = func() bool { return true }
	s.GhCreate = func(name string) (string, error) { return "git@github.com:ana/" + name + ".git", nil }
	s.VaultTest = func(string) error { return nil }
	s.VaultConnect = func(*Window, string) (string, error) { return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	for _, page := range []string{"/cofre", "/configuracao"} {
		body, _ := do(t, http.MethodGet, u+page, http.StatusOK)
		csrf := csrfRe.FindStringSubmatch(body)[1]
		code, b := postValues(t, u+page+"/criar-repositorio", url.Values{"csrf": {csrf}, "nome": {"meu-cofre"}})
		if code != http.StatusOK || strings.Count(b, "Repositório privado criado no GitHub") != 1 {
			t.Errorf("%s: o aviso aparece %d vez(es)", page, strings.Count(b, "Repositório privado criado no GitHub"))
		}
	}
}

func setupHTML(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "setup", "setup.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
