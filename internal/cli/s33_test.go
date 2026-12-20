package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Doc 06 §33 (Exportar e recuperar, issue #24).

// T190, T191: one file of "A organizar" goes as the export of one file
// ("export"), named "A organizar · <file>" on the approval, and downloads as
// "<projeto>.<nome>.txt" without a zip; several files go in a zip whose
// names have no path of the vault: "A organizar/<nome>".
func TestExportOneFileAndOrganizeNames(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	const canary = "ENVGUARD_CANARY_export_org_51c2"
	rel, _, err := app.uploadStore(".env.prd", []byte("API_KEY="+canary+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	org := filepath.Join(app.VaultPath, filepath.FromSlash(rel))
	proj := writeEncFor(t, app, filepath.Join(tmp, "loja-api"), "DB="+canary+"2\n")

	var seen *request.Request
	var body []byte
	var header http.Header
	drive := func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		resp, b := download(t, client, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {"texto_puro"}, "entendo": {"sim"}})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("download = %d", resp.StatusCode)
		}
		body, header = b, resp.Header
	}
	app.ExportReleaser = func(cfg keystore.Config, cont release.Continuation) release.Releaser {
		inner := exportReleaserWith(t, testGrant, nil, drive)(cfg, cont)
		return fakeReleaser{fn: func(ctx context.Context, req *request.Request) (*release.Grant, error) {
			seen = req
			return inner.Release(ctx, req)
		}}
	}
	if _, err := app.exportFiles(context.Background(), opExport, []string{org}, originHome); err != nil {
		t.Fatal(err)
	}
	if seen == nil || seen.Op != opExport || seen.Project != "A organizar" || len(seen.Files) != 0 {
		t.Fatalf("pedido = %+v", seen)
	}
	cd := header.Get("Content-Disposition")
	if cd != `attachment; filename="A-organizar.env.prd.txt"` {
		t.Errorf("nome do arquivo de um arquivo só: %s", cd)
	}
	if bytes.HasPrefix(body, []byte("PK")) || !strings.Contains(string(body), "API_KEY="+canary) {
		t.Errorf("um arquivo saiu em zip ou sem o valor")
	}

	seen = nil
	if _, err := app.exportFiles(context.Background(), opExportAll, []string{proj, org}, originHome); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
		if strings.Contains(f.Name, app.VaultPath) || strings.Contains(f.Name, "a-organizar") {
			t.Errorf("caminho do cofre no zip: %s", f.Name)
		}
		rc, _ := f.Open()
		_, _ = io.Copy(io.Discard, rc)
		rc.Close()
	}
	if !names["A organizar/.env.prd"] || !names["loja-api/.env"] || len(names) != 2 {
		t.Fatalf("nomes no zip: %v", names)
	}
	if strings.Contains(out.String(), canary) {
		t.Fatal("valor no terminal")
	}
}

// T194 (doc 06 §33.5): the home tells the current key from the previous
// ones by the public key derived from the secret key; "anterior" is only a
// key this installation registered (recovery_created); "Apagar a chave
// anterior" never deletes the current one, the test installation's, a link
// or a file outside Downloads and the personal folder. T196: the result of
// a new key says the previous one still opens the history.
func TestPreviousRecoveryKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	downloads := filepath.Join(home, "Downloads")
	_ = os.MkdirAll(downloads, 0o700)
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	dev := mustDevice(t, app)
	first := filepath.Join(downloads, "recuperacao-envguard.txt")
	if _, err := app.writeRecovery(dev, first); err != nil {
		t.Fatal(err)
	}
	if got := mustDevice(t, app).Config.RecoveryFile; got != first {
		t.Fatalf("o dispositivo não guarda o caminho da chave: %q", got)
	}
	if st := app.homeStatus(); st.RecoveryFile != first || len(st.PreviousRecovery) != 0 {
		t.Fatalf("antes da chave nova: %q %v", st.RecoveryFile, st.PreviousRecovery)
	}
	msg, err := app.newRecoveryKey() // the vault is empty: no approval
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(downloads, "recuperacao-envguard-2.txt")
	if !strings.Contains(msg, "Chave anterior em "+first) || !strings.Contains(msg, "ainda abre as versões antigas guardadas no histórico") {
		t.Fatalf("resultado da chave nova: %s", msg)
	}

	// The test installation's key, in the personal folder: never registered here.
	testKey := filepath.Join(home, "recuperacao-envguard.txt")
	if _, err := writeRecoveryFile(testKey); err != nil {
		t.Fatal(err)
	}
	// A copy of the previous key whose comment claims to be the current one:
	// still the previous key (by the key inside).
	cur := mustDevice(t, app).Config.RecoveryRecipient
	firstData, _ := os.ReadFile(first)
	firstPub := recoveryPubsOf(first)[0]
	commented := filepath.Join(home, "recuperacao-envguard-3.txt")
	_ = os.WriteFile(commented, []byte(strings.ReplaceAll(string(firstData), firstPub, cur)), 0o600)
	// A link to the previous key, and a copy outside the two folders.
	link := filepath.Join(home, "recuperacao-envguard-4.txt")
	hasLink := os.Symlink(first, link) == nil
	sub := filepath.Join(downloads, "guardadas", "recuperacao-envguard.txt")
	_ = os.MkdirAll(filepath.Dir(sub), 0o700)
	_ = os.WriteFile(sub, firstData, 0o600)
	// A file with the current key and the previous one inside.
	mixed := filepath.Join(home, "recuperacao-envguard-5.txt")
	secondData, _ := os.ReadFile(second)
	_ = os.WriteFile(mixed, append(append([]byte{}, firstData...), secondData...), 0o600)

	st := app.homeStatus()
	if st.RecoveryFile != second {
		t.Fatalf("chave atual: %q", st.RecoveryFile)
	}
	prev := map[string]bool{}
	for _, p := range st.PreviousRecovery {
		prev[p] = true
	}
	if len(prev) != 2 || !prev[first] || !prev[commented] {
		t.Fatalf("anteriores: %v", st.PreviousRecovery)
	}
	out, err := app.recoveryPreviousDeleteFromHome()
	if err != nil || !strings.Contains(out, "Chave anterior apagada") {
		t.Fatalf("apagar: %q %v", out, err)
	}
	for _, p := range []string{first, commented} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s não foi apagada", p)
		}
	}
	for _, p := range []string{second, testKey, sub, mixed} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s foi apagado", p)
		}
	}
	if hasLink {
		if _, err := os.Lstat(link); err != nil {
			t.Error("o link foi apagado")
		}
	}
	if _, err := app.recoveryPreviousDeleteFromHome(); err == nil {
		t.Error("apagar de novo deveria dizer que não há chave anterior")
	}
	if st := app.homeStatus(); len(st.PreviousRecovery) != 0 || st.RecoveryFile != second {
		t.Fatalf("depois de apagar: %v %q", st.PreviousRecovery, st.RecoveryFile)
	}
}
