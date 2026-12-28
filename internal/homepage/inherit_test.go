package homepage

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

// T324 (doc 06 §54): Herdar variáveis de… in Mais ações, one line per project
// with the common environments, the choice as it was sent, the count with the
// inherited variables, and who inherits in the warnings before deleting. With
// EG_TELAS, writes the screens, for the manual.
func TestT324InheritScreens(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	s, dir, _ := setup(t)
	id, _ := age.GenerateX25519Identity()
	vaultDir := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vaultDir).Run()
	enc := func(entry, name, tag, plain string) string {
		p := filepath.Join(vaultDir, filepath.FromSlash(entry), name)
		writeTagged(t, p, id, tag, plain)
		return p
	}
	v := "=" + canary + "\n"
	lojaDev := enc("github.com/ana/loja-api", ".env.enc", "dev", "DATABASE_URL"+v+"JWT_SECRET"+v+"STRIPE_KEY"+v)
	lojaPrd := enc("github.com/ana/loja-api", ".env.prd.enc", "prd", "DATABASE_URL"+v+"JWT_SECRET"+v)
	comDev := enc("local/comuns", ".env.enc", "dev", "REDIS_URL"+v+"SMTP_HOST"+v)
	s.Scan = []string{vaultDir}
	s.VaultMap = func([]string) (string, map[string][]string) {
		return vaultDir, map[string][]string{"github.com/ana/loja-api": {filepath.Join(dir, "src", "loja-api")}}
	}
	const loja, comuns = "1111111111111111", "2222222222222222"
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: loja, Name: "loja-api", Entry: "github.com/ana/loja-api", Inherits: true, Default: ".env.enc", Machines: 1, Here: true, Folders: []RegFolder{{Machine: "NOTE-ANA", Path: filepath.Join(dir, "src", "loja-api"), Mine: true}}},
			{ID: comuns, Name: "comuns", Entry: "local/comuns"},
		}}
	}
	env := func(on ...bool) (out []InheritEnv) {
		for i, n := range []string{"dev", "hml", "prd"} {
			if i < len(on) {
				out = append(out, InheritEnv{n, on[i]})
			}
		}
		return out
	}
	s.InheritView = func(id string) InheritView {
		if id == comuns {
			return InheritView{Heirs: []string{"loja-api", "painel-web"}}
		}
		return InheritView{Options: []InheritOption{
			{ID: "5555555555555555", Name: "blog", Envs: env(true)},
			{ID: comuns, Name: "comuns", On: true, Envs: env(true, true, true)},
			{ID: "3333333333333333", Name: "fila", Envs: env(true, true)},
			{ID: "4444444444444444", Name: "relatorios"},
		}}
	}
	var gotID string
	var got map[string][]string
	s.SetInherit = func(id string, c map[string][]string) (string, error) {
		gotID, got = id, c
		if _, bad := c["3333333333333333"]; bad {
			return "", errors.New("recusado no teste")
		}
		return "loja-api agora herda de comuns (dev e prd).", nil
	}
	s.Inherited = func(f string) ([]InheritedVar, string) {
		if f == lojaPrd {
			return nil, "O ambiente loja-api · prd herda variáveis de comuns · prd, que não existe mais."
		}
		return []InheritedVar{{"REDIS_URL", "comuns · dev"}, {"SMTP_HOST", "comuns · dev"}}, ""
	}
	s.Heirs = func(f string) []string {
		if f == comDev {
			return []string{"loja-api · dev", "painel-web · dev"}
		}
		return nil
	}
	s.EntryHeirs = func(string) []string { return []string{"loja-api"} }
	none := func(*Window, []string) (string, error) { return "", nil }
	s.Export, s.Delete = none, none
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	s.SetDefault = func(string, string) (string, error) { return "", nil }
	s.RenameProject = func(string, string) (string, error) { return "", nil }
	s.VaultRemove = func(*Window, string) (string, error) { return "", nil }
	st := s.Status
	s.Status = func() Status { x := st(); x.VaultExists = true; return x }
	s.Timeout = 30 * time.Minute
	u, stop := serve(t, s)
	defer stop()
	see := func(name, path string) string {
		body, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if strings.Contains(body, canary) || strings.Contains(body, "envguard:v1:") {
			t.Fatalf("%s mostra valor ou cifra", name)
		}
		tela(t, name, strings.ReplaceAll(strings.ReplaceAll(body, url.QueryEscape(dir), "%2Fhome%2Fana"), dir, "/home/ana"))
		return body
	}
	need := func(body string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("falta %q", w)
			}
		}
	}
	p := "/projetos?projeto=" + loja
	page := see("20-projeto-herda", p)
	need(page, "Herdar variáveis de…</a>", `title="Herdada de comuns · dev">REDIS_URL</span>`, "5 variáveis", "As variáveis herdadas não abrem", "comuns · prd, que não existe mais")

	modal := see("21-herdar", p+"&herdar="+loja)
	need(modal, "Cada ambiente de <b>loja-api</b> herda do ambiente de mesmo nome.", `data-eg="buscar-projeto"`,
		`name="origem" value="`+comuns+`" checked`, `name="amb" value="`+comuns+` hml" checked`, "nenhum ambiente com o mesmo nome")
	if strings.Contains(modal, `value="3333333333333333" checked>fila`) {
		t.Error("fila veio marcada")
	}
	need(see("22-origem-nao-herda", "/projetos?projeto="+comuns+"&herdar="+comuns), "<b>loja-api e painel-web</b> herdam de comuns", "não pode herdar")
	need(see("23-excluir-origem", "/projetos?projeto="+comuns+"&excluir="+url.QueryEscape(comDev)),
		"<b>loja-api · dev e painel-web · dev</b> herdam daqui. Sem este arquivo, os comandos deles param até você tirar a herança.")
	need(see("24-remover-origem", "/projetos?projeto="+comuns+"&remover=local%2Fcomuns"), "<b>loja-api</b> herda daqui. Sem este projeto, os comandos dele param")
	if strings.Contains(see("x", p+"&excluir="+url.QueryEscape(lojaDev)), "Sem este arquivo, os comandos") {
		t.Error("avisa sem ninguém herdar")
	}

	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(modal)[1]
	send := func(want int, f url.Values) string {
		f.Set("projeto", loja)
		resp, err := noRedirect.PostForm(u+"/projeto/herdar?projeto="+loja, f)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("POST = %d, quero %d", resp.StatusCode, want)
		}
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	send(http.StatusForbidden, url.Values{"csrf": {"x"}, "origem": {comuns}})
	if gotID != "" {
		t.Fatal("gravou sem o csrf")
	}
	// An environment of a project that is not marked does not count.
	send(http.StatusSeeOther, url.Values{"csrf": {csrf}, "origem": {comuns}, "amb": {comuns + " dev", comuns + " prd", "5555555555555555 dev"}})
	if gotID != loja || len(got) != 1 || strings.Join(got[comuns], ",") != "dev,prd" {
		t.Fatalf("escolha: %s %v", gotID, got)
	}
	// Refused: the modal opens again with what was sent.
	again := send(http.StatusBadRequest, url.Values{"csrf": {csrf}, "origem": {"3333333333333333"}, "amb": {"3333333333333333 hml"}})
	need(again, `id="herdar"`, `value="3333333333333333" checked`, `value="3333333333333333 hml" checked`)
	if strings.Contains(again, `value="3333333333333333 dev" checked`) || strings.Contains(again, `value="`+comuns+`" checked`) {
		t.Error("o modal não guardou o que foi enviado")
	}
}
