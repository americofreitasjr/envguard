package release

import (
	"bytes"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T56 (page): a vault file changed outside EnvGuard is shown in red with the
// changed names; a file both in the project and in the vault is warned about.
func TestApprovePageVault(t *testing.T) {
	req := &request.Request{Op: "run", File: "/cofre/github.com/voce/api/.env.enc", Vault: "github.com/voce/api/.env.enc",
		ProjectRoot: "/src/api", EncUncommitted: true, ChangedVars: []string{"~STRIPE_SECRET_KEY"}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{"<dt>Cofre</dt><dd>github.com/voce/api/.env.enc</dd>", `class="danger"`, "alterado fora do EnvGuard", "~STRIPE_SECRET_KEY", "/src/api"} {
		if !strings.Contains(page, want) {
			t.Fatalf("página sem %q", want)
		}
	}
	if strings.Contains(page, "alterações não commitadas") {
		t.Fatal("aviso do modelo antigo num arquivo do cofre")
	}

	req = &request.Request{Op: "run", File: "/src/api/.env.enc", ProjectRoot: "/src/api", Twin: "/cofre/github.com/voce/api/.env.enc"}
	b.Reset()
	_ = approveTmpl.Execute(&b, pageData(req, "x", "y"))
	if !strings.Contains(b.String(), "duas versões") || strings.Contains(b.String(), `class="danger"`) {
		t.Fatal("aviso de duas versões ausente")
	}
}
