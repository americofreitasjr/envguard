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
	s.UninstallRun = func(_ *Window, all, revoke bool) error {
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
	s2.UninstallRun = func(*Window, bool, bool) error { return nil }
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
	s.UninstallRun = func(*Window, bool, bool) error {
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
