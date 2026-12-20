package homepage

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// Avisos (doc 06 §19.4, T83): on/off without approval, the test notice, and
// "Ligar avisos do Windows" only when the view offers it.
func TestHomeNotices(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	view := NoticesView{On: true, Where: "WSL", Registered: true}
	tests, registers := 0, 0
	s.Notices = func() NoticesView { mu.Lock(); defer mu.Unlock(); return view }
	s.NoticesSet = func(on bool) error { mu.Lock(); view.On = on; mu.Unlock(); return nil }
	s.NoticesTest = func() error { mu.Lock(); tests++; mu.Unlock(); return errors.New("o modo Não perturbar segura") }
	s.NoticesRegister = func() error { mu.Lock(); registers++; mu.Unlock(); return nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, `id="avisos"`) || !strings.Contains(body, "Mostrar um aviso") || strings.Contains(body, "Ligar avisos do Windows") {
		t.Fatal("seção Avisos inesperada com o Windows instalado")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("POST %s = %d, esperado %d", path, resp.StatusCode, want)
		}
		return string(b)
	}
	post("/avisos/ligar", url.Values{"ligar": {"0"}}, http.StatusForbidden)
	if b := post("/avisos/ligar", url.Values{"csrf": {csrf}, "ligar": {"0"}}, http.StatusOK); !strings.Contains(b, "Avisos de aprovação desligados") {
		t.Error("mensagem de desligar")
	}
	mu.Lock()
	if view.On {
		t.Error("não desligou")
	}
	mu.Unlock()
	if b := post("/avisos/testar", url.Values{"csrf": {csrf}}, http.StatusBadRequest); !strings.Contains(b, "Não perturbar") {
		t.Error("o erro do aviso de teste não apareceu")
	}
	post("/avisos/windows", url.Values{"csrf": {csrf}}, http.StatusNotFound)

	mu.Lock()
	view = NoticesView{On: true, Where: "WSL", CanRegisterWSL: true}
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, "Ligar avisos do Windows") {
		t.Fatal("botão do WSL ausente")
	}
	post("/avisos/windows", url.Values{"csrf": {csrf}}, http.StatusOK)
	mu.Lock()
	defer mu.Unlock()
	if tests != 1 || registers != 1 {
		t.Errorf("tests=%d registers=%d", tests, registers)
	}
}

// T174 (doc 06 §30.12): no WSL antigo, Avisos diz como abrir sem terminal; no
// novo, não.
func TestT174OldWSLNotice(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	view := NoticesView{On: true, Where: "WSL", CanRegisterWSL: true, FromWSL: true, Registered: true, OldWSL: true}
	s.Notices = func() NoticesView { mu.Lock(); defer mu.Unlock(); return view }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, "Este WSL é a versão antiga, que vem com o Windows") || !strings.Contains(body, "<code>wsl --update</code>") {
		t.Fatal("aviso do WSL antigo ausente")
	}
	mu.Lock()
	view.OldWSL = false
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if strings.Contains(body, "versão antiga") {
		t.Fatal("aviso do WSL antigo com wslg.exe")
	}
}
