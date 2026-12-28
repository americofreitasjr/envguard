package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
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
	if seen == nil || seen.Op != opExport || seen.Project != "Arquivos sem projeto" || len(seen.Files) != 0 {
		t.Fatalf("pedido = %+v", seen)
	}
	cd := header.Get("Content-Disposition")
	if cd != `attachment; filename="Arquivos-sem-projeto.env.prd.txt"` {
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
	if !names["Arquivos sem projeto/.env.prd"] || !names["loja-api/.env"] || len(names) != 2 {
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
	if _, err := app.approvedRecovery(dev, first); err != nil {
		t.Fatal(err)
	}
	if got := mustDevice(t, app).Config.RecoveryFile; got != first {
		t.Fatalf("o dispositivo não guarda o caminho da chave: %q", got)
	}
	if st := app.homeStatus(); st.RecoveryFile != first || len(st.PreviousRecovery) != 0 {
		t.Fatalf("antes da chave nova: %q %v", st.RecoveryFile, st.PreviousRecovery)
	}
	approveAll(app) // even with the vault empty (doc 06 §58)
	msg, err := app.newRecoveryKey("")
	if err != nil {
		t.Fatal(err)
	}
	second := mustDevice(t, app).Config.RecoveryFile
	if !strings.Contains(msg, "A anterior continua abrindo o cofre") {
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
	// Not before it is closed, and it is closed only after the new one is
	// checked (doc 06 §58.8).
	if _, err := app.recoveryPreviousDeleteFromHome(); err == nil || !fileExists(first) {
		t.Fatalf("apagou uma chave que ainda abre o cofre: %v", err)
	}
	if err := app.recoveryCheckFromHome(secondData); err != nil {
		t.Fatal(err)
	}
	if _, err := app.closeOldRecovery(nil); err != nil {
		t.Fatal(err)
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

// T195 (doc 06 §33.6, R38): the recovery key pasted opens the vault; a
// computer's key is refused; when the action ends (approved or denied) the
// key held for it is wiped; the key never reaches the output, the result,
// the audit or the disk.
func TestRecoverWithPastedKey(t *testing.T) {
	canary := "EGCAN-195pk00aa11bb22"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	recov := filepath.Join(t.TempDir(), "recuperacao-antiga.txt")
	mustRun(t, app, 0, "recovery", "create", "--out", recov)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	pasted, _ := os.ReadFile(recov) // the whole file, comment lines too
	secret := strings.TrimSpace(string(pasted[bytes.Index(pasted, []byte("AGE-SECRET-KEY-1")):]))

	tmpB := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = os.MkdirAll(filepath.Join(home, "Downloads"), 0o755)
	appB, outB, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	gitT(t, tmpB, "init", "-q")
	gitT(t, tmpB, "remote", "add", "origin", "https://github.com/voce/api.git")
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", bare)

	// A computer's key: the vault names it; and this computer's own key.
	devA := mustDevice(t, app)
	idA, err := devA.AgeIdentity()
	if err != nil {
		t.Fatal(err)
	}
	repoB := appB.vaultRepo(mustDevice(t, appB))
	appB.setComputerName(repoB, devA.Recipient(), "Notebook perdido")
	approveAll(appB)
	if code := appB.recoverVaultKey([]byte(idA.String()), false); code == 0 || !strings.Contains(outB.String(), "chave de um computador") {
		t.Fatalf("a chave de um computador foi aceita: %s", outB.String())
	}
	idB, _ := mustDevice(t, appB).AgeIdentity()
	if code := appB.recoverVaultKey([]byte(idB.String()), false); code == 0 {
		t.Fatal("a chave deste computador foi aceita")
	}

	// Denied: the key held is wiped all the same.
	asked := 0
	appB.Releaser = countingReleaser(&asked, errors.New("negado"))
	buf := append([]byte(nil), pasted...)
	key := newHeldKey(buf)
	_, _ = appB.recoverFromHome(nil, "", key, true)
	if asked != 1 {
		t.Fatalf("a aprovação foi pedida %d vezes", asked)
	}
	if key.bytes() != nil || !bytes.Equal(buf, make([]byte, len(buf))) {
		t.Fatal("negado, mas a chave continua na memória")
	}

	approveAll(appB)
	buf = append([]byte(nil), pasted...)
	key = newHeldKey(buf)
	msg, err := appB.recoverFromHome(nil, "", key, true)
	if err != nil || !strings.Contains(msg, "Seus segredos voltaram") {
		t.Fatalf("resultado: %q %v / %s", msg, err, outB.String())
	}
	if key.bytes() != nil || !bytes.Equal(buf, make([]byte, len(buf))) {
		t.Fatal("aprovado, mas a chave continua na memória")
	}
	var env []string
	appB.Exec = func(argv, e []string) (int, error) { env = e; return 0, nil }
	mustRun(t, appB, 0, "run", "--", "node")
	if !envContains(env, "SECRET", canary) {
		t.Fatal("o computador novo não abriu o cofre com a chave colada")
	}
	if dev := mustDevice(t, appB); dev.Config.RecoveryFile == "" || strings.Contains(dev.Config.RecoveryFile, "antiga") {
		t.Fatalf("caminho da chave nova: %q", dev.Config.RecoveryFile)
	}
	if strings.Contains(outB.String(), secret) || strings.Contains(msg, secret) {
		t.Fatal("a chave colada apareceu na saída ou no resultado")
	}
	assertNoCanaryInAudit(t, appB, secret, canary)
	// Nothing on disk: neither this computer's files nor the vault has it.
	for _, dir := range []string{tmpB, appB.VaultPath, home} {
		_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			if data, _ := os.ReadFile(p); bytes.Contains(data, []byte(secret)) {
				t.Errorf("a chave colada foi gravada em %s", p)
			}
			return nil
		})
	}
}

// T194 (doc 06 §33.5): the key given in "Perdi meu computador" is never
// "anterior", not even after "Criar outra" records it as the previous key
// of the new one: only the keys this installation created count.
func TestPreviousRecoveryKeyNeverTheOneGiven(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	downloads := filepath.Join(home, "Downloads")
	_ = os.MkdirAll(downloads, 0o700)
	app, _, _ := newTestApp(t, t.TempDir())
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	// The key of the pendrive, copied to the personal folder, opened the
	// vault without being swapped: it is the current one, with no path.
	given := filepath.Join(home, "recuperacao-envguard.txt")
	pub, err := writeRecoveryFile(given)
	if err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, app)
	dev.Config.RecoveryRecipient, dev.Config.RecoveryFile = pub, ""
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	approveAll(app)
	if _, err := app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	if st := app.homeStatus(); len(st.PreviousRecovery) != 0 {
		t.Fatalf("a chave dada em Perdi meu computador virou anterior: %v", st.PreviousRecovery)
	}
	if _, err := app.recoveryPreviousDeleteFromHome(); err == nil {
		t.Fatal("apagar a chave anterior deveria não achar nada")
	}
	if _, err := os.Stat(given); err != nil {
		t.Fatal("a chave dada em Perdi meu computador foi apagada")
	}
}
