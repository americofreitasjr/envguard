package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// captureRequests approves every run and keeps the last request.
func captureRequests(app *App, last **request.Request) {
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			*last = req
			return &release.Grant{Method: "oidc", Subject: "s", Email: "dev@example.com", AuthTime: time.Now()}, nil
		}}
	}
	app.Exec = func(argv, env []string) (int, error) { return 0, nil }
}

// T97: run and edit without a tag use the marked default; without one, the
// .env.enc; without both, the error with the hint; run <tag> and -f win.
// T99: the change is in the audit and the next approval shows the alert; with
// no change, no alert.
func TestRunDefault(t *testing.T) {
	app, tmp := tagProject(t)
	var req *request.Request
	captureRequests(app, &req)
	out := app.Stdout.(interface{ String() string })

	mustRun(t, app, 1, "run", "--", "cmd")
	if req != nil || !strings.Contains(out.String(), "marque um ambiente padrão no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Usar como ambiente padrão") {
		t.Fatal("sem padrão e sem .env.enc: deveria sugerir marcar um padrão")
	}

	msg, err := app.setDefault(tmp, "prd.env.enc")
	if err != nil || !strings.Contains(msg, "prd.env.enc agora é o ambiente padrão") {
		t.Fatalf("marcar padrão: %q %v", msg, err)
	}
	if _, err := app.setDefault(tmp, "nao-existe.env.enc"); err == nil {
		t.Fatal("padrão de arquivo de fora aceito")
	}
	mustRun(t, app, 0, "run", "--", "cmd")
	if filepath.Base(req.File) != "prd.env.enc" || !req.Default || !req.ByDefault || req.DefaultWas != "" {
		t.Fatalf("run sem tag: %s default=%v por padrão=%v antes=%q", req.File, req.Default, req.ByDefault, req.DefaultWas)
	}
	mustRun(t, app, 0, "run", "dev", "--", "cmd")
	if filepath.Base(req.File) != "dev.env.enc" || req.Default || req.ByDefault {
		t.Fatal("run dev deveria vencer o padrão, sem selo")
	}
	mustRun(t, app, 0, "run", "-f", "dev.env.enc", "--", "cmd")
	if filepath.Base(req.File) != "dev.env.enc" || req.ByDefault {
		t.Fatal("-f deveria vencer o padrão")
	}
	mustRun(t, app, 0, "run", "prd", "--", "cmd")
	if !req.Default || req.ByDefault {
		t.Fatal("run prd usa o padrão: selo sim, escolha pelo padrão não")
	}

	// T99: the change is audited; the next run without a tag shows the alert,
	// the one after it does not.
	if _, err := app.setDefault(tmp, "dev.env.enc"); err != nil {
		t.Fatal(err)
	}
	auditData, _ := os.ReadFile(app.AuditPath)
	if !strings.Contains(string(auditData), `"from":"prd.env.enc"`) || !strings.Contains(string(auditData), `"to":"dev.env.enc"`) || !strings.Contains(string(auditData), `"default_folder"`) {
		t.Fatal("troca de padrão fora da auditoria")
	}
	mustRun(t, app, 0, "run", "--", "cmd")
	if filepath.Base(req.File) != "dev.env.enc" || req.DefaultWas != "prd.env.enc" {
		t.Fatalf("alerta de troca: %s antes=%q", req.File, req.DefaultWas)
	}
	mustRun(t, app, 0, "run", "--", "cmd")
	if req.DefaultWas != "" {
		t.Fatal("alerta sem troca")
	}

	// T98: padroes.json has names only, readable by the user only.
	data, err := os.ReadFile(app.defaultsPath())
	if err != nil || !strings.Contains(string(data), `"dev.env.enc"`) || strings.Contains(string(data), "CANARY") || strings.Contains(string(data), "envguard:v1:") {
		t.Fatalf("padroes.json: %s %v", data, err)
	}
	if info, _ := os.Stat(app.defaultsPath()); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("padroes.json com permissão %v", info.Mode().Perm())
	}

	// A default whose file is gone is ignored, with a warning; then .env.enc.
	if err := os.Rename(filepath.Join(tmp, "dev.env.enc"), filepath.Join(tmp, "dev-old.env.enc")); err != nil {
		t.Fatal(err)
	}
	req = nil
	mustRun(t, app, 1, "run", "--", "cmd")
	if req != nil || !strings.Contains(out.String(), "padrão desta pasta (dev.env.enc) não existe mais") {
		t.Fatal("padrão inexistente deveria ser ignorado com aviso")
	}
	if fd := app.homeDefault(tmp); !fd.Stale || fd.Marked != "dev.env.enc" {
		t.Fatalf("home sem o aviso do padrão inexistente: %+v", fd)
	}
	_ = os.WriteFile(".env", []byte("SECRET=CANARY_BASE_3\n"), 0o600)
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
	mustRun(t, app, 0, "run", "--", "cmd")
	if filepath.Base(req.File) != ".env.enc" || !req.Default {
		t.Fatalf("sem padrão válido, o .env.enc com selo: %s %v", req.File, req.Default)
	}
	if strings.Contains(out.String(), "CANARY_") {
		t.Fatal("valor na saída")
	}
}

// T97 (edit): edit without a tag picks the same file as run.
func TestEditDefaultPick(t *testing.T) {
	app, tmp := tagProject(t)
	if _, err := app.setDefault(tmp, "prd.env.enc"); err != nil {
		t.Fatal(err)
	}
	got, byDefault, err := app.pickEnc(".env.enc", "", false, "edit")
	if err != nil || filepath.Base(got.Path) != "prd.env.enc" || !byDefault {
		t.Fatalf("edit sem tag: %s %v %v", got.Path, byDefault, err)
	}
	if _, _, err := app.pickEnc("dev.env.enc", "", true, "edit"); err != nil {
		t.Fatal(err)
	}
}
