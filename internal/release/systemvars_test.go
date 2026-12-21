package release

import (
	"bytes"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T213 (page, doc 06 §37): the approval says which variables of the system
// the file replaces; nothing when it replaces none.
func TestT213ApprovePageSystemVars(t *testing.T) {
	req := &request.Request{Op: "run", File: "/cofre/local/api/prd.env.enc", Vault: "local/api/prd.env.enc", Tag: "prd", Argv: []string{"tsx", "watch"},
		SystemVars: []string{"PATH", "NODE_OPTIONS"}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "Este arquivo troca <code>PATH</code>, <code>NODE_OPTIONS</code> do terminal.") {
		t.Fatal("página sem o aviso das variáveis do sistema")
	}
	req.SystemVars = nil
	b.Reset()
	_ = approveTmpl.Execute(&b, pageData(req, "x", "y"))
	if strings.Contains(b.String(), "do terminal.</b>") {
		t.Fatal("aviso sem variável do sistema")
	}
}
