package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// T181 (doc 06 §31.6): the Último uso column says "aberto" for an edit
// approved and closed without saving, "editado" for a save; audits before it
// keep "editor".
func TestLastUseLabels(t *testing.T) {
	for op, want := range map[string]string{"edit-open": "aberto", "edited": "editado", "edit": "editor", "run": "run"} {
		if got := lastOpLabel(op); got != want {
			t.Errorf("%s: %q, quero %q", op, got, want)
		}
	}
}

func regApp(cloneA string) func() RegView {
	return func() RegView {
		return RegView{Projects: []RegProject{{
			ID: "0123456789abcdef", Name: "Aplicativo", Entry: "github.com/acme/app", Machines: 1, Here: true,
			Folders: []RegFolder{{Machine: "DEV", Path: cloneA, Mine: true}},
		}}}
	}
}

// T176 (doc 06 §31.1, decision 69): without a search the cards come closed
// (unless there is one project only); the search finds the name given in
// Renomear and opens the cards that match; the search field is bound to the
// script that filters while typing, which compares only names on the page.
func TestSearchAndClosedCards(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	s.Registry = regApp(cloneA)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Count(page, `<details class="grp" open`) != 0 || strings.Count(page, `<details class="grp"`) < 2 {
		t.Error("sem busca, os cartões deveriam vir recolhidos")
	}
	if !strings.Contains(page, `name="q" value="" placeholder="Buscar projeto, arquivo ou variável" data-eg="buscar"`) {
		t.Error("o campo de busca não está ligado ao filtro ao digitar")
	}
	for _, m := range regexp.MustCompile(`data-busca="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], canary) || strings.Contains(m[1], "envguard:v1:") {
			t.Fatal("o filtro recebeu um valor")
		}
	}
	// The registry name: "Aplicativo" is in no path nor file name.
	page, _ = do(t, http.MethodGet, u+"/projetos?q=aplicativo", http.StatusOK)
	at := strings.Index(page, `<span class="name">Aplicativo</span>`)
	if at < 0 || !open2(page, at) || !strings.Contains(page, ">dev.env.enc<") {
		t.Error("a busca pelo nome do registro não achou o projeto aberto")
	}
	if strings.Contains(page, ">prd.env.enc<") {
		t.Error("a busca pelo nome trouxe arquivos de outro projeto")
	}
}

// T176: a single project comes open.
func TestSingleProjectOpen(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Count(page, `<details class="grp"`) != 1 || strings.Count(page, `<details class="grp" open`) != 1 {
		t.Error("com um projeto só, o cartão deveria vir aberto")
	}
}

// T182 (doc 06 §31.7): a .env or .env.local left in the registered folder
// of this computer lights the Início and the "Com aviso" filter; models do
// not count, nor links; the content is not read (an unreadable file counts).
func TestForgottenEnvInProjectFolder(t *testing.T) {
	s, _, _, cloneA, _, _, _ := groupServer(t)
	s.Registry = regApp(cloneA)
	u, stop := serve(t, s)
	defer stop()
	home, _ := do(t, http.MethodGet, u, http.StatusOK)
	if strings.Contains(home, ".env sem proteção") {
		t.Fatal("aviso sem arquivo esquecido")
	}
	local := filepath.Join(cloneA, ".env.local")
	if err := os.WriteFile(local, []byte("K=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		_ = os.Chmod(local, 0) // never read: only its name counts
		defer os.Chmod(local, 0o600)
	}
	_ = os.WriteFile(filepath.Join(cloneA, ".env.example"), []byte("K=exemplo\n"), 0o600)
	_ = os.Symlink(filepath.Join(cloneA, "fora"), filepath.Join(cloneA, ".env.prod"))
	_ = os.MkdirAll(filepath.Join(cloneA, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(cloneA, "sub", ".env"), []byte("K=1\n"), 0o600)

	home, _ = do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(home, "<b>.env sem proteção em Aplicativo</b>") || !strings.Contains(home, "Um agente de IA consegue ler esse arquivo (.env.local).") {
		t.Errorf("Início sem o aviso do .env esquecido: %s", between(home, ".env sem", "</div>"))
	}
	if !strings.Contains(home, "Use Adicionar arquivo… e escolha .env.local.") {
		t.Error("sem a dica de Adicionar arquivo…")
	}
	if !strings.Contains(home, `enviar_para=0123456789abcdef#enviar">Adicionar arquivo…`) {
		t.Error("o aviso não leva a Adicionar arquivo…")
	}
	for _, bad := range []string{".env.example", ".env.prod", "sub/.env"} {
		if strings.Contains(between(home, ".env sem proteção", "</div>"), bad) {
			t.Errorf("%s contou", bad)
		}
	}
	page, _ := do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	if !strings.Contains(page, `<span class="name">Aplicativo</span>`) || !strings.Contains(page, "<b>.env sem proteção nesta pasta</b>") {
		t.Error("Com aviso não mostra o projeto com .env esquecido")
	}
	if strings.Contains(page, `Com aviso · 0`) {
		t.Error("a contagem de Com aviso não inclui o .env esquecido")
	}
	// A .env: Proteger, on that folder.
	if err := os.WriteFile(filepath.Join(cloneA, ".env"), []byte("K=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, _ = do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(home, "proteger="+url.QueryEscape(cloneA)+`#proteger">Proteger`) {
		t.Errorf("com .env, o aviso deveria levar a Proteger: %s", between(home, ".env sem", "</a>"))
	}
}

func between(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i:], to)
	if j < 0 {
		return s[i:]
	}
	return s[i : i+j+len(to)]
}
