package logpage

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
)

func serve(t *testing.T, path string) (string, func()) {
	t.Helper()
	urls := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s := &Server{Path: path, Out: io.Discard, Timeout: time.Minute,
		OpenBrowser: func(u string) error { urls <- u; return nil },
		Summary:     func(ev audit.Event) string { return "resumo-" + ev.Type }}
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

func get(t *testing.T, u string, want int) string {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("GET %s = %d, esperado %d", u, resp.StatusCode, want)
	}
	return string(b)
}

// T44: the page lists events newest first, filters, and is read-only.
func TestLogPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log := audit.Open(path)
	_ = log.Append("requested", "req-aaaa1111", map[string]any{"argv": []string{"npm", "test"}, "cwd": "/projetos/api"})
	_ = log.Append("denied", "req-aaaa1111", map[string]any{"reason": "negado pelo usuário"})
	_ = log.Append("requested", "req-bbbb2222", map[string]any{"argv": []string{"printenv"}})
	u, stop := serve(t, path)
	defer stop()

	page := get(t, u, http.StatusOK)
	if !strings.Contains(page, "Auditoria íntegra: 3 eventos") || !strings.Contains(page, "3 de 3 eventos") {
		t.Fatalf("página sem verificação ou contagem:\n%s", page)
	}
	if strings.Index(page, "req-bbbb") > strings.Index(page, "req-aaaa") {
		t.Error("eventos fora de ordem (mais recente primeiro)")
	}
	if p := get(t, u+"?tipo=denied", http.StatusOK); !strings.Contains(p, "1 de 3 eventos") || !strings.Contains(p, "negado pelo usuário") {
		t.Error("filtro por tipo falhou")
	}
	if p := get(t, u+"?q="+url.QueryEscape("printenv"), http.StatusOK); !strings.Contains(p, "1 de 3 eventos") {
		t.Error("busca falhou")
	}
	if p := get(t, u+"?pedido=req-aaaa1111", http.StatusOK); !strings.Contains(p, "2 de 3 eventos") {
		t.Error("filtro por pedido falhou")
	}
	resp, err := http.Post(u, "application/x-www-form-urlencoded", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, esperado 405", resp.StatusCode)
	}
	if csp := mustHead(t, u).Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script-src") {
		t.Errorf("CSP inesperada: %s", csp)
	}
	parsed, _ := url.Parse(u)
	get(t, parsed.Scheme+"://"+parsed.Host+"/l/outro", http.StatusNotFound)
}

func TestLogPageRejectsOtherHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	_ = audit.Open(path).Append("requested", "r", nil)
	u, stop := serve(t, path)
	defer stop()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Host = "evil.example:80"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Host estranho = %d, esperado 403", resp.StatusCode)
	}
}

func mustHead(t *testing.T, u string) http.Header {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.Header
}

// Achados 86 e 106: the events of the project registry and of the home's
// configuration show in Portuguese, and empty fields are left out.
func TestLabelsInPortuguese(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log := audit.Open(path)
	_ = log.Append("projects", "", map[string]any{"action": "rename", "project_id": "01dedda5e867c064", "from": "loja-api", "to": "Loja API"})
	_ = log.Append("projects", "", map[string]any{"action": "add_folder", "folder": "/home/ana/loja"})
	_ = log.Append("config", "", map[string]any{"app_window": false, "previous_app_window": true, "approval_notice": true, "file": "", "git_head": ""})
	_ = log.Append("config", "", map[string]any{"approval_notice_windows": "registered"})
	u, stop := serve(t, path)
	defer stop()
	body := get(t, u, http.StatusOK)
	for _, want := range []string{">projetos<", "renomear", "pasta adicionada", "projeto (identificador)", "janela própria", "janela própria (antes)", "avisos de aprovação", "avisos do Windows", "registrado"} {
		if !strings.Contains(body, want) {
			t.Fatalf("auditoria sem %q", want)
		}
	}
	for _, bad := range []string{">projects<", "add_folder", "project_id", "app_window", "approval_notice", "<dt>arquivo</dt><dd></dd>", "<dt>commit do git</dt>"} {
		if strings.Contains(body, bad) {
			t.Fatalf("auditoria com %q", bad)
		}
	}
}
