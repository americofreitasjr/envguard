package homepage

import (
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// T438 (doc 06 §67): a page reads the projects once, however many times it
// needs them, and the page after an action has what the action changed.
func TestT438PageReadsOnce(t *testing.T) {
	s, reg, _ := attachServer(t)
	var reads atomic.Int32
	s.Registry = func() RegView { reads.Add(1); return *reg }
	s.RenameProject = func(id, name string) (string, error) {
		// A page being drawn, or the action itself, may have read before.
		_ = s.regView()
		ps := append([]RegProject(nil), reg.Projects...)
		for i := range ps {
			if ps[i].ID == id {
				ps[i].Name = name
			}
		}
		reg.Projects = ps
		return "ok", nil
	}
	u, stop := serve(t, s)
	defer stop()
	page := ""
	for _, p := range []string{"", "/projetos", "/projetos?aba=arquivos", "/projetos?projeto=" + reg.Projects[0].ID, "/ssh", "/seguros"} {
		reads.Store(0)
		page, _ = do(t, http.MethodGet, u+p, http.StatusOK)
		if n := reads.Load(); n > 1 {
			t.Errorf("%q leu os projetos %d vezes", p, n)
		}
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	_, after := postForm(t, u+"/projeto/renomear", url.Values{"csrf": {csrf}, "projeto": {reg.Projects[0].ID}, "id": {reg.Projects[0].ID}, "nome": {"Nome Trocado"}})
	if !strings.Contains(after, "Nome Trocado") {
		t.Error("a tela depois da ação ficou com o nome antigo")
	}
	// What a page fills in never reaches the next one.
	end := s.snap.begin()
	defer end()
	s.regView().Projects[0].Name = "outro"
	if s.regView().Projects[0].Name == "outro" {
		t.Error("a lista guardada foi mudada por quem leu")
	}
}
