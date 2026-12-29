package homepage

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// T435 (doc 06 §67): the page of an empty project does not talk about
// approval, and Excluir ends on Projetos with the result.
func TestT435RemoveEmptyProjectPage(t *testing.T) {
	s, _, _ := createServer(t)
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	approved, empty := "", ""
	s.VaultRemove = func(_ *Window, e string) (string, error) { approved = e; return "saiu", nil }
	s.VaultEmpty = func(e string) bool { return e == "local/vazio" }
	s.RemoveEmpty = func(e string) (string, error) { empty = e; return "Vazio saiu da lista de projetos.", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?remover=local/vazio", http.StatusOK)
	i := strings.Index(page, `id="remover-cofre"`)
	if i < 0 {
		t.Fatal("sem o modal")
	}
	modal := page[i : i+strings.Index(page[i:], "</form>")]
	for _, no := range []string{"Pede ", "Baixar uma cópia", "do cofre?"} {
		if strings.Contains(modal, no) {
			t.Errorf("modal do projeto vazio com %q", no)
		}
	}
	if !strings.Contains(modal, "não tem arquivos de variáveis") {
		t.Error("modal não diz que o projeto está vazio")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	post := func(e string) string {
		resp, err := http.PostForm(u+"/cofre/remover", url.Values{"csrf": {csrf}, "entrada": {e}})
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if b := post("local/vazio"); empty != "local/vazio" || approved != "" || !strings.Contains(b, "Vazio saiu da lista de projetos.") {
		t.Fatalf("projeto vazio: %q %q", empty, approved)
	}
	if post("local/cheio"); approved != "local/cheio" {
		t.Fatal("projeto com arquivos sem aprovação")
	}
}
