package homepage

import (
	"net/http"
	"strings"
	"testing"
)

// T417: projects that could not be read are not shown as if there were none.
func TestT417UnreadProjects(t *testing.T) {
	s, _, _ := setup(t)
	s.Registry = func() RegView { return RegView{Unread: "arquivo em uso"} }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, "não crie de novo") || !strings.Contains(page, "arquivo em uso") {
		t.Fatal("a página não avisa que não leu os projetos")
	}
}
