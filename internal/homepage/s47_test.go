package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func tela(t *testing.T, name, body string) {
	t.Helper()
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(body), 0o644)
	}
}

// eventually asks for the page until it has want: what the page's own reload
// does, without any click.
func eventually(t *testing.T, u, want string) string {
	t.Helper()
	b := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if b, _ = do(t, http.MethodGet, u, http.StatusOK); strings.Contains(b, want) {
			return b
		}
	}
	t.Fatalf("a página nunca mostrou %q", want)
	return ""
}

type flowRig struct {
	s       *Server
	u       string
	csrf    string
	waiting *atomic.Bool
	steps   chan int
	end     chan error
	c       *http.Client
}

// newFlowRig is Usar também no WSL with an approval that the test decides
// and steps that the test walks.
func newFlowRig(t *testing.T) *flowRig {
	s, _, _ := setup(t)
	r := &flowRig{s: s, waiting: &atomic.Bool{}, steps: make(chan int), end: make(chan error)}
	r.waiting.Store(true)
	page, closeApproval := fakeApproval(t, r.waiting)
	t.Cleanup(closeApproval)
	st := s.Status
	s.Status = func() Status { v := st(); v.PhoneOnly = true; return v }
	s.WSL = func() WSLView { return WSLView{Ask: true, Distros: []WSLDistro{{Name: "Ubuntu"}}} }
	s.WSLUse = func(w *Window, d string) (string, error) {
		w.Open(page)
		for {
			select {
			case n := <-r.steps:
				w.Step(n)
			case err := <-r.end:
				return "Pronto.", err
			}
		}
	}
	u, stop := serve(t, s)
	t.Cleanup(stop)
	r.u = u
	r.c = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	b, _ := do(t, http.MethodGet, u, http.StatusOK)
	r.csrf = csrfRe.FindStringSubmatch(b)[1]
	return r
}

func (r *flowRig) post(t *testing.T, path string, form url.Values) {
	t.Helper()
	form.Set("csrf", r.csrf)
	resp, err := r.c.PostForm(r.u+path, form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

// T284: approved on the phone, the page goes by itself from the wait to each
// step and to the result, which stays until Entendi.
func TestT284StepsShownWithoutClick(t *testing.T) {
	r := newFlowRig(t)
	r.post(t, "/wsl/usar", url.Values{"distro": {"Ubuntu"}})
	b, _ := do(t, http.MethodGet, r.u+"/configuracao", http.StatusOK)
	if !strings.Contains(b, waitingPhone) || !strings.Contains(b, `data-eg="acompanhar"`) || !strings.Contains(b, "Cancelar essa operação") {
		t.Fatal("esperando o celular: a página não diz o que fazer ou não se atualiza sozinha")
	}
	tela(t, "47-esperando", b)
	r.waiting.Store(false)
	r.steps <- 1
	b = eventually(t, r.u+"/configuracao", `<li class="now" aria-current="step"><span class="mk" aria-hidden="true"></span><span>Instalando no Ubuntu…`)
	if !strings.Contains(b, "Aprovado no celular") || !strings.Contains(b, `data-espera="2000"`) {
		t.Fatal("passos sem a aprovação ou sem a atualização da página")
	}
	r.steps <- 2
	b = eventually(t, r.u+"/configuracao", "Levando a configuração…")
	tela(t, "47-passos", b)
	r.steps <- 3
	eventually(t, r.u+"/configuracao", "Dando acesso e enviando ao repositório…")
	r.end <- nil
	b = eventually(t, r.u+"/configuracao", "Pronto: o EnvGuard já funciona no Ubuntu")
	tela(t, "47-pronto", b)
	b, _ = do(t, http.MethodGet, r.u, http.StatusOK)
	if !strings.Contains(b, "Pronto: o EnvGuard já funciona no Ubuntu") || strings.Contains(b, "Operação aberta") {
		t.Fatal("o resultado sumiu antes de a pessoa fechar")
	}
	r.post(t, "/operacao/entendi", url.Values{"pagina": {"/configuracao"}})
	if b, _ = do(t, http.MethodGet, r.u+"/configuracao", http.StatusOK); strings.Contains(b, "Pronto: o EnvGuard") {
		t.Fatal("Entendi não fechou o resultado")
	}
}

// T285: a failure says in which step it was, and Tentar de novo goes on.
func TestT285FailedStepAndRetry(t *testing.T) {
	for step, name := range map[int]string{1: "Instalando no Ubuntu", 2: "Levando a configuração", 3: "Dando acesso e enviando ao repositório"} {
		r := newFlowRig(t)
		r.post(t, "/wsl/usar", url.Values{"distro": {"Ubuntu"}})
		r.waiting.Store(false)
		r.steps <- step
		r.end <- errors.New("o Ubuntu <não> respondeu")
		b := eventually(t, r.u+"/configuracao", "O Ubuntu ainda não está pronto")
		if !strings.Contains(b, name+": O Ubuntu &lt;não&gt; respondeu.") {
			t.Fatalf("passo %d: a falha não diz o passo e o motivo", step)
		}
		if !strings.Contains(b, "Tentar de novo") || !strings.Contains(b, `name="distro" value="Ubuntu"`) {
			t.Fatalf("passo %d: sem Tentar de novo", step)
		}
		if step == 3 {
			tela(t, "47-falhou", b)
		}
		r.waiting.Store(true)
		r.post(t, "/wsl/usar", url.Values{"distro": {"Ubuntu"}})
		if b, _ = do(t, http.MethodGet, r.u+"/configuracao", http.StatusOK); strings.Contains(b, "ainda não está pronto") {
			t.Fatalf("passo %d: a falha anterior continua na nova tentativa", step)
		}
		r.waiting.Store(false)
		r.steps <- 3
		r.end <- nil
		eventually(t, r.u+"/configuracao", "Pronto: o EnvGuard já funciona no Ubuntu")
	}
}

// T286: once approved there is no Cancelar, on the page or by its address,
// until the operation is clearly stuck. The editor keeps it
// (TestHomeOpenOperation).
func TestT286NoCancelAfterApproval(t *testing.T) {
	r := newFlowRig(t)
	r.post(t, "/wsl/usar", url.Values{"distro": {"Ubuntu"}})
	r.waiting.Store(false)
	b := eventually(t, r.u+"/configuracao", "Usando o EnvGuard no Ubuntu")
	if strings.Contains(b, "Cancelar essa operação") {
		t.Fatal("Cancelar depois de aprovado")
	}
	r.post(t, "/operacao/cancelar", url.Values{"pagina": {"/configuracao"}})
	r.steps <- 3 // the action still runs: it was not cancelled
	r.end <- nil
	eventually(t, r.u+"/configuracao", "Pronto: o EnvGuard já funciona no Ubuntu")

	old := stuckAfter
	stuckAfter = 0
	defer func() { stuckAfter = old }()
	r = newFlowRig(t)
	r.post(t, "/wsl/usar", url.Values{"distro": {"Ubuntu"}})
	r.waiting.Store(false)
	eventually(t, r.u+"/configuracao", "Cancelar essa operação")
	r.end <- errors.New("fim")
}

// T287: the last page of Desinstalar closes EnvGuard (and so its window) by
// itself; with something left, it stays with the list.
func TestT287UninstalledClosesByItself(t *testing.T) {
	old := uninstallClose
	uninstallClose = time.Second
	defer func() { uninstallClose = old }()
	for _, left := range [][]string{nil, {`C:\Users\ana\envguard.exe`}} {
		s, _, _ := setup(t)
		s.Uninstalled = func() string { return "O EnvGuard foi removido deste computador." }
		s.UninstallLeft = func() []string { return left }
		u, stop := serve(t, s)
		s.SetInWindow(true)
		b, _ := do(t, http.MethodGet, u, http.StatusOK)
		time.Sleep(uninstallClose + 1500*time.Millisecond)
		resp, err := http.Get(u)
		if err == nil {
			resp.Body.Close()
		}
		if left == nil {
			tela(t, "48-fim", b)
			if !strings.Contains(b, `data-eg="fechar-em"`) || !strings.Contains(b, "Fechar agora") || err == nil {
				t.Fatalf("não fechou sozinho (%v)", err)
			}
		} else {
			tela(t, "48-quase", b)
			if err != nil || !strings.Contains(b, "Quase tudo saiu") || !strings.Contains(b, left[0]) || strings.Contains(b, `data-eg="fechar-em"`) {
				t.Fatalf("com sobra, a página não ficou aberta com a lista (%v)", err)
			}
		}
		stop()
	}
}
