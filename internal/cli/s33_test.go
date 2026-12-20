package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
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
