package cli

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T213 (doc 06 §37): run with a file that sets PATH says so in the terminal,
// puts the names in the request (and so in the hash and the audit), and
// never shows the value.
func TestT213RunSystemVars(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "/opt/CANARY_PATH_9f"
	if err := os.WriteFile(".env", []byte("PATH="+canary+"\nAPI_KEY=CANARY_KEY_9f\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
	var req *request.Request
	captureRequests(app, &req)
	mustRun(t, app, 0, "run", "--", "cmd")
	if req == nil || !reflect.DeepEqual(req.SystemVars, []string{"PATH"}) {
		t.Fatalf("pedido sem PATH: %+v", req)
	}
	if !strings.Contains(out.String(), "EnvGuard: .env.enc troca PATH do terminal; o comando vai usar o valor do arquivo.") {
		t.Fatalf("terminal sem o aviso: %s", out.String())
	}
	auditData, _ := os.ReadFile(app.AuditPath)
	if !strings.Contains(string(auditData), `"system_vars":["PATH"]`) {
		t.Fatal("auditoria sem system_vars")
	}
	if strings.Contains(out.String()+string(auditData), "CANARY_") {
		t.Fatal("valor na saída ou na auditoria")
	}

	if err := os.WriteFile(".env", []byte("API_KEY=CANARY_KEY_2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(".env.enc")
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
	out.Reset()
	mustRun(t, app, 0, "run", "--", "cmd")
	if req.SystemVars != nil || strings.Contains(out.String(), "do terminal") {
		t.Fatal("aviso sem variável do sistema")
	}
}
