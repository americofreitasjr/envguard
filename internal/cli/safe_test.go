package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/safefiles"
)

const cSafe = "EGCAN-62safe000000001"

func mustStore(t *testing.T, app *App, name, data string) (id, file string) {
	t.Helper()
	id, _, err := app.safeStore(name, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return id, filepath.Join(app.VaultPath, filepath.FromSlash(safefiles.EncFile(id)))
}

// safeGet downloads the file as the person does; it gives the file received.
func safeGet(t *testing.T, app *App, id string, grant *release.Grant) (http.Header, string, string, error) {
	t.Helper()
	var head http.Header
	var body string
	app.ExportReleaser = exportReleaserWith(t, grant, nil, func(t *testing.T, client *http.Client, base string) {
		_, page := download(t, client, base+"/cancelar", nil) // without the token: nothing
		if strings.Contains(string(page), cSafe) {
			t.Error("entregou sem o token da página")
		}
		resp, err := client.Get(base)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		_ = resp.Body.Close()
		if strings.Contains(buf.String(), cSafe) || !strings.Contains(buf.String(), "Apague depois de usar") {
			t.Error("a página mostra o conteúdo, ou não avisa para apagar")
		}
		m := csrfInput.FindStringSubmatch(buf.String())
		if m == nil {
			t.Fatal("página sem token")
		}
		r, data := download(t, client, base+"/baixar", url.Values{"csrf": {m[1]}})
		head, body = r.Header, string(data)
		if r, data := download(t, client, base+"/baixar", url.Values{"csrf": {m[1]}}); r.StatusCode != http.StatusGone || strings.Contains(string(data), cSafe) {
			t.Error("baixou duas vezes")
		}
	})
	_, name, err := app.safeDownload(context.Background(), id)
	return head, body, name, err
}

// T394 (doc 06 §62, R63): sending asks nothing, writes nothing open and opens on
// every approved key; the registry becomes version 4; the download is the file
// as it was, once, with the audit.
func TestT394SendAndDownload(t *testing.T) {
	b := newBuilding(t)
	reqs := recordRequests(b.app, testGrant, nil)
	raw := cSafe + "\x00\xff\r\nfim"
	id, _ := mustStore(t, b.app, "certificado ação.pfx", raw)
	if len(*reqs) != 0 {
		t.Error("enviar pediu aprovação")
	}
	if s := treeText(t, b.app.VaultPath, b.tmp, filepath.Dir(b.app.auditPath())); strings.Contains(s, cSafe) {
		t.Fatal("o conteúdo ficou aberto em algum lugar")
	}
	rec, _ := loadIdentityFile(b.recFile)
	opensEvery(t, b.app, "o outro computador", b.other)
	opensEvery(t, b.app, "a recuperação", rec)
	if reg, _, err := b.app.loadRegistry(); err != nil || !reg.Safe {
		t.Fatalf("o registro não sabe dos arquivos seguros: %v", err)
	}
	var v struct {
		Versao int `json:"versao"`
	}
	data, _ := os.ReadFile(filepath.Join(b.app.VaultPath, registry.File))
	if _ = json.Unmarshal(data, &v); v.Versao != registry.VersionApps {
		t.Errorf("versão %d", v.Versao)
	}
	head, body, name, err := safeGet(t, b.app, id, testGrant)
	if err != nil || body != raw || name != "certificado ação.pfx" {
		t.Fatalf("baixou %d bytes, %q, %v", len(body), name, err)
	}
	if head.Get("Content-Type") != "application/octet-stream" || !strings.Contains(head.Get("Content-Disposition"), "attachment") || !strings.Contains(head.Get("Content-Disposition"), "a%C3%A7%C3%A3o.pfx") || head.Get("Cache-Control") != "no-store" {
		t.Errorf("cabeçalhos: %v", head)
	}
	log, _ := os.ReadFile(b.app.auditPath())
	for _, w := range []string{"safe_sent", "safe_downloaded", "safe-download"} {
		if !strings.Contains(string(log), w) {
			t.Errorf("a auditoria não tem %s", w)
		}
	}
	if s := treeText(t, b.app.VaultPath, filepath.Dir(b.app.auditPath())); strings.Contains(s, cSafe) {
		t.Error("baixar deixou o conteúdo aberto")
	}
	// The same name twice: both stay, and are told apart.
	if _, kept, err := b.app.safeStore("certificado ação.pfx", []byte("x")); err != nil || kept != "certificado ação (2).pfx" {
		t.Errorf("nome repetido: %q, %v", kept, err)
	}
	if _, _, err := b.app.safeStore("vazio", nil); err == nil {
		t.Error("guardou um arquivo vazio")
	}
}

// T395: downloading, replacing and deleting are never approved by the click
// alone, a file changed after the approval is refused, and a denial changes
// nothing.
func TestT395FullAuthentication(t *testing.T) {
	b := newBuilding(t)
	id, file := mustStore(t, b.app, "a.bin", cSafe)
	before, _ := os.ReadFile(file)
	same := func(when string) {
		t.Helper()
		if now, err := os.ReadFile(file); err != nil || !bytes.Equal(now, before) {
			t.Errorf("%s: o arquivo mudou", when)
		}
	}
	click := &release.Grant{Method: release.MethodConfirm}
	if _, body, name, err := safeGet(t, b.app, id, click); err == nil || body != "" || name != "" {
		t.Error("baixou só com o clique")
	}
	try := func(when string) {
		t.Helper()
		if _, err := b.app.safeReplace(id, []byte("novo")); err == nil {
			t.Errorf("%s: substituiu", when)
		}
		if _, err := b.app.safeDelete(id); err == nil {
			t.Errorf("%s: excluiu", when)
		}
		same(when)
	}
	recordRequests(b.app, click, nil)
	try("só o clique")
	recordRequests(b.app, nil, &release.DenyError{Reason: release.ReasonUser})
	try("negado")
	// Changed between the approval and the action.
	other := append(slices.Clone(before), "# mudou\n"...)
	b.app.ExportReleaser = exportReleaserWith(t, testGrant, func() { _ = os.WriteFile(file, other, 0o600) }, func(*testing.T, *http.Client, string) {
		t.Error("abriu a página de um arquivo alterado")
	})
	if _, _, err := b.app.safeDownload(context.Background(), id); err == nil || !errors.Is(err, release.ErrDenied) {
		t.Errorf("arquivo alterado: %v", err)
	}
}

// T396: replacing keeps the name and the projects and goes to the keys of now;
// deleting takes the file out of the vault and of the projects. The request
// names the file.
func TestT396ReplaceRenameDelete(t *testing.T) {
	b := newBuilding(t)
	id, file := mustStore(t, b.app, "a.bin", cSafe+"1")
	shop, err := b.app.newProject("Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.app.safeAttach([]string{id}, []string{shop}); err != nil {
		t.Fatal(err)
	}
	if err := b.app.safeAttach([]string{id}, []string{"nada"}); err == nil {
		t.Error("anexou a um projeto que não existe")
	}
	reqs := recordRequests(b.app, testGrant, nil)
	data := []byte(cSafe + "2")
	if msg, err := b.app.safeReplace(id, data); err != nil || !strings.Contains(msg, "a.bin") {
		t.Fatal(msg, err)
	}
	if !bytes.Equal(data, make([]byte, len(data))) {
		t.Error("o conteúdo novo ficou na memória")
	}
	if len(*reqs) != 1 || (*reqs)[0].Op != "safe-replace" || (*reqs)[0].Files[0].Label != "a.bin" || (*reqs)[0].File != "" {
		t.Errorf("pedido: %+v", *reqs)
	}
	enc, _, err := readEnc(file)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := safefiles.Open(enc, id, b.other); err != nil || string(got) != cSafe+"2" {
		t.Errorf("o outro computador não abre o novo: %v", err)
	}
	if msg, err := b.app.safeRename(id, "b.bin"); err != nil || msg == "" {
		t.Error(msg, err)
	}
	idC, _ := mustStore(t, b.app, "c.bin", cSafe)
	if _, err := b.app.safeRename(id, "C.bin"); err == nil {
		t.Error("dois arquivos com o mesmo nome")
	}
	if len(*reqs) != 1 {
		t.Error("renomear ou anexar pediu aprovação")
	}
	projectHas := func(want bool) {
		t.Helper()
		reg, _, err := b.app.loadRegistry()
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(reg.Projects[shop].Safe, id) != want {
			t.Errorf("no projeto: esperado %v", want)
		}
		for _, p := range b.app.homeRegistry().Projects {
			if p.ID == shop && (slices.Contains(p.Safe, id) != want || p.Unsigned) {
				t.Errorf("na página: esperado %v, sem assinatura %v", want, p.Unsigned)
			}
		}
	}
	projectHas(true)
	if _, err := b.app.projectSafe(shop, nil, id); err != nil {
		t.Fatal(err)
	}
	projectHas(false)
	if _, err := b.app.safeProjects(id, []string{shop}); err != nil {
		t.Fatal(err)
	}
	projectHas(true)
	if _, err := b.app.safeDelete(id); err != nil {
		t.Fatal(err)
	}
	projectHas(false)
	if list := b.app.safeList(); len(list) != 1 || list[0].ID != idC {
		t.Errorf("sobrou %+v", list)
	}
}

// T397: a secure file is not a project nor a variable: it does not show there,
// and its content, copied by hand into a file of variables, goes to no command,
// editor, copy or list of keys to change.
func TestT397NeverAVariable(t *testing.T) {
	l := inheritSetup(t)
	id, file := mustStore(t, l.app, "a.bin", cSafe)
	reg, _, _ := l.app.loadRegistry()
	for e := range l.app.vaultEntries(reg, nil) {
		if strings.HasPrefix(e, safefiles.Dir) {
			t.Errorf("%s aparece como projeto", e)
		}
	}
	list, _ := projects.Build(projects.Options{AuditPath: l.app.auditPath(), VaultDir: l.app.VaultPath, Scan: []string{l.app.VaultPath}})
	for _, p := range list {
		if strings.Contains(p.File, id) {
			t.Error("o arquivo seguro aparece entre as variáveis")
		}
	}
	if got := l.app.pathLabel(file); got != "arquivo seguro a.bin" {
		t.Errorf("nome: %q", got)
	}
	enc, _, _ := readEnc(file)
	stolen, _, err := readEnc(l.lojaDev)
	if err != nil {
		t.Fatal(err)
	}
	stolen.Lines = append(stolen.Lines, envfile.Line{IsVar: true, Key: "X", Value: enc.Vars()[0].Value, Encrypted: true})
	if err := os.WriteFile(l.lojaDev, stolen.MarshalEnc(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(l.dir)
	_, env := captureRun(l.app)
	said := outText(l.app)
	mustRun(t, l.app, 1, "run", "dev", "--", "node")
	if len(*env) != 0 || strings.Contains(said(), cSafe) {
		t.Error("foi para o comando")
	}
	l.app.EditReleaser = editReleaserWith(t, func(*testing.T, *http.Client, string) { t.Error("abriu o editor") })
	mustRun(t, l.app, 3, "edit", "dev")
	l.app.ExportReleaser = exportReleaserWith(t, testGrant, nil, func(*testing.T, *http.Client, string) { t.Error("abriu a cópia") })
	if _, err := l.app.exportFiles(context.Background(), opExport, []string{l.lojaDev}, ""); err == nil {
		t.Error("baixou como variável")
	}
}

// T398: who has access counts for secure files as for the others: a computer
// added opens them, one taken out does not, and a key nobody approved is seen.
func TestT398AccessOfSecureFiles(t *testing.T) {
	b := newBuilding(t)
	id, file := mustStore(t, b.app, "a.bin", cSafe)
	opens := func(k age.Identity) bool {
		enc, _, err := readEnc(file)
		if err != nil {
			t.Fatal(err)
		}
		_, err = safefiles.Open(enc, id, k)
		return err == nil
	}
	mustRun(t, b.app, 0, "recipients", "remove", b.otherPub, "--cofre")
	if opens(b.other) {
		t.Error("quem saiu ainda abre")
	}
	third, pub := newKey(t)
	mustRun(t, b.app, 0, "recipients", "add", pub, "--cofre")
	if !opens(third) {
		t.Error("quem entrou não abre")
	}
	if f, err := safefiles.Load(b.app.VaultPath, id); err != nil || f.Name != "a.bin" {
		t.Errorf("o nome se perdeu: %+v %v", f, err)
	}
	_, bad := newKey(t)
	intrude(t, b.app, bad)
	if s := b.app.strangers(mustDevice(t, b.app)); len(s) != 1 || s[0].Key != bad || !slices.Contains(s[0].Files, "arquivo seguro a.bin") {
		t.Errorf("a chave de fora não foi vista: %+v", s)
	}
}

// T399: a file near the limit is stored, read and sent to another folder of
// the vault; over it, refused with the limit in words.
func TestT399Limit(t *testing.T) {
	b := newBuilding(t)
	big := bytes.Repeat([]byte("0123456789abcdef"), safefiles.MaxSize/16)
	id, file := mustStore(t, b.app, "grande.zip", string(big))
	enc, _, err := readEnc(file)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := safefiles.Open(enc, id, b.other); err != nil || !bytes.Equal(got, big) {
		t.Fatal("não voltou igual", err)
	}
	if l := b.app.safeList(); len(l) != 1 || l[0].Size != "10 MB" || l[0].NoAccess {
		t.Errorf("%+v", l)
	}
	if _, _, err := b.app.safeStore("maior", append(big, 'x')); err == nil || !strings.Contains(err.Error(), "10 MB") {
		t.Errorf("acima do limite: %v", err)
	}
	for n, want := range map[int64]string{0: "0 bytes", 1: "1 byte", 1500: "1,5 KB", 4300: "4,2 KB", 5 << 20: "5 MB"} {
		if got := sizeText(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
}
