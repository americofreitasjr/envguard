package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
)

func setupDevice(t *testing.T, tmp string, app *App) {
	t.Helper()
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "test-client", "--client-secret", "secret", "--email", "dev@example.com")
}

// Without .env, init offers the template, keeps it and records it in the audit.
func TestInitFromTemplate(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupDevice(t, tmp, app)
	tpl := "DB_URL=postgres://exemplo\nAPI_KEY=troque-me\n"
	if err := os.WriteFile(".env.sample", []byte("X=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".env.example", []byte(tpl), 0o644); err != nil {
		t.Fatal(err)
	}
	app.Stdin = strings.NewReader("s\n")
	out.Reset()
	mustRun(t, app, 0, "init", "--no-cofre")
	if !strings.Contains(out.String(), "a partir de .env.example") || !strings.Contains(out.String(), "envguard edit") {
		t.Fatalf("saída: %q", out.String())
	}
	got := decryptFile(t, ".env.enc", deviceIdentity(t, app))
	if got["DB_URL"] != "postgres://exemplo" || got["API_KEY"] != "troque-me" || len(got) != 2 {
		t.Fatalf("variáveis: %v", got)
	}
	if b, err := os.ReadFile(".env.example"); err != nil || string(b) != tpl {
		t.Fatal("o modelo foi alterado ou apagado")
	}
	if _, err := os.Stat(".env"); err == nil {
		t.Fatal("init criou um .env em texto puro")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	found := false
	for _, ev := range events {
		if ev.Type == "init" && strings.HasSuffix(ev.Fields["template"].(string), ".env.example") {
			found = true
		}
	}
	if !found {
		t.Fatal("auditoria sem o modelo usado")
	}
}

func TestInitTemplateRefused(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupDevice(t, tmp, app)
	_ = os.WriteFile(".env.template", []byte("A=1\n"), 0o644)
	app.Stdin = strings.NewReader("n\n")
	mustRun(t, app, 1, "init", "--no-cofre")
	if _, err := os.Stat(".env.enc"); err == nil {
		t.Fatal(".env.enc criado sem confirmação")
	}
	if !strings.Contains(out.String(), "Nada foi criado") {
		t.Fatalf("saída: %q", out.String())
	}
}

func TestInitNoEnvNoTemplate(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	setupDevice(t, tmp, app)
	mustRun(t, app, 1, "init", "--no-cofre")
	if !strings.Contains(out.String(), ".env.example") {
		t.Fatalf("erro sem sugerir modelos: %q", out.String())
	}
	// An explicit file never falls back to a template.
	_ = os.WriteFile(".env.example", []byte("A=1\n"), 0o644)
	mustRun(t, app, 1, "init", "--no-cofre", ".env.prod")
	if _, err := os.Stat(".env.prod.enc"); err == nil {
		t.Fatal("arquivo explícito caiu no modelo")
	}
}
