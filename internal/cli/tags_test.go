package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// tagProject protects dev.env and prd.env in the project, as an upload of the
// two would (doc 06 §15.1).
func tagProject(t *testing.T) (*App, string) {
	t.Helper()
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	if _, err := exec.LookPath("git"); err == nil {
		_ = exec.Command("git", "init", "-q", tmp).Run()
	}
	mustRun(t, app, 0, "setup", "--client-id", "test-client", "--client-secret", "secret", "--email", "dev@example.com")
	for name, v := range map[string]string{"dev.env": "CANARY_DEV_1", "prd.env": "CANARY_PRD_2"} {
		if err := os.WriteFile(name, []byte("SECRET="+v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustRun(t, app, 0, "init", "--no-cofre", "--yes", "dev.env")
	mustRun(t, app, 0, "init", "--no-cofre", "--yes", "prd.env")
	return app, tmp
}

type runSeen struct {
	file, tag string
	env       []string
}

func runCapture(app *App, seen *runSeen) {
	app.Releaser = func(cfg keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			seen.file, seen.tag = req.File, req.Tag
			return &release.Grant{Method: "oidc", Subject: "s", Email: "dev@example.com", AuthTime: time.Now()}, nil
		}}
	}
	app.Exec = func(argv, env []string) (int, error) {
		seen.env = append([]string(nil), env...)
		return 0, nil
	}
}

// T69 (CLI): the name is kept, the tag comes from the name; a tag already used
// in the project, or an invalid one, is refused.
func TestInitTags(t *testing.T) {
	app, tmp := tagProject(t)
	for name, tag := range map[string]string{"dev.env.enc": "dev", "prd.env.enc": "prd"} {
		data, err := os.ReadFile(filepath.Join(tmp, name))
		if err != nil {
			t.Fatalf("%s não foi criado com o nome original: %v", name, err)
		}
		if !strings.Contains(string(data), "# envguard:tag "+tag+"\n") {
			t.Fatalf("%s sem a tag %s", name, tag)
		}
	}
	if gi, _ := os.ReadFile(filepath.Join(tmp, ".gitignore")); !strings.Contains(string(gi), "\ndev.env\n") || !strings.Contains(string(gi), "\nprd.env\n") {
		t.Fatalf(".gitignore sem o nome de origem:\n%s", gi)
	}
	_ = os.WriteFile("outro.env", []byte("A=1\n"), 0o600)
	mustRun(t, app, 1, "init", "--no-cofre", "--yes", "--tag", "DEV", "outro.env")
	mustRun(t, app, 2, "init", "--no-cofre", "--yes", "--tag", "a b", "outro.env")
	mustRun(t, app, 0, "init", "--no-cofre", "--yes", "--tag", "cliente-x", "outro.env")
	data, _ := os.ReadFile("outro.env.enc")
	if !strings.Contains(string(data), "# envguard:tag cliente-x\n") {
		t.Fatal("tag escolhida não gravada")
	}
}

// T71: run dev uses the file tagged dev; no file or two files with the tag is
// an error that lists the options; run without a tag never picks on its own.
func TestRunByTag(t *testing.T) {
	app, tmp := tagProject(t)
	var seen runSeen
	runCapture(app, &seen)
	out := app.Stdout.(interface{ String() string })

	mustRun(t, app, 0, "run", "prd", "--", "cmd")
	if filepath.Base(seen.file) != "prd.env.enc" || seen.tag != "prd" || !envContains(seen.env, "SECRET", "CANARY_PRD_2") {
		t.Fatalf("run prd usou %s (tag %q)", seen.file, seen.tag)
	}
	mustRun(t, app, 0, "run", "DEV", "--", "cmd")
	if filepath.Base(seen.file) != "dev.env.enc" || !envContains(seen.env, "SECRET", "CANARY_DEV_1") {
		t.Fatalf("run dev usou %s", seen.file)
	}

	seen = runSeen{}
	mustRun(t, app, 1, "run", "hml", "--", "cmd")
	if !strings.Contains(out.String(), "este projeto tem: dev, prd") || seen.file != "" {
		t.Fatal("tag ausente sem a lista de tags")
	}
	mustRun(t, app, 1, "run", "--", "cmd")
	if !strings.Contains(out.String(), "envguard run <ambiente>") || seen.file != "" {
		t.Fatal("run sem tag escolheu sozinho ou não sugeriu a tag")
	}
	mustRun(t, app, 2, "run", "dev", "-f", "dev.env.enc", "--", "cmd")
	mustRun(t, app, 1, "run", "a.b", "--", "cmd") // neither an environment nor a project
	mustRun(t, app, 0, "run", "-f", "prd.env.enc", "--", "cmd")

	// Two files with the same tag: error with both names.
	p := filepath.Join(tmp, "prd.env.enc")
	data, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(data), "# envguard:tag prd", "# envguard:tag dev", 1)), 0o644)
	seen = runSeen{}
	mustRun(t, app, 1, "run", "dev", "--", "cmd")
	if !strings.Contains(out.String(), "dev.env.enc, prd.env.enc") || seen.file != "" {
		t.Fatal("tag repetida sem erro claro")
	}
	if strings.Contains(out.String(), "CANARY_") {
		t.Fatal("valor na saída")
	}
}

// T72: a tag changed by hand in the file is the tag the request carries, so
// the approval page shows the file and tag actually used (R28).
func TestRunTagHandEdited(t *testing.T) {
	app, tmp := tagProject(t)
	var seen runSeen
	runCapture(app, &seen)
	p := filepath.Join(tmp, "prd.env.enc")
	data, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(data), "# envguard:tag prd", "# envguard:tag hml", 1)), 0o644)
	mustRun(t, app, 0, "run", "hml", "--", "cmd")
	if filepath.Base(seen.file) != "prd.env.enc" || seen.tag != "hml" {
		t.Fatalf("pedido com arquivo %s e tag %q", seen.file, seen.tag)
	}
}
