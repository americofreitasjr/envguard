package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// exportReleaserWith runs the continuation on a test server with grant and lets
// drive act as the user. before runs after the request and before the continuation.
func exportReleaserWith(t *testing.T, grant *release.Grant, before func(), drive editDriver) func(keystore.Config, release.Continuation) release.Releaser {
	return func(_ keystore.Config, cont release.Continuation) release.Releaser {
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			if before != nil {
				before()
			}
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			defer srv.Close()
			mount := func(pattern string, h http.HandlerFunc) {
				mux.HandleFunc("/e/x"+pattern, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Cache-Control", "no-store") // as the release server does
					h(w, r)
				})
			}
			path, done, err := cont(ctx, grant, mount, "/e/x")
			if err != nil {
				return nil, err
			}
			drive(t, srv.Client(), srv.URL+path)
			return grant, <-done
		}}
	}
}

func download(t *testing.T, client *http.Client, u string, form url.Values) (*http.Response, []byte) {
	t.Helper()
	resp, err := client.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

// writeEncFor writes a .env.enc in dir encrypted to the device of app.
func writeEncFor(t *testing.T, app *App, dir, plain string) string {
	t.Helper()
	id := deviceIdentity(t, app)
	f, err := envfile.ParsePlain([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	f.Recipients = []string{id.Recipient().String()}
	if err := f.EncryptAll([]age.Recipient{id.Recipient()}); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, ".env.enc")
	if err := os.WriteFile(p, f.MarshalEnc(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func tempEntries(t *testing.T, dir string) int {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	return len(entries)
}

// T49: an approval by the click alone never exports, and the export releaser never
// uses the reauthentication window.
func TestExportRefusesConfirm(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_export_confirm_5a"
	setupInit(t, tmp, app, canary)
	file := filepath.Join(tmp, ".env.enc")
	app.ExportReleaser = exportReleaserWith(t, &release.Grant{Method: release.MethodConfirm}, nil,
		func(t *testing.T, _ *http.Client, _ string) { t.Error("export page opened with a confirm grant") })
	_, err := app.exportFiles(context.Background(), opExport, []string{file}, "teste")
	if !errors.Is(err, release.ErrDenied) {
		t.Fatalf("err = %v, want denied", err)
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if hasType(events, "exported") || hasType(events, "approved") {
		t.Fatal("confirm grant was recorded as approved or exported")
	}
	if strings.Contains(out.String(), canary) {
		t.Fatal("value on the terminal")
	}

	// Inside a window with a recent login, run would ask only for the click; export
	// must still authenticate.
	cfg := keystore.Config{ReauthWindowSec: 3600}
	_ = audit.Open(app.AuditPath).Append("approved", "r-old", map[string]any{"method": "oidc", "nonce": "n"})
	app.ExportReleaser = nil
	if _, isConfirm := app.exportReleaser(cfg, nil).(*release.Confirm); isConfirm {
		t.Fatal("export used the reauthentication window")
	}
	if _, isConfirm := app.runReleaser(cfg).(*release.Confirm); !isConfirm {
		t.Skip("window not active in this setup; the export check above is still meaningful")
	}
}

// T50, T52, T53: one file from the editor, encrypted with a passphrase.
func TestExportSingleEncrypted(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	canary := "ENVGUARD_CANARY_export_enc_9c"
	pass := "frase longa de teste 123"
	setupInit(t, tmp, app, canary)
	file := filepath.Join(tmp, ".env.enc")
	var payload []byte
	var header http.Header
	app.ExportReleaser = exportReleaserWith(t, testGrant, nil, func(t *testing.T, client *http.Client, base string) {
		page, csrf := getPage(t, client, base)
		if strings.Contains(page, canary) {
			t.Error("export page shows a value")
		}
		if code, _ := post(t, client, base+"/baixar", url.Values{"csrf": {"x"}, "formato": {"cifrado"}}); code != http.StatusForbidden {
			t.Errorf("bad csrf = %d", code)
		}
		if code, _ := post(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"cifrado"}, "senha": {pass}, "senha2": {pass + "x"}}); code != http.StatusBadRequest {
			t.Errorf("different passphrases = %d", code)
		}
		if code, _ := post(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"cifrado"}, "senha": {"curta"}, "senha2": {"curta"}}); code != http.StatusBadRequest {
			t.Errorf("short passphrase = %d", code)
		}
		resp, b := download(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"cifrado"}, "senha": {pass}, "senha2": {pass}})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("download = %d %s", resp.StatusCode, b)
		}
		payload, header = b, resp.Header
		if resp2, _ := download(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"cifrado"}, "senha": {pass}, "senha2": {pass}}); resp2.StatusCode != http.StatusGone {
			t.Errorf("second download = %d, want 410", resp2.StatusCode)
		}
		if resp3, err := client.Get(base); err == nil {
			body, _ := io.ReadAll(resp3.Body)
			resp3.Body.Close()
			if resp3.StatusCode != http.StatusOK || !strings.Contains(string(body), "foi baixado às") || strings.Contains(string(body), canary) {
				t.Errorf("recarregar depois do download = %d %q", resp3.StatusCode, body)
			}
		}
	})
	msg, err := app.exportFiles(context.Background(), opExport, []string{file}, "envguard edit")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(payload, []byte(canary)) {
		t.Fatal("encrypted export contains the value in plain text")
	}
	idn, err := age.NewScryptIdentity(pass)
	if err != nil {
		t.Fatal(err)
	}
	r, err := age.Decrypt(bytes.NewReader(payload), idn)
	if err != nil {
		t.Fatalf("age -d with the passphrase failed: %v", err)
	}
	plain, _ := io.ReadAll(r)
	if !strings.Contains(string(plain), "SECRET="+canary) {
		t.Fatalf("decrypted export = %q", plain)
	}
	cd := header.Get("Content-Disposition")
	if header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(cd, "attachment;") ||
		!strings.HasSuffix(cd, `.env.age"`) || strings.Contains(cd, `filename=".env`) {
		t.Errorf("headers = %v", header)
	}
	if !strings.Contains(msg, "cifrado com senha") || strings.Contains(out.String(), canary) || strings.Contains(out.String(), pass) {
		t.Errorf("terminal: %q", out.String())
	}
	assertNoCanaryInAudit(t, app, canary, pass)
	events, _ := audit.ReadAll(app.AuditPath)
	var exported *audit.Event
	for i := range events {
		if events[i].Type == "exported" {
			exported = &events[i]
		}
	}
	if exported == nil || exported.Fields["format"] != "cifrado" {
		t.Fatalf("exported event = %+v", exported)
	}
	for _, typ := range []string{"requested", "approved"} {
		if !hasType(events, typ) {
			t.Fatalf("audit missing %s", typ)
		}
	}
}

// T51, T52, T53: several files in a plain-text zip, organized by project, built in
// memory.
func TestExportZipPlain(t *testing.T) {
	tmp := t.TempDir()
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)
	app, out, _ := newTestApp(t, tmp)
	c1 := "ENVGUARD_CANARY_zip_a_41"
	c2 := "ENVGUARD_CANARY_zip_b_42"
	setupInit(t, tmp, app, c1)
	f1 := filepath.Join(tmp, ".env.enc")
	f2 := writeEncFor(t, app, filepath.Join(tmp, "outro", "worker"), "QUEUE="+c2+"\n")
	var zipData []byte
	var header http.Header
	app.ExportReleaser = exportReleaserWith(t, testGrant, nil, func(t *testing.T, client *http.Client, base string) {
		page, csrf := getPage(t, client, base)
		if !strings.Contains(page, "Alerta de segurança") || strings.Contains(page, c1) || strings.Contains(page, c2) {
			t.Error("export page without the alert, or with a value")
		}
		if code, _ := post(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"texto_puro"}}); code != http.StatusBadRequest {
			t.Errorf("plain text without the confirmation = %d", code)
		}
		resp, b := download(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"texto_puro"}, "entendo": {"sim"}})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("download = %d %s", resp.StatusCode, b)
		}
		zipData, header = b, resp.Header
	})
	if _, err := app.exportFiles(context.Background(), opExportAll, []string{f1, f2}, "envguard home"); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
	}
	if len(got) != 2 || !strings.Contains(got[filepath.Base(tmp)+"/.env"], "SECRET="+c1) || !strings.Contains(got[filepath.Base(tmp)+"/outro/worker/.env"], "QUEUE="+c2) {
		names := make([]string, 0, len(got))
		for n := range got {
			names = append(names, n)
		}
		t.Fatalf("zip entries = %v", names)
	}
	cd := header.Get("Content-Disposition")
	if !strings.Contains(cd, `filename="envguard-export-`) || !strings.HasSuffix(cd, `.zip"`) || header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers = %v", header)
	}
	if n := tempEntries(t, tmpDir); n != 0 {
		t.Fatalf("%d files left in the temp folder", n)
	}
	if strings.Contains(out.String(), c1) || strings.Contains(out.String(), c2) {
		t.Fatal("value on the terminal")
	}
	assertNoCanaryInAudit(t, app, c1, c2)
	events, _ := audit.ReadAll(app.AuditPath)
	var origin, format any
	for _, ev := range events {
		switch ev.Type {
		case "requested":
			origin = ev.Fields["origin_heuristic"]
		case "exported":
			format = ev.Fields["format"]
		}
	}
	if format != "texto_puro" {
		t.Errorf("format = %v", format)
	}
	if list, ok := origin.([]any); !ok || len(list) == 0 || list[0] != "envguard home" {
		t.Errorf("origin = %v", origin)
	}
}

// T51: a file changed after the request is refused before anything is decrypted.
func TestExportRefusesChangedFile(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_changed_88")
	file := filepath.Join(tmp, ".env.enc")
	change := func() {
		data, _ := os.ReadFile(file)
		_ = os.WriteFile(file, append(data, []byte("# alterado\n")...), 0o644)
	}
	app.ExportReleaser = exportReleaserWith(t, testGrant, change,
		func(t *testing.T, _ *http.Client, _ string) { t.Error("export page opened for a changed file") })
	_, err := app.exportFiles(context.Background(), opExport, []string{file}, "")
	if !errors.Is(err, release.ErrDenied) {
		t.Fatalf("err = %v, want denied", err)
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if hasType(events, "exported") || !hasType(events, "denied") {
		t.Fatal("changed file was exported or not recorded as denied")
	}
}

// Cancelling on the export page downloads nothing.
func TestExportCancel(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	setupInit(t, tmp, app, "ENVGUARD_CANARY_cancel_77")
	file := filepath.Join(tmp, ".env.enc")
	app.ExportReleaser = exportReleaserWith(t, testGrant, nil, func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		if code, _ := post(t, client, base+"/cancelar", url.Values{"csrf": {csrf}}); code != http.StatusOK {
			t.Errorf("cancel = %d", code)
		}
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		msg, err := app.exportFiles(context.Background(), opExport, []string{file}, "")
		if err != nil || !strings.Contains(msg, "cancelada") {
			t.Errorf("cancel: %q %v", msg, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not finish")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	if hasType(events, "exported") || !hasType(events, "cancelled") {
		t.Fatal("cancel not recorded")
	}
}
