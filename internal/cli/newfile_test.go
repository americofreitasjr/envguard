package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/editor"
	"github.com/americofreitasjr/envguard/internal/homepage"
)

const cNew = "EGCAN-60novo000000000001"

var newCSRF = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// draftPage is the open editor of a new file.
type draftPage struct {
	url, page string
	made      *homepage.NewFile
}

// openDraft opens the editor of a new file, as the home does.
func openDraft(t *testing.T, app *App, project, tag, from string) (*draftPage, error) {
	t.Helper()
	d := &draftPage{}
	ses, err := app.createFile(project, homepage.FilePlace{Tag: tag}, from, func(f homepage.NewFile) { d.made = &f })
	if err != nil {
		return nil, err
	}
	d.open(t, ses)
	return d, nil
}

// startDraftPage is openDraft for a session already made.
func startDraftPage(t *testing.T, ses *editor.Session) *draftPage {
	t.Helper()
	d := &draftPage{}
	d.open(t, ses)
	return d
}

func (d *draftPage) open(t *testing.T, ses *editor.Session) {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	if _, _, err := ses.Continue(t.Context(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/n"+p, h) }, "/n"); err != nil {
		t.Fatal(err)
	}
	d.url = srv.URL + "/n"
	resp, err := http.Get(d.url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	d.page = string(b)
}

func (d *draftPage) post(t *testing.T, path string, kv ...string) string {
	t.Helper()
	form := url.Values{"csrf": {newCSRF.FindStringSubmatch(d.page)[1]}}
	for i := 0; i+1 < len(kv); i += 2 {
		n := string(rune('0' + i/2))
		form.Set("nk"+n, kv[i])
		form.Set("nv"+n, kv[i+1])
	}
	resp, err := http.PostForm(d.url+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func mustDraft(t *testing.T, app *App, project, tag, from string) *draftPage {
	t.Helper()
	d, err := openDraft(t, app, project, tag, from)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// treeText is every byte of the files under dirs, with their names.
func treeText(t *testing.T, dirs ...string) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				data, _ := os.ReadFile(p)
				b.WriteString(p + "\n" + string(data) + "\n")
			}
			return nil
		})
	}
	return b.String()
}

// T376 (doc 06 §60): a file made from nothing is born encrypted in the
// project, with or without a folder here, or without a project; the plain
// value is nowhere, the audit has only the names, and no approval is asked.
func TestT376CreateFile(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	reqs := recordRequests(app, testGrant, nil)
	for _, c := range []struct{ project, tag, rel, name string }{
		{panel, "HML", "local/painel-web/.env.hml.enc", "Painel Web"},
		{l.loja, "teste", "github.com/voce/loja/.env.teste.enc", "loja"},
		{"", "dev", "a-organizar/dev.env.enc", ""},
		{"", "dev", "a-organizar/dev-2.env.enc", ""},
		{"", "", "a-organizar/.env.enc", ""},
	} {
		d := mustDraft(t, app, c.project, c.tag, "")
		res := d.post(t, "/save", "TOKEN", cNew, "VAZIA", "")
		if d.made == nil {
			t.Fatalf("%s: não criou: %s", c.rel, res)
		}
		p := filepath.Join(app.VaultPath, filepath.FromSlash(c.rel))
		enc, _, err := readEnc(p)
		if err != nil {
			got, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*"))
			t.Fatalf("%s: %v; há %v, %v", c.rel, err, got, encNames(filepath.Dir(p)))
		}
		kvs, err := enc.DecryptAll(deviceIdentity(t, app))
		if err != nil || len(kvs) != 2 || kvs[0].Value != cNew || kvs[1].Value != "" {
			t.Fatalf("%s: %v", c.rel, err)
		}
		if enc.Tag() != strings.ToLower(c.tag) || d.made.Project != c.name || !slices.Equal(d.made.Blank, []string{"VAZIA"}) || (d.made.Rel != "") != (c.project == "") {
			t.Errorf("%s: %+v, ambiente %q", c.rel, d.made, enc.Tag())
		}
	}
	if len(*reqs) != 0 {
		t.Errorf("pediu %d aprovações", len(*reqs))
	}
	if strings.Contains(treeText(t, app.VaultPath, l.dir, filepath.Dir(app.auditPath())), cNew) {
		t.Fatal("o valor está em texto puro no disco")
	}
	log, _ := os.ReadFile(app.auditPath())
	if s := string(log); !strings.Contains(s, `"created":true`) || !strings.Contains(s, `"TOKEN"`) {
		t.Error("a auditoria não registra a criação e os nomes")
	}
}

// T377: before Criar arquivo nothing is written; canceling, letting the time
// pass or saving nothing leaves the vault as it was.
func TestT377NothingBeforeSaving(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	app.strangers(mustDevice(t, app)) // it notes once that there is nobody to check
	before := treeText(t, app.VaultPath, app.auditPath(), l.dir)
	same := func(when string) {
		t.Helper()
		if now := treeText(t, app.VaultPath, app.auditPath(), l.dir); now != before {
			i := 0
			for i < min(len(now), len(before)) && now[i] == before[i] {
				i++
			}
			t.Fatalf("%s mudou o disco: %.300q", when, now[max(i-200, 0):])
		}
	}
	d := mustDraft(t, app, panel, "hml", "")
	same("abrir")
	d.post(t, "/save")
	same("gravar sem variáveis")
	if d.made != nil {
		t.Fatal("criou um arquivo vazio")
	}
	d.post(t, "/cancel", "TOKEN", cNew)
	same("cancelar")
	d.post(t, "/save", "TOKEN", cNew)
	same("gravar depois de cancelar")

	ses, err := app.createFile("", homepage.FilePlace{Tag: "dev"}, "", func(homepage.NewFile) {})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	_, done, _ := ses.Continue(ctx, nil, func(string, http.HandlerFunc) {}, "/n")
	stop()
	if <-done == nil {
		t.Error("fechar terminou como se gravasse")
	}
	same("fechar")
}

// T378: an environment the project has is refused before the editor opens and
// again on save; so is a second file without environment.
func TestT378RepeatedEnvironment(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	var bad *homepage.PlaceErrors
	for project, tag := range map[string]string{panel: "PRD", l.loja: "dev"} {
		if _, err := openDraft(t, app, project, tag, ""); !errors.As(err, &bad) || !strings.Contains(bad.Tag, "já tem o ambiente "+strings.ToLower(tag)) {
			t.Errorf("%s repetido: %v", tag, err)
		}
	}
	for _, tag := range []string{"", "com espaço"} {
		if _, err := openDraft(t, app, panel, tag, ""); !errors.As(err, &bad) {
			t.Errorf("ambiente %q: %v", tag, err)
		}
	}
	d := mustDraft(t, app, panel, "hml", "")
	reg, _, _ := app.loadRegistry()
	p := vaultEnv(t, app, reg.Projects[panel].Entry, "outro.env.enc", "hml", "K=EGCAN-60outro\n")
	want, _ := os.ReadFile(p)
	if res := d.post(t, "/save", "TOKEN", cNew); d.made != nil || !strings.Contains(res, "já tem o ambiente hml") {
		t.Fatalf("gravou um ambiente repetido: %s", res)
	}
	if got, _ := os.ReadFile(p); string(got) != string(want) {
		t.Error("o arquivo que existia mudou")
	}
}

// T379: starting from another environment takes the names only.
func TestT379NamesOnly(t *testing.T) {
	l := inheritSetup(t)
	d := mustDraft(t, l.app, l.loja, "hml", l.lojaDev)
	if !strings.Contains(d.page, `class="nome-inicial" value="OWN"`) || !strings.Contains(d.page, `class="nome-inicial" value="SAME"`) {
		t.Fatal("os nomes não vieram")
	}
	if strings.Contains(d.page, cOwn) || strings.Contains(d.page, cSame) || strings.Contains(d.page, "BEGIN AGE") {
		t.Fatal("um valor veio junto")
	}
}

// T380 (R60, §58.8): a new file opens on every approved key and on no other;
// it waits while the person has not said who has access, and a key closed
// while the editor was open receives nothing.
func TestT380KeysOfANewFile(t *testing.T) {
	b := newBuilding(t)
	d := mustDraft(t, b.app, "", "dev", "")
	d.post(t, "/save", "TOKEN", cNew)
	if d.made == nil {
		t.Fatal("não criou")
	}
	rec, _ := loadIdentityFile(b.recFile)
	opensEvery(t, b.app, "o outro computador", b.other)
	opensEvery(t, b.app, "a recuperação", rec)

	d = mustDraft(t, b.app, "", "hml", "")
	mustRun(t, b.app, 0, "recipients", "remove", b.otherPub, "--cofre")
	if res := d.post(t, "/save", "TOKEN", cNew); d.made != nil || !strings.Contains(res, "acesso ao cofre mudou") {
		t.Fatalf("gravou para as chaves de antes: %s", res)
	}
	if n := countWith(b.app.homeVault().vaultFiles(), b.otherPub); n != 0 {
		t.Fatalf("quem perdeu o acesso abre %d arquivos", n)
	}

	app, _ := vaultProject(t, "git@github.com:voce/site.git", "SECRET=EGCAN-60s\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	_, stranger := newKey(t)
	intrude(t, app, stranger)
	if _, err := openDraft(t, app, "", "dev", ""); err == nil || !strings.Contains(err.Error(), "Conferir quem tem acesso") {
		t.Fatalf("criar não esperou a conferência: %v", err)
	}
}

// T381: a folder with nothing to protect gives the reason the home knows, to
// offer starting from nothing.
func TestT381NothingToProtect(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "A=EGCAN-60p\n")
	if _, err := app.protectPlan(t.TempDir()); !errors.Is(err, homepage.ErrNoEnv) {
		t.Fatalf("%v", err)
	}
}
