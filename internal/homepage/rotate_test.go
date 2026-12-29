package homepage

import (
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

// T341 (doc 06 §57), in the window: the entry in Mais ações, the projects all
// marked, Continuar and Descartar with one open, and what is left at the end.
// With EG_TELAS, writes the screens for the manual.
func TestT341RotateInWindow(t *testing.T) {
	s, dir, _ := setup(t)
	loja := filepath.Join(dir, "api-pagamentos", ".env.enc")
	id, _ := age.GenerateX25519Identity()
	for _, f := range [][3]string{{"comuns", ".env.enc", "dev"}, {"comuns", ".env.prd.enc", "prd"}, {"loja-api", ".env.enc", "dev"}, {"loja-api", ".env.hml.enc", "hml"}, {"loja-api", ".env.prd.enc", "prd"}, {"painel-web", ".env.enc", "dev"}} {
		writeTagged(t, filepath.Join(dir, "src", f[0], f[1]), id, f[2], "SENHA="+canary+"\n")
	}
	s.Scan = []string{filepath.Join(dir, "src")}
	v := RotationView{}
	var got []string
	calls := 0
	s.Rotation = func() RotationView { return v }
	s.Rotate = func(_ *Window, f []string) (string, error) { calls++; got = f; return "Roteiro guardado.", nil }
	dropped := false
	s.RotateDrop = func() (string, error) { dropped = true; v = RotationView{}; return "Roteiro descartado.", nil }
	s.SSH = nil
	s.Timeout = 30 * time.Minute
	u, stop := serve(t, s)
	defer stop()
	see := func(name, path string, want ...string) string {
		t.Helper()
		b, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		for _, w := range want {
			if !strings.Contains(b, w) {
				t.Errorf("%s: falta %q", name, w)
			}
		}
		if strings.Contains(b, canary) {
			t.Errorf("%s mostra um valor", name)
		}
		tela(t, name, strings.ReplaceAll(b, dir, "/home/ana"))
		return b
	}
	see("x", "/projetos?aba=arquivos", `/trocar">Trocar todas as chaves</a>`)
	b := see("57-comecar", "/trocar", "Seu computador foi invadido?", "loja-api</b> <span class=\"est\">· dev, hml e prd", "comuns", `value="`+loja+`" checked`, "Começar")
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(b)[1]
	send := func(path string, f url.Values, want int) {
		t.Helper()
		f.Set("csrf", csrf)
		r, err := noRedirect.PostForm(u+path, f)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("%s: %d", path, r.StatusCode)
		}
	}
	send("/trocar/abrir", url.Values{"p": {loja}}, http.StatusSeeOther)
	if calls != 1 || len(got) != 1 || got[0] != loja {
		t.Fatalf("%d %v", calls, got)
	}
	send("/trocar/abrir", url.Values{}, http.StatusBadRequest)
	send("/trocar/abrir", url.Values{"p": {"/etc/passwd"}}, http.StatusBadRequest)
	if calls != 1 {
		t.Fatal("aceitou sem projeto ou com um arquivo qualquer")
	}
	v = RotationView{Open: true, Total: 9, Done: 4}
	if b := see("57-continuar", "/trocar", "4 de 9 chaves conferidas", "Continuar", `id="descartar"`); strings.Contains(b, "Começar") {
		t.Error("oferece começar com um aberto")
	}
	send("/trocar/abrir", url.Values{"continuar": {"1"}}, http.StatusSeeOther)
	if calls != 2 || len(got) != 0 {
		t.Fatalf("continuar: %d %v", calls, got)
	}
	v.Broken = true
	if b := see("x", "/trocar", "O roteiro guardado não abre"); strings.Contains(b, `name="continuar"`) {
		t.Error("oferece continuar um que não abre")
	}
	send("/trocar/descartar", url.Values{}, http.StatusSeeOther)
	if !dropped {
		t.Error("não descartou")
	}
	v = RotationView{Ended: "28/12/2026", Result: "4 chaves trocadas e 2 mantidas."}
	see("57-fim", "/trocar", "Roteiro concluído em 28/12/2026", "Tire o acesso do computador invadido", "/configuracao#nova-recuperacao", "Começar")
}
