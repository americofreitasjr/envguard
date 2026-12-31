package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// Doc 06 §32 (Cofre e repositório, issue #23).

// What was only on the Cofre goes to the project's card in Projetos:
// Mover para o cofre on a file kept in its project's folder, Remover do
// cofre on a project of the vault (doc 06 §32.1). T183.
func TestProjectsHasVaultActions(t *testing.T) {
	s, dir, _ := setup(t)
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	s.Vault = func([]string, []projects.Project) VaultView { return VaultView{Exists: true} }
	var moved []string
	s.VaultMove = func(f string) (string, error) { moved = append(moved, f); return "Levado para o cofre.", nil }
	s.VaultRemove = func(*Window, string) (string, error) { return "", nil }
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja", Here: true}}}
	}
	u, stop := serve(t, s)
	defer stop()
	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	page := openProject(t, u, list, "api-pagamentos") + openProject(t, u, list, "Loja")
	for _, want := range []string{
		`formaction="` + pathOf(u) + `/cofre/mover?projeto=` + url.QueryEscape(filepath.Dir(enc)) + `" name="arquivo" value="` + enc + `"`,
		`href="` + pathOf(u) + `/projetos?projeto=aaaa1111aaaa1111&amp;remover=github.com%2Fana%2Floja#remover-cofre"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("Projetos sem %q", want)
		}
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if code, _ := postValues(t, u+"/cofre/mover", url.Values{"csrf": {csrf}, "arquivo": {enc}}); code != http.StatusOK || len(moved) != 1 {
		t.Fatalf("Mover para o cofre: %d %v", code, moved)
	}
	// Without the vault, neither shows.
	s.Status = base
	page = openProject(t, u, list, "api-pagamentos") + openProject(t, u, list, "Loja")
	if strings.Contains(page, "Mover para o cofre") || strings.Contains(page, "Excluir o projeto do cofre") {
		t.Error("sem cofre, Projetos oferece Mover ou Remover")
	}
}

// The ✕ of a folder searched takes it out of the list and of the cache of
// the search, with the CSRF token and no approval; nothing is written to
// disk (doc 06 §32.3). T185.
func TestProjectsForgetSearchedFolder(t *testing.T) {
	s, dir, _ := setup(t)
	withProtect(s)
	var forgot []string
	s.ForgetSearch = func(d string) { forgot = append(forgot, d) }
	u, stop := serve(t, s)
	defer stop()
	varrer := filepath.Join(dir, "varrer")
	page, _ := do(t, http.MethodGet, u+"/projetos?pasta="+url.QueryEscape(varrer), http.StatusOK)
	if !strings.Contains(page, "Pastas procuradas") || !strings.Contains(page, `name="pasta" value="`+varrer+`"`) || !strings.Contains(page, "worker") {
		t.Fatal("a pasta procurada não ficou junto da busca")
	}
	// Other pages keep searching it while the home is open.
	if page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); !strings.Contains(page, "worker") {
		t.Fatal("a pasta procurada saiu da busca ao recarregar")
	}
	before := listFiles(t, dir)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if code, _ := postValues(t, u+"/projetos/esquecer", url.Values{"pasta": {varrer}}); code != http.StatusForbidden {
		t.Fatalf("esquecer sem o token: %d", code)
	}
	if code, _ := postValues(t, u+"/projetos/esquecer", url.Values{"csrf": {csrf}, "pasta": {filepath.Join(dir, "outra")}}); code != http.StatusBadRequest {
		t.Fatalf("esquecer uma pasta fora da lista: %d", code)
	}
	b := postFollow(t, u+"/projetos/esquecer", url.Values{"csrf": {csrf}, "pasta": {varrer}})
	if !strings.Contains(b, "saiu das pastas procuradas") {
		t.Fatal("sem aviso depois do ✕")
	}
	if strings.Contains(b, "Pastas procuradas") || strings.Contains(b, "worker") {
		t.Fatal("a pasta continua na lista depois do ✕")
	}
	if len(forgot) != 1 || forgot[0] != varrer {
		t.Fatalf("cache esquecido: %v", forgot)
	}
	if after := listFiles(t, dir); after != before {
		t.Fatalf("o ✕ gravou no disco:\nantes %s\ndepois %s", before, after)
	}
}

func pathOf(u string) string {
	p, _ := url.Parse(u)
	return p.Path
}

// listFiles lists every file under dir with its size, to tell a write.
func listFiles(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			b.WriteString(p)
			b.WriteString(" ")
			b.WriteString(info.ModTime().String())
			b.WriteString("\n")
		}
		return nil
	})
	return b.String()
}

// The Cofre has the address and Trocar (doc 06 §71); a refusal shows in the modal, before any approval (doc 06
// §32.4). T186.
func TestCofreChangeRepository(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	s.Status = func() Status {
		st := base()
		st.VaultExists = true
		st.VaultRemote = "git@github.com:ana/envguard-cofre.git"
		return st
	}
	vault := VaultView{Exists: true, Remote: "git@github.com:ana/envguard-cofre.git", Readable: 1}
	s.Vault = func([]string, []projects.Project) VaultView { return vault }
	connected := 0
	s.VaultTest = func(u string) error {
		if strings.Contains(u, "loja") {
			return errors.New("esse é o repositório do projeto loja. Use um repositório só para o cofre")
		}
		return nil
	}
	s.VaultConnect = func(*Window, string) (string, error) { connected++; return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	for _, want := range []string{"git@github.com:ana/envguard-cofre.git", ">Trocar</a>", "Trocar o repositório do cofre", `id="conectar"`, "O repositório antigo continua com as versões cifradas que já recebeu.", pathOf(u) + "/cofre/remote"} {
		if !strings.Contains(page, want) {
			t.Errorf("Cofre sem %q", want)
		}
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	code, b := postValues(t, u+"/cofre/remote", url.Values{"csrf": {csrf}, "url": {"git@github.com:ana/loja.git"}})
	if code != http.StatusBadRequest || !strings.Contains(b, "repositório do projeto loja") || !strings.Contains(b, `class="modal open" id="conectar"`) || !strings.Contains(b, `value="git@github.com:ana/loja.git"`) {
		t.Fatalf("recusa: %d", code)
	}
	if connected != 0 {
		t.Fatal("pediu aprovação para o endereço recusado")
	}
	// Without a remote: Conectar.
	vault.Remote = ""
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	if page, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); !strings.Contains(page, ">Conectar</a>") || strings.Contains(page, "repositório antigo") {
		t.Error("Cofre sem Conectar")
	}
}

// The connect modal offers "Criar repositório privado no GitHub" only with gh
// ready; creating fills the address field and opens the modal again, without
// connecting: Testar e conectar still asks for the approval (doc 06 §32.5,
// R37). T187.
func TestConnectModalCreatesWithGh(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	s.Vault = func([]string, []projects.Project) VaultView { return VaultView{Exists: true, Readable: 1} }
	ready := false
	var names []string
	s.GhReady = func() bool { return ready }
	s.GhCreate = func(name string) (string, error) {
		names = append(names, name)
		if name == "ja-existe" {
			return "", errors.New("já existe um repositório com esse nome na sua conta; escolha outro nome")
		}
		return "git@github.com:ana/" + name + ".git", nil
	}
	s.VaultTest = func(string) error { return nil }
	connected := 0
	s.VaultConnect = func(*Window, string) (string, error) { connected++; return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if strings.Contains(page, "Criar repositório privado no GitHub") {
		t.Fatal("sem gh, o botão aparece")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if code, _ := postValues(t, u+"/cofre/criar-repositorio", url.Values{"csrf": {csrf}, "nome": {"x"}}); code != http.StatusNotFound || len(names) != 0 {
		t.Fatalf("sem gh, criar respondeu %d", code)
	}
	ready = true
	page, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if !strings.Contains(page, "Criar repositório privado no GitHub") || !strings.Contains(page, `value="envguard-cofre"`) {
		t.Fatal("com gh, o botão não aparece com o nome padrão")
	}
	if code, _ := postValues(t, u+"/cofre/criar-repositorio", url.Values{"nome": {"x"}}); code != http.StatusForbidden {
		t.Fatalf("criar sem o token: %d", code)
	}
	code, b := postValues(t, u+"/cofre/criar-repositorio", url.Values{"csrf": {csrf}, "nome": {"meu-cofre"}})
	if code != http.StatusOK || !strings.Contains(b, `class="modal open" id="conectar"`) || !strings.Contains(b, `name="url" value="git@github.com:ana/meu-cofre.git"`) || !strings.Contains(b, "Testar e conectar") {
		t.Fatalf("criar: %d", code)
	}
	if connected != 0 {
		t.Fatal("criar conectou sem aprovação")
	}
	code, b = postValues(t, u+"/cofre/criar-repositorio", url.Values{"csrf": {csrf}, "nome": {"ja-existe"}})
	if code != http.StatusBadRequest || !strings.Contains(b, "já existe um repositório com esse nome na sua conta") || !strings.Contains(b, `value="ja-existe"`) {
		t.Fatalf("erro do gh: %d", code)
	}
}
