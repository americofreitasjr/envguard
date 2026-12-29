package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/registry"
)

const cApp = "EGCAN-61app00000000001"

// appsLab is a project Shop, only with a name, with api (dev and prd, in the
// same folder) and site (dev, in another).
type appsLab struct {
	*inheritLab
	id, entry string
	api, site string // folders
	files     map[string]string
}

func appsSetup(t *testing.T) *appsLab {
	t.Helper()
	l := &appsLab{inheritLab: inheritSetup(t), files: map[string]string{}}
	id, err := l.app.newProject("Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	reg, _, _ := l.app.loadRegistry()
	l.id, l.entry = id, reg.Projects[id].Entry
	root := t.TempDir()
	l.api, l.site = filepath.Join(root, "api"), filepath.Join(root, "site")
	for _, d := range []string{filepath.Join(l.api, "src"), l.site} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ app, tag, dir string }{{"api", "dev", l.api}, {"api", "prd", l.api}, {"site", "dev", l.site}} {
		name := c.app + "-" + c.tag
		l.files[name] = vaultEnv(t, l.app, l.entry, name+".env.enc", c.tag, "K="+cApp+name+"\n")
		if c.tag == "dev" && c.app == "site" {
			// The pair is told apart only after the application is there.
			continue
		}
		l.place(t, name, c.app, c.tag, c.dir)
	}
	l.place(t, "site-dev", "site", "dev", l.site)
	return l
}

func (l *appsLab) place(t *testing.T, file, app, tag, dir string) {
	t.Helper()
	if _, err := l.app.setPlace(l.files[file], homepage.FilePlace{App: app, Tag: tag, Folder: dir}); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

// T382 (doc 06 §61.2): the application and the folder of a file are signed in
// projetos.json, which is version 4 only then; a change made by hand is
// noticed and stops the folder; the audit has the change and no approval is
// asked.
func TestT382PlaceSignedAndVersioned(t *testing.T) {
	l, _ := panelSetup(t)
	version := func(app *App) int {
		data, err := os.ReadFile(filepath.Join(app.VaultPath, registry.File))
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Versao int `json:"versao"`
		}
		_ = json.Unmarshal(data, &v)
		return v.Versao
	}
	if v := version(l.app); v >= registry.VersionApps {
		t.Fatalf("sem aplicação e já na versão %d", v)
	}
	a := appsSetup(t)
	reqs := recordRequests(a.app, testGrant, nil)
	if v := version(a.app); v != registry.VersionApps {
		t.Errorf("versão %d com aplicações", v)
	}
	a.place(t, "api-prd", "api", "hml", a.api)
	if len(*reqs) != 0 {
		t.Error("mudar o lugar pediu aprovação")
	}
	log, _ := os.ReadFile(a.app.auditPath())
	if !strings.Contains(string(log), `"place_file"`) || strings.Contains(string(log), cApp) {
		t.Error("a auditoria não tem a mudança, ou tem um valor")
	}
	p := filepath.Join(a.app.VaultPath, registry.File)
	data, _ := os.ReadFile(p)
	forged := strings.Replace(string(data), `"site"`, `"api"`, 1)
	if forged == string(data) {
		t.Fatal("a aplicação não está no registro")
	}
	if err := os.WriteFile(p, []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	a.app.regInvalidate()
	said := outText(a.app)
	got, _ := captureRun(a.app)
	t.Chdir(a.site)
	mustRun(t, a.app, 1, "run", "--", "node")
	if got.File != "" || !strings.Contains(said(), "fora do EnvGuard") {
		t.Error("a aplicação mudada à mão valeu")
	}
}

// T383 (doc 06 §61.2): only the same application and environment is refused,
// under the field; each other refusal is under its own.
func TestT383PairAndFolderRefused(t *testing.T) {
	l := appsSetup(t)
	before, _ := os.ReadFile(filepath.Join(l.app.VaultPath, registry.File))
	for name, c := range map[string]struct {
		at   homepage.FilePlace
		want homepage.PlaceErrors
	}{
		"par repetido":            {homepage.FilePlace{App: "API", Tag: "dev", Folder: l.site}, homepage.PlaceErrors{Tag: "Shop já tem api · dev"}},
		"aplicação inválida":      {homepage.FilePlace{App: "a/b", Tag: "dev"}, homepage.PlaceErrors{App: "plicação inválida"}},
		"pasta de outro projeto":  {homepage.FilePlace{App: "site", Tag: "dev", Folder: l.dir}, homepage.PlaceErrors{Folder: "já é uma pasta de loja"}},
		"dentro de outro projeto": {homepage.FilePlace{App: "site", Tag: "dev", Folder: filepath.Dir(l.dir)}, homepage.PlaceErrors{Folder: "de loja"}},
		"pasta que não existe":    {homepage.FilePlace{App: "site", Tag: "dev", Folder: filepath.Join(l.site, "nada")}, homepage.PlaceErrors{Folder: "não é uma pasta"}},
	} {
		_, err := l.app.setPlace(l.files["site-dev"], c.at)
		var bad *homepage.PlaceErrors
		if !errors.As(err, &bad) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !strings.Contains(bad.App, c.want.App) || !strings.Contains(bad.Tag, c.want.Tag) || !strings.Contains(bad.Folder, c.want.Folder) ||
			(bad.App == "") != (c.want.App == "") || (bad.Tag == "") != (c.want.Tag == "") || (bad.Folder == "") != (c.want.Folder == "") {
			t.Errorf("%s: %+v", name, *bad)
		}
	}
	if now, _ := os.ReadFile(filepath.Join(l.app.VaultPath, registry.File)); string(now) != string(before) {
		t.Error("uma recusa mudou o registro")
	}
	// The other way round: a folder of a file is not of another project.
	if _, err := l.app.newProject("Novo", l.api); err == nil {
		t.Error("a pasta da api virou de outro projeto")
	}
	if _, err := l.app.addProjectFolder(l.comuns, l.api); err == nil {
		t.Error("a pasta da api foi somada a outro projeto")
	}
}

// T384 (doc 06 §61.3): the folder with one file needs no environment, a
// subfolder uses the nearest one above; with more, the environment or the
// default; without a choice it lists the commands and asks nothing.
func TestT384RunInTheFolderOfTheFile(t *testing.T) {
	l := appsSetup(t)
	said := outText(l.app)
	got, env := captureRun(l.app)
	run := func(dir string, code int, args ...string) string {
		t.Helper()
		*env, got.File = nil, ""
		t.Chdir(dir)
		mustRun(t, l.app, code, append(append([]string{"run"}, args...), "--", "node")...)
		return said()
	}
	has := func(file string) {
		t.Helper()
		if !slices.Contains(*env, "K="+cApp+file) {
			t.Errorf("não recebeu %s (arquivo %s)", file, got.File)
		}
	}
	run(l.site, 0)
	has("site-dev")
	if !strings.Contains(got.Project, "Shop · site") {
		t.Errorf("a aprovação mostra o projeto %q", got.Project)
	}
	if s := run(l.api, 1); got.File != "" || !strings.Contains(s, "dev") || !strings.Contains(s, "prd") || strings.Contains(s, "site") {
		t.Errorf("com dois arquivos: %s", s)
	}
	run(l.api, 0, "prd")
	has("api-prd")
	run(filepath.Join(l.api, "src"), 0, "dev")
	has("api-dev")
	if s := run(l.site, 1, "prd"); got.File != "" {
		t.Errorf("o prd da api valeu na pasta do site: %s", s)
	}
	if _, err := l.app.projectDefault(l.id, l.files["api-prd"]); err == nil {
		run(l.api, 0)
		has("api-prd")
		run(l.site, 0)
		has("site-dev")
	} else {
		t.Error(err)
	}
}

// T385 (doc 06 §61.3): by the name, from any folder; loja:dev works while only
// one file is dev, and then the commands are listed.
func TestT385RunByApplication(t *testing.T) {
	l := appsSetup(t)
	said := outText(l.app)
	got, env := captureRun(l.app)
	t.Chdir(t.TempDir())
	for ref, file := range map[string]string{"shop/api:dev": "api-dev", "shop/api:prd": "api-prd", "shop/site:dev": "site-dev", "shop/site": "site-dev", "shop:prd": "api-prd"} {
		*env = nil
		mustRun(t, l.app, 0, "run", ref, "--", "node")
		if !slices.Contains(*env, "K="+cApp+file) {
			t.Errorf("%s: não recebeu %s", ref, file)
		}
	}
	said()
	for ref, want := range map[string][]string{
		"shop:dev":     {"run shop/api:dev -- <comando>", "run shop/site:dev -- <comando>"},
		"shop/api":     {"run shop/api:dev -- <comando>", "dev, prd"},
		"shop/app:dev": {"app"},
	} {
		got.File = ""
		mustRun(t, l.app, 1, "run", ref, "--", "node")
		s := said()
		if got.File != "" {
			t.Errorf("%s: escolheu %s", ref, got.File)
		}
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Errorf("%s: %q sem %q", ref, s, w)
			}
		}
	}
}

// T386 (doc 06 §61.4): a file without a folder of its own follows the one of
// the project, as before; giving a folder to one leaves the others where they
// are, and removing, renaming or taking the file out forgets its place.
func TestT386WhatExistsKeepsWorking(t *testing.T) {
	l := inheritSetup(t)
	app := l.app
	got, env := captureRun(app)
	t.Chdir(l.dir)
	mustRun(t, app, 0, "run", "dev", "--", "node")
	first := got.File
	prd := filepath.Join(app.VaultPath, "github.com", "voce", "loja", ".env.prd.enc")
	other := t.TempDir()
	if _, err := app.setPlace(prd, homepage.FilePlace{App: "web", Tag: "prd", Folder: other}); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "run", "dev", "--", "node")
	if got.File != first {
		t.Errorf("dev mudou de %s para %s", first, got.File)
	}
	*env = nil
	mustRun(t, app, 1, "run", "prd", "--", "node")
	if *env != nil {
		t.Error("prd ainda vale na pasta do projeto")
	}
	t.Chdir(other)
	mustRun(t, app, 0, "run", "--", "node")
	if !slices.Contains(*env, "OWN="+cOwn) {
		t.Error("prd não vale na pasta dele")
	}
	if _, err := app.renameFile(prd, ".env.producao"); err != nil {
		t.Fatal(err)
	}
	*env = nil
	mustRun(t, app, 0, "run", "--", "node")
	if !slices.Contains(*env, "OWN="+cOwn) {
		t.Error("renomear perdeu a pasta")
	}
	if _, err := app.detachFile(filepath.Join(filepath.Dir(prd), ".env.producao.enc")); err != nil {
		t.Fatal(err)
	}
	reg, mine := app.myRegistry()
	if len(reg.Projects[l.loja].Files) != 0 || len(mine.Files) != 0 {
		t.Errorf("sobrou %v e %v", reg.Projects[l.loja].Files, mine.Files)
	}
}

// T387 (doc 06 §61.1): Criar arquivo with application and folder; the pair
// that exists is refused before the editor and again on save.
func TestT387CreateWithApplication(t *testing.T) {
	l := appsSetup(t)
	var made []homepage.NewFile
	at := homepage.FilePlace{App: "Site", Tag: "hml", Folder: l.site}
	ses, err := l.app.createFile(l.id, at, "", func(n homepage.NewFile) { made = append(made, n) })
	if err != nil {
		t.Fatal(err)
	}
	again, err := l.app.createFile(l.id, at, "", func(n homepage.NewFile) { made = append(made, n) })
	if err != nil {
		t.Fatal(err)
	}
	save := func(d *draftPage) { d.post(t, "/save", "K", cApp+"novo") }
	save(startDraftPage(t, ses))
	save(startDraftPage(t, again))
	if len(made) != 1 || made[0].App != "site" || made[0].Tag != "hml" {
		t.Fatalf("criados: %+v", made)
	}
	_, env := captureRun(l.app)
	t.Chdir(l.site)
	mustRun(t, l.app, 0, "run", "hml", "--", "node")
	if !slices.Contains(*env, "K="+cApp+"novo") {
		t.Error("o arquivo novo não vale na pasta dele")
	}
	var bad *homepage.PlaceErrors
	if _, err := l.app.createFile(l.id, homepage.FilePlace{App: "api", Tag: "dev"}, "", nil); !errors.As(err, &bad) || bad.Tag == "" {
		t.Errorf("par repetido: %v", err)
	}
	if _, err := l.app.createFile(l.id, homepage.FilePlace{App: "api"}, "", nil); !errors.As(err, &bad) || !strings.Contains(bad.Tag, "api já tem outro arquivo") {
		t.Errorf("sem ambiente: %v", err)
	}
	if _, err := l.app.createFile(l.id, homepage.FilePlace{App: "nova", Folder: l.dir}, "", nil); !errors.As(err, &bad) || bad.Folder == "" {
		t.Errorf("pasta de outro projeto: %v", err)
	}
}

// T388 (doc 06 §61.2): inheriting goes by environment, and each application
// gets it; with applications in the origin, the person chooses which.
func TestT388InheritWithApplications(t *testing.T) {
	l := appsSetup(t)
	v := l.app.inheritView(l.loja)
	var names []string
	for _, o := range v.Options {
		names = append(names, o.Name)
	}
	if s := strings.Join(names, "|"); !strings.Contains(s, "Shop · api") || !strings.Contains(s, "Shop · site") {
		t.Errorf("origens oferecidas: %s", s)
	}
	if _, err := l.app.setInherit(l.id, map[string][]string{l.comuns: {"dev"}}); err != nil {
		t.Fatal(err)
	}
	_, env := captureRun(l.app)
	for _, dir := range []string{l.api, l.site} {
		*env = nil
		t.Chdir(dir)
		mustRun(t, l.app, 0, "run", "dev", "--", "node")
		if !slices.Contains(*env, "REDIS="+cCommon) {
			t.Errorf("%s não recebeu a variável herdada", filepath.Base(dir))
		}
	}
}
