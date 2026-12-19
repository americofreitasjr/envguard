package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// linkedTemp makes the temporary folders of the test be reached by a
// symbolic link, as /var -> /private/var on macOS: os.Getwd and the paths
// the test builds use the link, git and EvalSymlinks give the resolved one.
func linkedTemp(t *testing.T) {
	t.Helper()
	// Before any t.TempDir: the test's temporary folder is made once, under
	// TMPDIR, on the first call.
	base, err := os.MkdirTemp("", "envguard-link")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	real, link := filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("sem link simbólico: %v", err)
	}
	t.Setenv("TMPDIR", link)
	t.Setenv("TMP", link) // Windows: os.TempDir reads TMP and TEMP
	t.Setenv("TEMP", link)
	if d := t.TempDir(); !strings.HasPrefix(d, link) {
		t.Fatalf("a pasta temporária não passa pelo link: %s", d)
	}
}

// A project reached by a link: run in a subfolder without files of its own
// uses the files of the project folder, with the "padrão" mark, with and
// without -f (release v0.5.0-rc.8 no macOS).
func TestRunFromSubfolderThroughLink(t *testing.T) {
	linkedTemp(t)
	canary := "EGCAN-lnk00aa11bb22cc"
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET="+canary+"\n")
	mustRun(t, app, 0, "init", "--yes")
	deep := filepath.Join(tmp, "src", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	chdirTemp(t, deep)
	app.Getwd = func() (string, error) { return deep, nil }
	got, env := captureRun(app)
	mustRun(t, app, 0, "run", "--", "node")
	if !envContains(*env, "SECRET", canary) || !got.Default {
		t.Fatalf("a subpasta pelo link não usou o arquivo padrão do projeto: %+v", got)
	}
	_, env = captureRun(app)
	mustRun(t, app, 0, "run", "-f", ".env.enc", "--", "node")
	if !envContains(*env, "SECRET", canary) {
		t.Fatal("run -f na subpasta pelo link não usou o arquivo do projeto")
	}
}

// The name of a vault file that does not exist yet, reached by a link, is
// still inside the vault.
func TestZipPathThroughLink(t *testing.T) {
	linkedTemp(t)
	app, _ := vaultProject(t, "", "SECRET=EGCAN-lnkzip00aa\n")
	mustRun(t, app, 0, "init", "--yes", "--nome", "loja-api")
	if zp := app.zipPath(filepath.Join(app.VaultPath, "github.com", "voce", "api", "web", ".env.enc")); zp != "api/web/.env" {
		t.Fatalf("zipPath = %q", zp)
	}
}

// The uninstall lists a folder reached by a link once, in the form the
// person used, also when only the audit remembers it.
func TestUninstallListsLinkedFolderOnce(t *testing.T) {
	linkedTemp(t)
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-lnkun00aa\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	gone := t.TempDir()
	gitT(t, gone, "init", "-q")
	app.installHookIfMissing(gone)
	_ = audit.Open(app.AuditPath).Append("init", "", map[string]any{"project": gone})
	v := newHomeUninstall(app).view([]string{tmp})
	var gotGone, gotTmp int
	for _, c := range v.Projects {
		switch {
		case samePath(c.Dir, gone):
			gotGone++
			if c.Dir != gone {
				t.Errorf("pasta mostrada pelo caminho resolvido: %s", c.Dir)
			}
		case samePath(c.Dir, tmp):
			gotTmp++
		}
	}
	if gotGone != 1 || gotTmp != 1 {
		t.Fatalf("cada pasta deve aparecer uma vez: %+v", v.Projects)
	}
}

// Revisão da correção do macOS: uma pasta de fora (O) com um link para dentro
// do projeto (O/l -> P/a/b). Subir pelo caminho literal a partir de O/l/c não
// pode parar em O e usar os arquivos de outra pasta como se fossem deste
// projeto.
func TestFilesDirNeverLeavesProjectThroughLink(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET=EGCAN-lnkout1122\n")
	mustRun(t, app, 0, "init", "--yes")
	if err := os.MkdirAll(filepath.Join(tmp, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	vt, ok := app.vaultTarget(filepath.Join(tmp, ".env.enc"))
	if !ok {
		t.Fatal("arquivo do projeto fora do cofre")
	}
	data, err := os.ReadFile(vt.Path)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "outro.env.enc"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "a", "b"), filepath.Join(other, "l")); err != nil {
		t.Skipf("sem link simbólico: %v", err)
	}
	cwd := filepath.Join(other, "l", "c")
	app.Getwd = func() (string, error) { return cwd, nil }
	if got := app.filesDir(); canonDir(got) == canonDir(other) {
		t.Fatalf("filesDir saiu do projeto pelo link: %s", got)
	}
}
