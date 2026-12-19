package cli

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

var testGrant = &release.Grant{Method: "oidc", Email: "dev@example.com"}

func decryptFile(t *testing.T, path string, id age.Identity) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	kvs, err := enc.DecryptAll(id)
	if err != nil {
		t.Fatalf("decrypt %s: %v", path, err)
	}
	out := map[string]string{}
	for _, kv := range kvs {
		out[kv.Key] = kv.Value
	}
	return out
}

func deviceIdentity(t *testing.T, app *App) *age.X25519Identity {
	t.Helper()
	dev, err := keystore.Load(app.DevicePath)
	if err != nil {
		t.Fatal(err)
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func countingReleaser(calls *int, err error) func(keystore.Config) release.Releaser {
	return func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(context.Context, *request.Request) (*release.Grant, error) {
			*calls++
			if err != nil {
				return nil, err
			}
			return testGrant, nil
		}}
	}
}

func assertNoCanaryInAudit(t *testing.T, app *App, canaries ...string) {
	t.Helper()
	data, _ := os.ReadFile(app.AuditPath)
	for _, c := range canaries {
		if strings.Contains(string(data), c) {
			t.Fatalf("auditoria contém valor canário")
		}
	}
}

// F2/F11: recovery key is created, included by init, and decrypts the project.
func TestRecoveryCreateAndInitIncludesIt(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	recFile := filepath.Join(tmp, "recovery.txt")
	mustRun(t, app, 0, "recovery", "create", "--out", recFile)
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(recFile); info.Mode().Perm() != 0o600 {
			t.Fatalf("recovery file mode = %v", info.Mode().Perm())
		}
	}
	mustRun(t, app, 1, "recovery", "create", "--out", filepath.Join(tmp, "other.txt"))

	canary := "ENVGUARD_CANARY_recovery_91f2"
	if err := os.WriteFile(".env", []byte("SECRET="+canary+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
	if strings.Contains(out.String(), "sem chave de recuperação") {
		t.Fatal("init warned about missing recovery key")
	}
	recID, err := loadIdentityFile(recFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := decryptFile(t, ".env.enc", recID); got["SECRET"] != canary {
		t.Fatal("recovery identity did not decrypt the value")
	}
	out.Reset()
	mustRun(t, app, 0, "recipients", "list")
	if !strings.Contains(out.String(), "(este computador)") || !strings.Contains(out.String(), "(recuperação)") {
		t.Fatalf("list output: %q", out.String())
	}
	assertNoCanaryInAudit(t, app, canary)
}

func TestRecipientsAddRemove(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_recips_4a1b"
	setupInit(t, tmp, app, canary)
	calls := 0
	app.Releaser = countingReleaser(&calls, nil)

	newID, _ := age.GenerateX25519Identity()
	pub := newID.Recipient().String()
	mustRun(t, app, 0, "recipients", "add", pub)
	if got := decryptFile(t, ".env.enc", newID); got["SECRET"] != canary {
		t.Fatal("new recipient cannot decrypt after add")
	}
	if got := decryptFile(t, ".env.enc", deviceIdentity(t, app)); got["SECRET"] != canary {
		t.Fatal("device lost access after add")
	}
	mustRun(t, app, 0, "recipients", "add", pub) // already present: nothing to do, no approval
	if calls != 1 {
		t.Fatalf("approvals = %d, want 1", calls)
	}

	mustRun(t, app, 0, "recipients", "remove", pub)
	data, _ := os.ReadFile(".env.enc")
	enc, _ := envfile.ParseEnc(data)
	if _, err := enc.DecryptAll(newID); err == nil {
		t.Fatal("removed recipient can still decrypt")
	}
	// The device is now the only recipient: removing it must be refused.
	mustRun(t, app, 1, "recipients", "remove", deviceIdentity(t, app).Recipient().String())
	assertNoCanaryInAudit(t, app, canary)
}

// F10: one approval re-encrypts several projects.
func TestRecipientsAddAllSingleApproval(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	for _, p := range []string{"proj-a", "proj-b/sub"} {
		dir := filepath.Join(tmp, "work", p)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		chdirTemp(t, dir)
		if err := os.WriteFile(".env.staging", []byte("K=v-"+p+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		mustRun(t, app, 0, "init", "--no-cofre", "--yes", ".env.staging")
	}
	chdirTemp(t, tmp)
	calls := 0
	app.Releaser = countingReleaser(&calls, nil)
	newID, _ := age.GenerateX25519Identity()
	mustRun(t, app, 0, "recipients", "add", newID.Recipient().String(), "--all", filepath.Join(tmp, "work"))
	if calls != 1 {
		t.Fatalf("approvals = %d, want 1", calls)
	}
	for _, p := range []string{"proj-a", "proj-b/sub"} {
		got := decryptFile(t, filepath.Join(tmp, "work", p, ".env.staging.enc"), newID)
		if got["K"] != "v-"+p {
			t.Fatalf("%s not re-encrypted", p)
		}
	}
}

func TestRecipientsDeniedLeavesFileUnchanged(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_denied_77")
	before, _ := os.ReadFile(".env.enc")
	calls := 0
	app.Releaser = countingReleaser(&calls, &release.DenyError{Reason: "teste"})
	newID, _ := age.GenerateX25519Identity()
	mustRun(t, app, 3, "recipients", "add", newID.Recipient().String())
	after, _ := os.ReadFile(".env.enc")
	if string(before) != string(after) {
		t.Fatal("file changed after denial")
	}
}

// ---------------------------------------------------------------- edit

var csrfInput = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

type editDriver func(t *testing.T, client *http.Client, base string)

// editReleaserWith runs the continuation on a local test server and lets drive act as the user.
func editReleaserWith(t *testing.T, drive editDriver) func(keystore.Config, release.Continuation) release.Releaser {
	return func(_ keystore.Config, cont release.Continuation) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			defer srv.Close()
			mount := func(pattern string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+pattern, h) }
			path, done, err := cont(ctx, testGrant, mount, "/e/x")
			if err != nil {
				return nil, err
			}
			drive(t, srv.Client(), srv.URL+path)
			return testGrant, <-done
		}}
	}
}

func getPage(t *testing.T, client *http.Client, u string) (string, string) {
	t.Helper()
	resp, err := client.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	m := csrfInput.FindStringSubmatch(string(body))
	if m == nil {
		t.Fatalf("csrf not found (status %d)", resp.StatusCode)
	}
	return string(body), m[1]
}

func post(t *testing.T, client *http.Client, u string, form url.Values) (int, string) {
	t.Helper()
	resp, err := client.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// T8 (F8): edit changes, deletes and adds variables; values never reach terminal or audit.
func TestEditSaveChangesAddDelete(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	c1 := "ENVGUARD_CANARY_edit_old_19ab"
	c2 := "ENVGUARD_CANARY_edit_new_77cd"
	c3 := "ENVGUARD_CANARY_edit_add_31ef"
	setupInit(t, tmp, app, c1) // SECRET=c1, OTHER=value
	app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		page, csrf := getPage(t, client, base)
		if !strings.Contains(page, `type="password"`) {
			t.Error("values are not masked by default")
		}
		// The only script allowed is the embedded one, by hash; no other script source.
		resp, err := client.Get(base)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		csp := resp.Header.Get("Content-Security-Policy")
		// Every script of the page is pinned by its hash: the editor's own and
		// the webui bundle (doc 06 §25.3); nothing else.
		scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(string(body), -1)
		if len(scripts) != 2 || strings.Count(string(body), "<script") != 2 {
			t.Fatalf("editor page has %d scripts", len(scripts))
		}
		for _, m := range scripts {
			sum := sha256.Sum256([]byte(m[1]))
			if !strings.Contains(csp, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
				t.Errorf("CSP does not pin a script of the editor: %s", csp)
			}
		}
		if strings.Count(csp, "'sha256-") != 2 || strings.Contains(csp, "unsafe-inline';") && strings.Contains(csp, "script-src 'unsafe") {
			t.Errorf("CSP: %s", csp)
		}
		if code, body := post(t, client, base+"/save", url.Values{"csrf": {"bad"}}); code != http.StatusForbidden {
			t.Errorf("bad csrf = %d %s", code, body)
		}
		form := url.Values{
			"csrf": {csrf},
			"o0":   {"SECRET"}, "k0": {"SECRET"}, "v0": {c1}, "d0": {"1"},
			"o1": {"OTHER"}, "k1": {"OTHER"}, "v1": {c2},
			"nk0": {"NEWK"}, "nv0": {c3},
		}
		if code, body := post(t, client, base+"/save", form); code != http.StatusOK || !strings.Contains(body, "salvas") {
			t.Errorf("save = %d %s", code, body)
		}
	})
	out.Reset()
	mustRun(t, app, 0, "edit")
	got := decryptFile(t, ".env.enc", deviceIdentity(t, app))
	if _, ok := got["SECRET"]; ok || got["OTHER"] != c2 || got["NEWK"] != c3 || len(got) != 2 {
		t.Fatalf("unexpected result: %d vars", len(got))
	}
	for _, c := range []string{c1, c2, c3} {
		if strings.Contains(out.String(), c) {
			t.Fatal("terminal output contains a value")
		}
	}
	assertNoCanaryInAudit(t, app, c1, c2, c3)
	events, _ := audit.ReadAll(app.AuditPath)
	for _, typ := range []string{"requested", "approved", "edited"} {
		if !hasType(events, typ) {
			t.Fatalf("audit missing %s", typ)
		}
	}
}

func TestEditCancelLeavesFileUnchanged(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_cancel_55")
	before, _ := os.ReadFile(".env.enc")
	app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		if code, _ := post(t, client, base+"/cancel", url.Values{"csrf": {csrf}}); code != http.StatusOK {
			t.Errorf("cancel = %d", code)
		}
		if code, _ := post(t, client, base+"/save", url.Values{"csrf": {csrf}}); code != http.StatusGone {
			t.Errorf("save after cancel = %d, want 410", code)
		}
	})
	mustRun(t, app, 0, "edit")
	after, _ := os.ReadFile(".env.enc")
	if string(before) != string(after) {
		t.Fatal("file changed after cancel")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if !hasType(events, "cancelled") {
		t.Fatal("audit missing cancelled")
	}
}

// T12 for edit: a concurrent change to the file is never overwritten.
func TestEditRefusesWhenFileChangedDuringEdit(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_race_88")
	app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		f, _ := os.OpenFile(filepath.Join(tmp, ".env.enc"), os.O_APPEND|os.O_WRONLY, 0)
		_, _ = f.WriteString("# alterado por outro processo\n")
		_ = f.Close()
		form := url.Values{"csrf": {csrf}, "o0": {"SECRET"}, "k0": {"SECRET"}, "v0": {"x"}, "o1": {"OTHER"}, "k1": {"OTHER"}, "v1": {"y"}}
		if _, body := post(t, client, base+"/save", form); !strings.Contains(body, "Não foi salvo") {
			t.Errorf("save body: %s", body)
		}
	})
	mustRun(t, app, 1, "edit")
	data, _ := os.ReadFile(".env.enc")
	if !strings.Contains(string(data), "# alterado por outro processo") {
		t.Fatal("concurrent change was overwritten")
	}
}

// Spike S7: with Google, setup turns on allow_missing_auth_time and warns (plan B).
func TestSetupGoogleAllowsMissingAuthTime(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	dev, err := keystore.Load(app.DevicePath)
	if err != nil {
		t.Fatal(err)
	}
	if !dev.Config.AllowMissingAuthTime || !strings.Contains(out.String(), "perfil logado no Google") {
		t.Fatal("Google setup did not enable allow_missing_auth_time with a warning")
	}
}

func TestSetupUsesEmbeddedClient(t *testing.T) {
	defer func(id, sec string) { DefaultClientID, DefaultClientSecret = id, sec }(DefaultClientID, DefaultClientSecret)

	// Without an embedded client, --email alone is refused.
	DefaultClientID, DefaultClientSecret = "", ""
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 2, "setup", "--email", "dev@example.com")
	if !strings.Contains(out.String(), "não traz o login oficial") {
		t.Fatalf("unexpected error: %q", out.String())
	}

	// With it, --email alone works and stores the embedded client.
	DefaultClientID, DefaultClientSecret = "embedded-id.apps.googleusercontent.com", "embedded-secret"
	tmp = t.TempDir()
	app, out, _ = newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--email", "dev@example.com")
	dev, err := keystore.Load(app.DevicePath)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Config.ClientID != DefaultClientID || dev.Config.ClientSecret != DefaultClientSecret {
		t.Fatal("embedded client not stored")
	}
	if strings.Contains(out.String(), "embedded-secret") {
		t.Fatal("client secret printed")
	}

	// A custom issuer never falls back to the embedded Google client.
	tmp = t.TempDir()
	app, _, _ = newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 2, "setup", "--email", "dev@example.com", "--issuer", "https://idp.example.com")

	// An explicit client wins over the embedded one.
	tmp = t.TempDir()
	app, _, _ = newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--email", "dev@example.com", "--client-id", "own", "--client-secret", "own-s")
	dev, err = keystore.Load(app.DevicePath)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Config.ClientID != "own" {
		t.Fatal("explicit client not used")
	}
}

// T118 (doc 06 §27.4, process): Editar from the home with a name opens the
// editor at that variable; the name goes from the home to the editor inside
// the process, never through the editor page.
func TestEditFromHomeOpensAtKey(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_edit_key_5a1c") // SECRET, OTHER
	enc, _ := filepath.Abs(".env.enc")
	seen := false
	app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		seen = true
		page, csrf := getPage(t, client, base)
		if !strings.Contains(page, `aria-label="Valor de OTHER" autofocus>`) || strings.Count(page, " autofocus") != 1 {
			t.Error("o editor não abriu na variável escolhida")
		}
		post(t, client, base+"/cancel", url.Values{"csrf": {csrf}})
	})
	err := app.editFromHome(homepage.EditTarget(enc, "OTHER"))
	if !seen {
		t.Fatalf("o editor não abriu: %v", err)
	}
}
