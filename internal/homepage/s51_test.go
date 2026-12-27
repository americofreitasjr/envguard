package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	bannerShown = `<div class="novav" role="status" data-versao-aviso>`
	markShown   = `data-eg="versao-nova" data-url=`
)

func newVersionServer(t *testing.T) (*Server, func(func(*UpdateView))) {
	t.Helper()
	s, _, _ := setup(t)
	var mu sync.Mutex
	view := UpdateView{Current: "0.4.2", Which: "Linux", CheckOnOpen: true, CanInstall: true, Checked: true}
	s.Update = func() UpdateView { mu.Lock(); defer mu.Unlock(); return view }
	return s, func(f func(*UpdateView)) { mu.Lock(); defer mu.Unlock(); f(&view) }
}

func markVisible(body string) bool {
	i := strings.Index(body, markShown)
	if i < 0 {
		return false
	}
	tag, _, _ := strings.Cut(body[i:], ">")
	return !strings.HasSuffix(tag, " hidden")
}

// T304 (doc 06 §51): the notice of a new version on every page of the home;
// Agora não hides it, the mark on the menu stays, and a version above that
// one shows the notice again.
func TestT304NewVersionNotice(t *testing.T) {
	s, set := newVersionServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	if strings.Contains(body, bannerShown) || markVisible(body) {
		t.Fatal("sem versão nova, nada aparece")
	}
	set(func(v *UpdateView) { v.Latest = "0.5.0" })
	for _, p := range []string{"", "/projetos", "/auditoria"} {
		body, _ = do(t, http.MethodGet, u+p, http.StatusOK)
		for _, want := range []string{bannerShown, `Versão <span data-versao>0.5.0</span> disponível`, "Você usa a 0.4.2.", `/configuracao#atualizar"`, "Agora não"} {
			if !strings.Contains(body, want) {
				t.Errorf("%q sem %q", p, want)
			}
		}
		if !markVisible(body) {
			t.Errorf("%q sem a marca no menu", p)
		}
	}
	if d := os.Getenv("EG_TELAS"); d != "" {
		body, _ = do(t, http.MethodGet, u, http.StatusOK)
		_ = os.WriteFile(filepath.Join(d, "51-aviso.html"), []byte(body), 0o600)
	}
	// Configuração already has the button: only the mark.
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if strings.Contains(body, `role="status" data-versao-aviso`) || !markVisible(body) || !strings.Contains(body, "Procurar versão nova") || !strings.Contains(body, "a cada 6 horas") {
		t.Error("Configuração: só a marca, e a opção com o nome novo")
	}
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, "51-config.html"), []byte(body), 0o600)
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	postPK(t, u+"/atualizacao/agora-nao", http.StatusForbidden, url.Values{"pagina": {"/projetos"}})
	postPK(t, u+"/atualizacao/agora-nao", http.StatusOK, url.Values{"csrf": {csrf}, "pagina": {"/projetos"}, "versao": {"0.5.0"}})
	body, _ = do(t, http.MethodGet, u, http.StatusOK)
	if strings.Contains(body, bannerShown) || !markVisible(body) {
		t.Fatal("depois de Agora não, só a marca fica")
	}
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, "51-depois.html"), []byte(body), 0o600)
	}
	set(func(v *UpdateView) { v.Latest = "0.5.1" })
	if body, _ = do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(body, bannerShown) {
		t.Fatal("uma versão ainda mais nova avisa outra vez")
	}
	// Without the signature key, the button only shows how.
	set(func(v *UpdateView) { v.CanInstall = false })
	if body, _ = do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(body, "Ver como") || strings.Contains(body, "#atualizar") {
		t.Fatal("sem poder trocar a si mesmo, o botão leva às instruções")
	}
	// Turned off in Configuração: nothing.
	set(func(v *UpdateView) { v.CheckOnOpen = false })
	if body, _ = do(t, http.MethodGet, u, http.StatusOK); strings.Contains(body, bannerShown) || markVisible(body) {
		t.Fatal("com a busca desligada, nada aparece")
	}
}

// T305 (doc 06 §51): the page already open asks the home itself, without
// reloading: only the version and what to show, never text from outside.
func TestT305NewVersionArrivesLater(t *testing.T) {
	s, set := newVersionServer(t)
	u, stop := serve(t, s)
	defer stop()
	ask := func(want string) {
		t.Helper()
		body, h := do(t, http.MethodGet, u+"/atualizacao/aviso", http.StatusOK)
		if strings.TrimSpace(body) != want || !strings.HasPrefix(h.Get("Content-Type"), "application/json") {
			t.Fatalf("resposta %q (%s), esperada %q", body, h.Get("Content-Type"), want)
		}
	}
	set(func(v *UpdateView) { v.Checked, v.Checking = false, true })
	ask(`{"versao":"","aviso":false}`)
	set(func(v *UpdateView) { v.Checking, v.Checked, v.Error = false, true, "sem conexão" })
	ask(`{"versao":"","aviso":false}`)
	set(func(v *UpdateView) { v.Error, v.Latest = "", "0.5.0" })
	ask(`{"versao":"0.5.0","aviso":true}`)
	// One thing at a time: not over an open operation.
	s.mu.Lock()
	s.cur = &openOp{}
	s.mu.Unlock()
	ask(`{"versao":"0.5.0","aviso":false}`)
	if body, _ := do(t, http.MethodGet, u, http.StatusOK); strings.Contains(body, bannerShown) {
		t.Fatal("o aviso apareceu com uma operação aberta")
	}
	s.mu.Lock()
	s.cur = nil
	s.mu.Unlock()
	ask(`{"versao":"0.5.0","aviso":true}`)
	req, _ := http.NewRequest(http.MethodGet, u+"/atualizacao/aviso", nil)
	req.Host = "exemplo.test"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outro endereço: %d", resp.StatusCode)
	}
	do(t, http.MethodPost, u+"/atualizacao/aviso", http.StatusMethodNotAllowed)
	// The page may ask only its own address.
	if _, h := do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(h.Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Fatal("a página não pode perguntar ao EnvGuard")
	}
}
