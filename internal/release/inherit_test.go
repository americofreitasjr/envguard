package release

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T323 (R57): the approval shows where the variables come from, what changed
// since the last use and an origin changed outside EnvGuard; the phone names
// the origins, and asks to look at the computer when something changed.
func TestT323ApprovalShowsInheritance(t *testing.T) {
	render := func(req *request.Request) string {
		var b bytes.Buffer
		if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	req := &request.Request{Op: "run", File: "/c/github.com/ana/loja/.env.enc", Vault: "github.com/ana/loja/.env.enc", Project: "loja-api", Tag: "dev"}
	if p := render(req); strings.Contains(p, "Herda de") || strings.Contains(p, "herdar") {
		t.Fatal("fala de herança sem haver")
	}
	base := needsPage(req)
	req.Inherits = []request.FileRef{{Path: "/c/local/comuns/.env.enc", SHA256: "aa", Tag: "dev", Label: "comuns"}}
	p := render(req)
	if !strings.Contains(p, "Herda de") || !strings.Contains(p, "comuns · ambiente dev") || strings.Contains(p, "passou a herdar") {
		t.Fatal("a página não mostra de onde herda, ou avisa sem mudança")
	}
	if needsPage(req) != base {
		t.Fatal("a herança já vista mudou o pedido no celular")
	}
	if s := phoneInherits(req); s != " (herda de comuns)" {
		t.Fatalf("celular: %q", s)
	}
	req.InheritNew = []string{"comuns · dev"}
	if p := render(req); !strings.Contains(p, "Este ambiente passou a herdar de <b>comuns · dev</b> desde o último uso. Se não foi você, clique em Negar.") {
		t.Fatal("sem o aviso de herança nova")
	}
	if dir := os.Getenv("EG_TELAS"); dir != "" { // for the manual
		shown := *req
		shown.ID, shown.Cwd, shown.ProjectRoot, shown.Argv = "a1b2c3", "/home/ana/src/loja-api", "/home/ana/src/loja-api", []string{"npm", "run", "dev"}
		shown.FileSHA256 = strings.Repeat("ab", 32)
		_ = os.WriteFile(filepath.Join(dir, "31-aprovar.html"), []byte(render(&shown)), 0o600)
	}
	if !needsPage(req) {
		t.Fatal("herança nova aprovada no celular sem olhar o computador")
	}
	req.InheritNew, req.InheritLost = nil, []string{"comuns · dev"}
	if p := render(req); !strings.Contains(p, "deixou de herdar de <b>comuns · dev</b>") || !needsPage(req) {
		t.Fatal("sem o aviso de herança tirada")
	}
	req.InheritLost, req.Inherits[0].Changed = nil, true
	if p := render(req); !strings.Contains(p, "comuns · dev foi alterado fora do EnvGuard") || !needsPage(req) {
		t.Fatal("sem o aviso de origem alterada")
	}
}
