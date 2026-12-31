package homepage

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// The screens of doc 06 §53 with everything on (fictitious data): no value
// in any of them. With EG_TELAS, writes them there, for the manual.
func TestScreens53(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	s, dir, _ := setup(t)
	id, _ := age.GenerateX25519Identity()
	vaultDir := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vaultDir).Run()
	in := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
	enc := func(entry, name, tag, plain string) string {
		p := filepath.Join(vaultDir, filepath.FromSlash(entry), name)
		writeTagged(t, p, id, tag, plain)
		return p
	}
	v := "=" + canary + "\n"
	loja := enc("github.com/ana/loja-api", ".env.enc", "dev", "DATABASE_URL"+v+"JWT_SECRET"+v+"STRIPE_KEY"+v)
	enc("github.com/ana/loja-api", ".env.hml.enc", "hml", "DATABASE_URL"+v+"JWT_SECRET"+v+"STRIPE_KEY"+v)
	prd := enc("github.com/ana/loja-api", ".env.prd.enc", "prd", "DATABASE_URL"+v+"JWT_SECRET"+v+"STRIPE_KEY"+v+"SENTRY_DSN"+v)
	enc("github.com/ana/painel-web", ".env.enc", "dev", "API_URL"+v+"SESSION_KEY"+v)
	enc("github.com/ana/painel-web", ".env.prd.enc", "prd", "API_URL"+v+"SESSION_KEY"+v)
	enc("local/relatorios", ".env.enc", "", "SMTP_PASSWORD"+v)
	enc("github.com/ana/fila", ".env.enc", "dev", "QUEUE_URL"+v)
	for _, d := range []string{"src/loja-api", "src/painel-web", "src/fila", "src/blog"} {
		_ = os.MkdirAll(in(filepath.FromSlash(d)), 0o755)
	}
	for _, d := range []string{"painel-web", "blog"} {
		_ = os.WriteFile(in("src", d, ".env"), []byte("K=1\n"), 0o600)
	}
	s.Scan = []string{vaultDir}
	s.VaultMap = func([]string) (string, map[string][]string) {
		return vaultDir, map[string][]string{"github.com/ana/loja-api": {in("src", "loja-api")}, "github.com/ana/painel-web": {in("src", "painel-web")}, "github.com/ana/fila": {in("src", "fila")}}
	}
	mine := func(n string) []RegFolder { return []RegFolder{{Machine: "NOTE-ANA", Path: in("src", n), Mine: true}} }
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "1111111111111111", Name: "loja-api", Entry: "github.com/ana/loja-api", Default: ".env.enc", Machines: 2, Here: true, Folders: append(mine("loja-api"), RegFolder{Machine: "PC-ANA", Path: `C:\src\loja-api`})},
			{ID: "2222222222222222", Name: "painel-web", Entry: "github.com/ana/painel-web", Default: ".env.enc", Machines: 1, Here: true, Folders: mine("painel-web")},
			{ID: "3333333333333333", Name: "relatorios", Entry: "local/relatorios"},
			{ID: "4444444444444444", Name: "fila", Entry: "github.com/ana/fila", Default: ".env.enc", Machines: 1, Here: true, Folders: mine("fila")},
		}}
	}
	withProtect(s)
	withUpload(s)
	s.ProtectPlan = func(d string) (ProtectPlan, error) {
		return ProtectPlan{Dir: d, Steps: []string{"Cifra as 3 variáveis do .env no cofre, em blog.", "Apaga o .env desta pasta."}}, nil
	}
	none := func(*Window, []string) (string, error) { return "", nil }
	s.Export, s.Delete = none, none
	s.DeleteInfo = func(string) (string, string) { return "no cofre", "" }
	s.Edit = func(*Window, string, string) (string, error) { return "", nil }
	s.SetTag = func(string, string) (string, error) { return "", nil }
	s.SetDefault = func(string, string) (string, error) { return "", nil }
	s.RenameFile = func(string, string) (string, error) { return "", nil }
	s.VaultRemove = func(*Window, string) (string, error) { return "", nil }
	s.FoundFolders = func([]string) map[string]string { return map[string]string{in("src", "blog"): ""} }
	s.NewProject = func(string, string) (string, error) { return "", nil }
	s.LinkAll = func([]LinkPair) (string, error) { return "", nil }
	s.Organize = func() []OrganizeFile {
		return []OrganizeFile{{Rel: "a-organizar/fila.env.enc", File: filepath.Join(vaultDir, "a-organizar", "fila.env.enc"), Name: "fila.env.enc", Tag: "hml", Count: 2}}
	}
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	log := audit.Open(s.AuditPath)
	_ = log.Append("requested", "x1", map[string]any{"op": "run", "file": loja})
	_ = log.Append("approved", "x1", map[string]any{})
	_ = log.Append("requested", "x2", map[string]any{"op": "run", "file": prd})
	_ = log.Append("approved", "x2", map[string]any{})
	s.Timeout = 30 * time.Minute
	u, stop := serve(t, s)
	defer stop()
	p1 := "/projetos?projeto=1111111111111111"
	for name, path := range map[string]string{
		"1-lista": "/projetos", "3-projeto": p1, "6-env": "/projetos?projeto=2222222222222222", "7-sem-pasta": "/projetos?projeto=3333333333333333",
		"10-proteger": "/projetos?pasta=" + url.QueryEscape(in("src")), "11-excluir": p1 + "&remover=github.com%2Fana%2Floja-api",
		"12-ambiente": p1 + "&tag=" + url.QueryEscape(prd), "13-adicionar": p1 + "&enviar_para=1111111111111111", "14-excluir-um": p1 + "&excluir=" + url.QueryEscape(prd),
		"15-plano": "/projetos?proteger=" + url.QueryEscape(in("src", "blog")), "16-ligar": "/projetos?ligar=todas", "17-escolher": "/projetos?ligar=a-organizar/fila.env.enc", "18-juntar": p1 + "&juntar=1111111111111111", "19-baixar": p1 + "&exportar_projeto=1111111111111111",
	} {
		body, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if strings.Contains(body, canary) || strings.Contains(body, "envguard:v1:") {
			t.Fatalf("%s mostra valor ou cifra", name)
		}
		tela(t, name, strings.ReplaceAll(strings.ReplaceAll(body, url.QueryEscape(dir), "%2Fhome%2Fana"), dir, "/home/ana"))
	}
	s.Registry = func() RegView { return RegView{} }
	s.Scan, s.AuditPath = nil, filepath.Join(dir, "vazia.jsonl")
	s.VaultMap, s.Organize = nil, func() []OrganizeFile { return nil }
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "Nenhum projeto ainda") {
		t.Error("sem projetos, a página não diz o que fazer")
	}
	tela(t, "9-vazia", body)
}
