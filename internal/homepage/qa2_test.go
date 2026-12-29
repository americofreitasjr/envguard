package homepage

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/projects"
)

// Achados 1 e 91 da bateria de QA: the lines the home writes when it starts
// say the time in words, the window when it is in the window, and Ctrl+C
// only in a terminal.
func TestStartLines(t *testing.T) {
	got := startLines("http://x", false, 30*time.Minute, true)
	if !strings.Contains(got, "por 30 minutos; Ctrl+C encerra antes.") || strings.Contains(got, "30m0s") {
		t.Errorf("terminal: %q", got)
	}
	if got := startLines("http://x", false, 30*time.Minute, false); strings.Contains(got, "Ctrl+C") || !strings.HasSuffix(got, "por 30 minutos.") {
		t.Errorf("home.log: %q", got)
	}
	got = startLines("http://x", true, 12*time.Hour, false)
	if !strings.Contains(got, "Fechar a janela fecha o EnvGuard") || !strings.Contains(got, "12 horas") || strings.Contains(got, "Ctrl+C") || strings.Contains(got, "navegador") {
		t.Errorf("janela: %q", got)
	}
	if isTerminal(&bytes.Buffer{}) {
		t.Error("um buffer não é terminal")
	}
	f, err := os.CreateTemp(t.TempDir(), "home.log")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if isTerminal(f) {
		t.Error("home.log não é terminal")
	}
}

// The home started apart from the terminal (home.log) writes no Ctrl+C and
// no Go duration; in the window, it speaks of the window.
func TestHomeStartLog(t *testing.T) {
	s, _, _ := setup(t)
	s.Timeout = 30 * time.Minute
	var log syncBuffer
	_, stop := serveOut(t, s, &log)
	stop()
	out := log.String()
	if !strings.Contains(out, "aberto no navegador") || !strings.Contains(out, "30 minutos") || strings.Contains(out, "30m0s") || strings.Contains(out, "Ctrl+C") {
		t.Fatalf("saída: %q", out)
	}
	s2, _, _ := setup(t)
	s2.SetInWindow(true)
	s2.SetExpires(time.Now().Add(12 * time.Hour))
	var log2 syncBuffer
	_, stop = serveOut(t, s2, &log2)
	stop()
	if out := log2.String(); !strings.Contains(out, "Fechar a janela fecha o EnvGuard") || !strings.Contains(out, "12 horas") {
		t.Fatalf("saída na janela: %q", out)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// serveOut is serve with the home's output kept.
func serveOut(t *testing.T, s *Server, out *syncBuffer) (string, func()) {
	t.Helper()
	urls := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.Out = out
	s.OpenBrowser = func(u string) error { urls <- u; return nil }
	go func() { _ = s.Run(ctx); close(done) }()
	select {
	case u := <-urls:
		return u, func() { cancel(); <-done }
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("servidor não abriu")
		return "", nil
	}
}

// The end screen and the uninstalled page speak of what is there: the
// time the home stays open and the window or the tab, never the terminal.
func TestHomeEndTexts(t *testing.T) {
	s, _, _ := setup(t)
	s.Timeout = 30 * time.Minute
	u, stop := serve(t, s)
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	stop()
	if !strings.Contains(body, "Ele fica aberto por até 30 minutos") {
		t.Error("tela de encerramento sem o tempo da home")
	}
	s2, _, _ := setup(t)
	s2.SetInWindow(true)
	s2.SetExpires(time.Now().Add(12 * time.Hour))
	s2.Uninstalled = func() string { return "O EnvGuard foi removido deste computador." }
	u, stop = serve(t, s2)
	body, _ = do(t, http.MethodGet, u, http.StatusOK)
	stop()
	if !strings.Contains(body, "Ele fica aberto por até 12 horas") || strings.Contains(body, "30 minutos, para") {
		t.Error("tela de encerramento na janela sem as 12 horas")
	}
	if !strings.Contains(body, "Pode fechar esta janela.") || strings.Contains(body, "terminal.") {
		t.Error("página final fala do terminal")
	}
}

// Achados 87, 89 e 74: the result of Mudar o intervalo, Criar outra chave e
// Desinstalar shows on the next page.
func TestHomeBackgroundResults(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	win := 0
	base := s.Status
	s.Status = func() Status { st := base(); mu.Lock(); st.WindowSec = win; mu.Unlock(); return st }
	s.SetWindow = func(_ *Window, sec int) (string, error) { mu.Lock(); win = sec; mu.Unlock(); return "", nil }
	s.NewRecovery = func(*Window, string) (string, error) {
		return "Chave de recuperação nova em /home/ana/Downloads/recuperacao-envguard.txt. Apague a antiga de /home/ana.", nil
	}
	ran := make(chan struct{}, 1)
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "Linux"} }
	var runErr error
	s.UninstallRun = func(_ *Window, all, revoke, lose bool) error { ran <- struct{}{}; return runErr } // nothing removed
	s.Uninstalled = func() string { return "" }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	var last string // the page after the POST (303): the result may show there already
	post := func(path string, form url.Values) {
		t.Helper()
		waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.busy })
		form.Set("csrf", csrf)
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(resp.Body)
		resp.Body.Close()
		last = b.String()
		// 400: the action ended before the answer, with an error, shown
		// on the page itself (doc 06 §29.2).
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST %s = %d", path, resp.StatusCode)
		}
	}
	// The result shows once the action ended (the home is free again).
	next := func(path, want string) {
		t.Helper()
		got := last
		waitFor(t, func() bool {
			if strings.Contains(got, want) {
				return true
			}
			got, _ = do(t, http.MethodGet, u+path, http.StatusOK)
			return strings.Contains(got, want)
		})
		if again, _ := do(t, http.MethodGet, u+path, http.StatusOK); strings.Contains(again, want) {
			t.Errorf("o resultado %q apareceu duas vezes", want)
		}
	}
	post("/config/intervalo", url.Values{"segundos": {"300"}})
	next("/configuracao", "Pronto: sem novo código por 5 minutos.")
	post("/config/recuperacao", url.Values{})
	next("/configuracao", "Apague a antiga de /home/ana.")
	post("/desinstalar/remover", url.Values{"modo": {"programa"}})
	<-ran
	next("/desinstalar", "nada foi removido e o EnvGuard continua instalado")
	// Denied: "Negado." as the other operations (doc 06 §29.4; teste da rc.14).
	runErr = ErrUninstallDenied
	post("/desinstalar/remover", url.Values{"modo": {"programa"}})
	<-ran
	next("/desinstalar", "Negado. Nada foi removido; o EnvGuard continua instalado.")

	// A change that did not happen (denied) says so.
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	post("/config/intervalo", url.Values{"segundos": {"900"}})
	next("/configuracao", "o intervalo não mudou; continua 5 minutos")
	s.NewRecovery = func(*Window, string) (string, error) { return "", errors.New("pedido negado") }
	post("/config/recuperacao", url.Values{})
	next("/configuracao", "pedido negado")
	// Denied in the home's window: "Negado." as it came, never the
	// interval read from the configuration.
	s.SetWindow = func(*Window, int) (string, error) { return "Negado.", nil }
	post("/config/intervalo", url.Values{"segundos": {"900"}})
	next("/configuracao", "Negado.")
}

// Achado 48: Início counts the files in A organizar.
func TestHomeOrganizeOnStart(t *testing.T) {
	s, _, _ := setup(t)
	s.OrganizeLink = func(string, string, string, string, FilePlace, bool) (string, error) { return "", nil }
	s.Organize = func() []OrganizeFile {
		return []OrganizeFile{{Rel: "a-organizar/dev.env.enc", Name: "dev.env.enc"}, {Rel: "a-organizar/prd.env.enc", Name: "prd.env.enc"}}
	}
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(body, "2 arquivos sem projeto") || !strings.Contains(body, "/projetos?aba=arquivos") {
		t.Fatal("Início sem os arquivos de A organizar")
	}
	s.Organize = func() []OrganizeFile { return []OrganizeFile{{Rel: "a-organizar/dev.env.enc", Name: "dev.env.enc"}} }
	if body, _ := do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(body, "1 arquivo sem projeto") {
		t.Fatal("singular")
	}
	s.Organize = func() []OrganizeFile { return nil }
	if body, _ := do(t, http.MethodGet, u, http.StatusOK); strings.Contains(body, "sem projeto") {
		t.Fatal("A organizar vazio apareceu no Início")
	}
}

// Achado 27: Procurar in Projetos takes ~ and says a missing folder in words.
func TestHomeProjectsSearchHome(t *testing.T) {
	s, dir, _ := setup(t)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos?pasta="+url.QueryEscape("~/varrer"), http.StatusOK)
	if !strings.Contains(body, ".env.staging.enc") || strings.Contains(body, "no such file") {
		t.Fatal("Procurar com ~ não achou o projeto")
	}
	body, _ = do(t, http.MethodGet, u+"/projetos?pasta="+url.QueryEscape("~/nao-existe"), http.StatusOK)
	if !strings.Contains(body, "Procurei em ~/nao-existe: a pasta não existe.") || strings.Contains(body, "stat ") {
		t.Fatal("pasta inexistente sem a frase em português")
	}
	got := scanNotes([]string{"varredura de /x/y: stat /x/y: no such file or directory", "outra nota"})
	if got[0] != "Não foi possível procurar em /x/y: a pasta não existe." || got[1] != "outra nota" {
		t.Fatalf("notas: %q", got)
	}
}

// Achados 44 e 105: the project by its name, never the entry local/….
func TestHomeProjectNames(t *testing.T) {
	s, dir, _ := setup(t)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "p1", Name: "Loja API", Entry: "local/loja-api"}}}
	}
	log := audit.Open(filepath.Join(dir, "audit.jsonl"))
	_ = log.Append("vault", "", map[string]any{"file": "local/pagamentos/.env.enc"})
	s.Summary = func(ev audit.Event) string { f, _ := ev.Fields["file"].(string); return f }
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Rows: []VaultRow{
			{Entry: "local/loja-api", Files: []string{".env.enc"}},
			{Entry: "local/relatorios", Files: []string{".env.enc"}},
			{Entry: "github.com/ana/site", Name: "site", Files: []string{".env.enc"}},
		}}
	}
	removed := ""
	s.VaultRemove = func(_ *Window, entry string) (string, error) {
		removed = entry
		return entry + " saiu do cofre.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(body, "pagamentos · .env.enc") || strings.Contains(body, "local/pagamentos") {
		t.Error("card Auditoria com a entrada do cofre")
	}
	// Remover do cofre is on Projetos, by the project's name (doc 06 §32.1).
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	for entry, want := range map[string]string{"local/loja-api": "Excluir o projeto Loja API do cofre", "local/relatorios": "Excluir o projeto relatorios do cofre", "github.com/ana/site": "Excluir o projeto site do cofre"} {
		page, _ := do(t, http.MethodGet, u+"/projetos?remover="+url.QueryEscape(entry), http.StatusOK)
		if !strings.Contains(page, want) {
			t.Errorf("Projetos sem %q", want)
		}
		if strings.Contains(page, "projeto local/") {
			t.Error("Projetos mostra local/…")
		}
	}
	body, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := http.PostForm(u+"/cofre/remover", url.Values{"csrf": {csrf}, "entrada": {"local/loja-api"}})
	if err != nil {
		t.Fatal(err)
	}
	b := new(bytes.Buffer)
	_, _ = b.ReadFrom(resp.Body)
	resp.Body.Close()
	if removed != "local/loja-api" || !strings.Contains(b.String(), "Loja API saiu do cofre.") {
		t.Fatalf("Remover: %q %q", removed, b.String())
	}
	for in, want := range map[string]string{
		"local/loja-api/dev.env.enc": "Loja API · dev.env.enc",
		"local/x/.env.enc":           "x · .env.enc",
		"run -- npm start":           "run -- npm start",
		"3 arquivos":                 "3 arquivos",
	} {
		if got := s.vaultPlace(in); got != want {
			t.Errorf("vaultPlace(%q) = %q, esperado %q", in, got, want)
		}
	}
}

func TestWindowResult(t *testing.T) {
	if msg, err := windowResult(0, Status{WindowSec: 0}); err != nil || !strings.Contains(msg, "cada pedido volta a pedir") {
		t.Errorf("0: %q %v", msg, err)
	}
	if msg, err := windowResult(3600, Status{WindowSec: 3600, TOTP: true, Passkeys: []PasskeyView{{ID: "p"}}}); err != nil || msg != "Pronto: sem novo código ou passkey por 1 hora." {
		t.Errorf("1 h: %q %v", msg, err)
	}
	if _, err := windowResult(3600, Status{WindowSec: 0}); err == nil || !strings.Contains(err.Error(), "continua a cada pedido") {
		t.Errorf("negado: %v", err)
	}
}
