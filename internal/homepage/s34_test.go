package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// T199: with two or more projects with the hook, Remover todos os hooks;
// the result counts them and lists the failures; no approval is asked.
func TestT199RemoveAllHooksPage(t *testing.T) {
	s, _, _ := setup(t)
	projects := []Cleanup{{Dir: "/p/a", Hook: true}, {Dir: "/p/b", Hook: true, Scripts: true}, {Dir: "/p/c", Hook: true}, {Dir: "/p/s", Scripts: true}}
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "Linux", Projects: projects} }
	s.UninstallRun = func(*Window, bool, bool, bool) error {
		t.Error("Remover todos os hooks pediu a desinstalação")
		return nil
	}
	var mu sync.Mutex
	var removed []string
	s.RemoveHook = func(dir string) error {
		mu.Lock()
		defer mu.Unlock()
		if dir == "/p/b" {
			return errors.New("o hook não é do EnvGuard; nada foi mudado")
		}
		removed = append(removed, dir)
		return nil
	}
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
	for _, want := range []string{"Remover todos os hooks", "O hook impede o commit de um .env por engano; sem ele, essa proteção sai."} {
		if !strings.Contains(body, want) {
			t.Fatalf("página sem %q", want)
		}
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	code, page := postForm(t, u+"/desinstalar/hooks", url.Values{"csrf": {csrf}})
	if code != http.StatusOK || !strings.Contains(page, "2 hooks removidos. Não foi possível: /p/b: o hook não é do EnvGuard; nada foi mudado.") {
		t.Fatalf("resultado: %d %s", code, page)
	}
	if fmt.Sprint(removed) != "[/p/a /p/c]" {
		t.Fatalf("removidos: %v", removed)
	}

	// With one project with the hook, only its own button.
	projects = projects[:1]
	body, _ = do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
	if strings.Contains(body, "Remover todos os hooks") || !strings.Contains(body, "Remover hook") {
		t.Fatal("botão de todos com um hook só")
	}
	if msg, err := RemoveAllHooks([]Cleanup{{Dir: "/x", Hook: true}}, func(string) error { return errors.New("não há hook") }); err == nil || msg != "" || !strings.Contains(err.Error(), "/x: não há hook") {
		t.Fatalf("todos falharam: %q %v", msg, err)
	}
}

// T200: "Remover só o programa" has the box unchecked, "Remover tudo" has it
// checked; checked, só o programa asks to take the access; without the
// repository, the page says why there is no box. The WSL says the Windows
// side keeps its access.
func TestT200ProgramOnlyRevokeBox(t *testing.T) {
	s, _, _ := setup(t)
	view := UninstallView{Which: "WSL", HasRemote: true, OtherSide: "Windows"}
	s.Uninstall = func([]string) UninstallView { return view }
	var mu sync.Mutex
	var runs []string
	done := ""
	s.UninstallRun = func(_ *Window, all, revoke, lose bool) error {
		mu.Lock()
		defer mu.Unlock()
		runs = append(runs, fmt.Sprint(all, revoke))
		done = "O programa saiu."
		return nil
	}
	s.Uninstalled = func() string { mu.Lock(); defer mu.Unlock(); return done }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
	prog := body[strings.Index(body, `value="programa"`):strings.Index(body, `value="tudo"`)]
	if !strings.Contains(prog, `name="tirar" value="1">`) {
		t.Fatalf("só o programa sem a caixa desmarcada: %s", prog)
	}
	all := body[strings.Index(body, `value="tudo"`):]
	if !strings.Contains(all, `name="tirar" value="1" checked`) {
		t.Fatal("remover tudo sem a caixa marcada")
	}
	if !strings.Contains(body, "O EnvGuard do Windows continua instalado e com acesso ao cofre. Para tirar o acesso dele, desinstale por lá, ou use Cofre → Tirar acesso aqui.") {
		t.Fatal("o WSL não diz que o Windows continua com acesso")
	}
	if strings.Contains(body, "não há acesso a tirar") {
		t.Fatal("com repositório, a página diz que não há acesso a tirar")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	if code, _ := postForm(t, u+"/desinstalar/remover", url.Values{"csrf": {csrf}, "modo": {"programa"}, "tirar": {"1"}}); code != http.StatusOK {
		t.Fatalf("POST: %d", code)
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(runs) == 1 && runs[0] == "false true" })

	// Without the repository: no box, and why.
	s2, _, _ := setup(t)
	s2.Uninstall = func([]string) UninstallView { return UninstallView{Which: "Linux"} }
	s2.UninstallRun = func(*Window, bool, bool, bool) error { return nil }
	u2, stop2 := serve(t, s2)
	defer stop2()
	body, _ = do(t, http.MethodGet, u2+"/desinstalar", http.StatusOK)
	if strings.Contains(body, `name="tirar"`) || !strings.Contains(body, "Sem repositório do cofre, não há acesso a tirar de outro lugar.") {
		t.Fatal("sem repositório: caixa presente ou sem o porquê")
	}
}

// §34.2: a sending that failed shows its message on the page, not the
// generic one.
func TestUninstallErrorShown(t *testing.T) {
	s, _, _ := setup(t)
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "Linux", HasRemote: true} }
	s.UninstallRun = func(*Window, bool, bool, bool) error {
		return errors.New("O acesso deste computador não foi tirado e nada foi removido: o repositório do cofre não respondeu. Confira a conexão e desinstale de novo.")
	}
	s.Uninstalled = func() string { return "" }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	_, page := postForm(t, u+"/desinstalar/remover", url.Values{"csrf": {csrf}, "modo": {"programa"}, "tirar": {"1"}})
	if !strings.Contains(page, "o repositório do cofre não respondeu") {
		waitFor(t, func() bool {
			b, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
			return strings.Contains(b, "o repositório do cofre não respondeu")
		})
	}
}
