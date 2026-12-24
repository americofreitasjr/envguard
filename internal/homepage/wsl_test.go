package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The question of Início and the section of Configuração (doc 06 §44), in
// each state; T264: without a distribution, none of them shows.
func TestWSLPages(t *testing.T) {
	s, _, _ := setup(t)
	var view WSLView
	var called []string
	s.WSL = func() WSLView { return view }
	s.WSLUse = func(_ *Window, d string) (string, error) { called = append(called, "usar "+d); return "Pronto.", nil }
	s.WSLRetry = func() (string, error) { called = append(called, "tentar"); return "Em dia.", nil }
	s.WSLHintOff = func() error { called = append(called, "agora não"); return nil }
	u, stop := serve(t, s)
	defer stop()
	get := func(name, path string) string {
		t.Helper()
		body, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(body), 0o644)
		}
		return body
	}
	if b := get("sem", "") + get("sem", "/configuracao"); strings.Contains(b, "WSL</h2>") || strings.Contains(b, "Usar também no WSL?") {
		t.Fatal("sem distribuição, o WSL aparece")
	}
	view = WSLView{Ask: true, Distros: []WSLDistro{{Name: "Ubuntu"}}}
	ini := get("wsl-inicio", "")
	for _, w := range []string{"Usar também no WSL?", "Usar no Ubuntu", "Agora não"} {
		if !strings.Contains(ini, w) {
			t.Errorf("Início sem %q", w)
		}
	}
	for name, c := range map[string]struct {
		v    WSLView
		want string
		not  string
	}{
		"wsl-config":    {view, "Usar aqui", "em uso"},
		"wsl-em-uso":    {WSLView{Distros: []WSLDistro{{Name: "Ubuntu", On: true}}}, "em uso", "Tentar de novo"},
		"wsl-pendente":  {WSLView{Distros: []WSLDistro{{Name: "Ubuntu", On: true, Pending: true, Error: "O Ubuntu não respondeu."}}}, "Tentar de novo", "em uso"},
		"wsl-acesso":    {WSLView{Distros: []WSLDistro{{Name: "Ubuntu", On: true, NoAccess: true}}}, "Dar acesso", "em uso"},
		"wsl-bloqueado": {WSLView{Blocked: "Antes, pareie o celular.", Distros: []WSLDistro{{Name: "Ubuntu"}}}, "Antes, pareie o celular.", "Usar aqui"},
	} {
		view = c.v
		sec := get(name, "/configuracao")
		if i := strings.Index(sec, `<section id="wsl">`); i < 0 {
			t.Errorf("%s: sem a seção", name)
			continue
		} else {
			sec = sec[i:]
			sec = sec[:strings.Index(sec, "</section>")]
		}
		if !strings.Contains(sec, c.want) || strings.Contains(sec, c.not) {
			t.Errorf("%s: %s", name, sec)
		}
	}
	csrf := csrfRe.FindStringSubmatch(ini)[1]
	for _, p := range []string{"/wsl/usar", "/wsl/tentar", "/wsl/agora-nao"} {
		resp, err := http.PostForm(u+p, url.Values{"csrf": {csrf}, "distro": {"Ubuntu"}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if got := strings.Join(called, ","); got != "usar Ubuntu,tentar,agora não" {
		t.Fatalf("ações: %s", got)
	}
}
