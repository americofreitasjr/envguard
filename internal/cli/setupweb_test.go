package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/totp"
)

var (
	csrfFieldRE = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)
	totpKeyRE   = regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`)
)

type browser struct {
	t *testing.T
	c *http.Client
}

func (b browser) get(u string) string {
	b.t.Helper()
	resp, err := b.c.Get(u)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

func (b browser) post(page, action string, form url.Values) string {
	b.t.Helper()
	m := csrfFieldRE.FindStringSubmatch(b.get(page))
	if m == nil {
		b.t.Fatal("csrf não encontrado")
	}
	form.Set("csrf", m[1])
	resp, err := b.c.PostForm(page+"/"+action, form)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// TestWebSetupTOTPThenRun configures the device on the setup page with an
// authenticator app, then approves `run` with a code; a reused code is refused.
func TestWebSetupTOTPThenRun(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	now := time.Unix(1_800_000_000, 0)
	app.Now = func() time.Time { return now }
	b := browser{t: t, c: &http.Client{Timeout: 10 * time.Second}}

	var secret string
	var wg sync.WaitGroup
	var approve func(page string)
	app.OpenBrowser = func(u string) error {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !strings.Contains(u, "/s/") {
				approve(u)
				return
			}
			b.post(u, "choose", url.Values{"method": {"totp"}})
			m := totpKeyRE.FindStringSubmatch(b.get(u))
			if m == nil {
				t.Error("chave do app ausente")
				return
			}
			secret = strings.ReplaceAll(m[1], " ", "")
			code, _ := totp.Code(secret, now)
			b.post(u, "totp", url.Values{"code": {code}})
			b.post(u, "vault", url.Values{"cofre": {"novo"}})
			b.post(u, "recovery", url.Values{"action": {"guardar"}, "lugar": {keySystem().Downloads()}})
			b.post(u, "recovery", url.Values{"action": {"finish"}, "nome": {"Notebook de teste"}})
		}()
		return nil
	}

	mustRun(t, app, 0, "setup")
	wg.Wait()
	dev, err := keystore.Load(app.DevicePath)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Config.Method != keystore.MethodTOTP || dev.Config.TOTPSecret != secret || dev.Config.RecoveryRecipient == "" {
		t.Fatalf("dispositivo inesperado: method=%s recovery=%q", dev.Config.Method, dev.Config.RecoveryRecipient)
	}
	if _, err := exec.LookPath("git"); err == nil {
		if n := loadComputerNames(app.VaultPath)[dev.Recipient()]; n != "Notebook de teste" {
			t.Fatalf("nome do computador no cofre = %q", n)
		}
	}
	rec := dev.Config.RecoveryFile
	if filepath.Dir(rec) != tmp {
		t.Fatalf("chave fora do lugar escolhido: %q", rec)
	}
	if info, err := os.Stat(rec); err != nil || (info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/') {
		t.Fatalf("chave de recuperação ausente ou aberta: %v", err)
	}
	if strings.Contains(out.String(), secret) {
		t.Fatal("chave do app impressa no terminal")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	found := false
	for _, ev := range events {
		if ev.Type == "setup" && ev.Fields["method"] == keystore.MethodTOTP {
			found = true
		}
		if strings.Contains(stringify(ev.Fields), secret) {
			t.Fatal("chave do app na auditoria")
		}
	}
	if !found {
		t.Fatal("evento setup ausente na auditoria")
	}

	canary := "EGCAN-00112233aabbccdd"
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte("API_KEY="+canary+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")

	var gotEnv []string
	app.Exec = func(argv, env []string) (int, error) { gotEnv = env; return 0, nil }
	code, _ := totp.Code(secret, now)
	approve = func(page string) {
		b.post(page, "approve", url.Values{"code": {code}})
	}
	mustRun(t, app, 0, "run", "--", "true")
	wg.Wait()
	if !strings.Contains(strings.Join(gotEnv, "\n"), "API_KEY="+canary) {
		t.Fatal("segredo não chegou ao processo")
	}

	// Same code again: already used (doc 06 §29.6, T160). It never approves
	// and spends no attempt, however many times it is sent; the request
	// ends with Negar (before §29.6, three tries ended in a denial).
	gotEnv = nil
	approve = func(page string) {
		for i := 0; i < 4; i++ {
			if body := b.post(page, "approve", url.Values{"code": {code}}); !strings.Contains(body, "Este código já foi usado.") {
				t.Errorf("tentativa %d com o código já usado: %s", i+1, body)
			}
		}
		b.post(page, "deny", url.Values{})
	}
	if got := app.Main([]string{"run", "--", "true"}); got == 0 || gotEnv != nil {
		t.Fatalf("código reutilizado foi aceito (exit %d)", got)
	}
	wg.Wait()

	// Next time step: a fresh code works.
	now = now.Add(totp.Period * time.Second)
	code, _ = totp.Code(secret, now)
	approve = func(page string) { b.post(page, "approve", url.Values{"code": {code}}) }
	mustRun(t, app, 0, "run", "--", "true")
	wg.Wait()
}

func stringify(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func TestWebSetupRefusesExistingDevice(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	app.OpenBrowser = func(string) error { t.Fatal("não deveria abrir o navegador"); return nil }
	mustRun(t, app, 1, "setup")
	if !strings.Contains(out.String(), "já está configurado") {
		t.Fatal("mensagem de dispositivo existente ausente")
	}
}

// TestHomeOpensSetupWhenNotConfigured: the Start menu shortcut runs `home`;
// on a computer not yet configured it opens the setup, like `envguard` alone.
func TestHomeOpensSetupWhenNotConfigured(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	app, _, errb := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	b := browser{t: t, c: &http.Client{Timeout: 10 * time.Second}}
	var page string
	app.OpenBrowser = func(u string) error {
		go func() {
			page = b.get(u)
			b.post(u, "cancel", url.Values{})
		}()
		return nil
	}
	if code := app.Main([]string{"app"}); code != 1 {
		t.Fatalf("home sem configuração: código %d (stderr: %s)", code, errb.String())
	}
	if !strings.Contains(page, "Configurar este computador") {
		t.Fatalf("home sem configuração não abriu a configuração:\n%s", page)
	}
}
