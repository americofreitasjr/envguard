package cli

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

const (
	cOwn    = "EGCAN-54own000000000001"
	cCommon = "EGCAN-54common0000000002"
	cSame   = "EGCAN-54same00000000003"
)

// vaultEnv writes an encrypted environment in the vault and returns its path.
func vaultEnv(t *testing.T, app *App, entry, name, tag, plain string, to ...age.Recipient) string {
	t.Helper()
	f, err := envfile.ParsePlain([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	if len(to) == 0 {
		to = []age.Recipient{deviceIdentity(t, app).Recipient()}
	}
	f.Recipients = nil
	for _, r := range to {
		f.Recipients = append(f.Recipients, r.(*age.X25519Recipient).String())
	}
	if err := f.EncryptAll(to); err != nil {
		t.Fatal(err)
	}
	f.SetTag(tag)
	p := filepath.Join(app.VaultPath, filepath.FromSlash(entry), name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, f.MarshalEnc(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// regProjectFor registers a project of the vault without a folder.
func regProjectFor(t *testing.T, app *App, name, entry string) string {
	t.Helper()
	id := registry.NewID()
	if err := app.regUpdate(nil, "teste", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		reg.Projects[id] = &registry.Project{Name: name, Entry: entry}
		return []string{id}, nil
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

type inheritLab struct {
	app            *App
	dir            string
	loja, comuns   string // ids
	lojaDev        string // files
	comDev, comPrd string
}

// inheritSetup is loja (dev, prd) with a folder here, and comuns (dev, prd).
func inheritSetup(t *testing.T) *inheritLab {
	t.Helper()
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "OWN="+cOwn+"\nSAME="+cSame+"\n")
	mustRun(t, app, 0, "init", "--yes")
	l := &inheritLab{app: app, dir: tmp, loja: app.regFind(tmp).ID}
	entry := "github.com/voce/loja"
	l.lojaDev = filepath.Join(app.VaultPath, filepath.FromSlash(entry), ".env.enc")
	if _, err := app.setTag(l.lojaDev, "dev"); err != nil {
		t.Fatal(err)
	}
	vaultEnv(t, app, entry, ".env.prd.enc", "prd", "OWN="+cOwn+"\n")
	l.comDev = vaultEnv(t, app, "local/comuns", ".env.enc", "dev", "SAME=EGCAN-54fromcommon4\nREDIS="+cCommon+"\n")
	l.comPrd = vaultEnv(t, app, "local/comuns", ".env.prd.enc", "prd", "REDIS="+cCommon+"\n")
	l.comuns = regProjectFor(t, app, "comuns", "local/comuns")
	return l
}

func (l *inheritLab) link(t *testing.T, envs ...string) {
	t.Helper()
	if _, err := l.app.setInherit(l.loja, map[string][]string{l.comuns: envs}); err != nil {
		t.Fatal(err)
	}
}

// T317 (R57): run receives the file's variables and the inherited ones; the
// file's own value wins; the approval lists the origin with its hash, warns
// only while the inheritance is new, and the audit has names, never values.
func TestT317RunInherits(t *testing.T) {
	l := inheritSetup(t)
	got, env := captureRun(l.app)
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if len(got.Inherits) != 0 || envContains(*env, "REDIS", cCommon) {
		t.Fatal("herdou sem a ligação")
	}
	l.link(t, "dev", "prd")
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if !envContains(*env, "OWN", cOwn) || !envContains(*env, "REDIS", cCommon) || !envContains(*env, "SAME", cSame) {
		t.Fatal("o comando não recebeu as próprias, as herdadas ou a própria que vence")
	}
	if len(got.Inherits) != 1 || !sameFile(got.Inherits[0].Path, l.comDev) || got.Inherits[0].Label != "comuns" || got.Inherits[0].Tag != "dev" || len(got.Inherits[0].SHA256) != 64 {
		t.Fatalf("pedido: %+v", got.Inherits)
	}
	if !slices.Equal(got.InheritNew, []string{"comuns · dev"}) {
		t.Fatalf("a primeira vez não avisa: %v", got.InheritNew)
	}
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if len(got.InheritNew)+len(got.InheritLost) != 0 || len(got.Inherits) != 1 {
		t.Fatalf("sem mudança, avisou: %v %v", got.InheritNew, got.InheritLost)
	}
	if _, err := l.app.setInherit(l.loja, nil); err != nil {
		t.Fatal(err)
	}
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if !slices.Equal(got.InheritLost, []string{"comuns · dev"}) || envContains(*env, "REDIS", cCommon) {
		t.Fatalf("tirar a herança não avisa: %v", got.InheritLost)
	}
	assertNoCanaryInAudit(t, l.app, cOwn, cCommon, cSame)
}

// T317: an approval that is denied does not count as seen: the next one warns
// again.
func TestT317DeniedStillWarns(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	l.app.Releaser = func(keystore.Config) release.Releaser { return fakeReleaser{err: release.ErrDenied} }
	l.app.Exec = func([]string, []string) (int, error) { t.Error("rodou sem aprovação"); return 0, nil }
	mustRun(t, l.app, 3, "run", "dev", "--", "node")
	got, _ := captureRun(l.app)
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if len(got.InheritNew) != 1 {
		t.Fatal("depois de Negar, o aviso sumiu")
	}
}

// T318 (R57): inside the window without reauthentication, the first use after
// the inheritance changed asks for the full authentication; the next, not.
func TestT318FullAuthOnNewInheritance(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	dev := l.app.loadDeviceQuiet()
	dev.Config.ReauthWindowSec = 3600
	if err := keystore.Update(l.app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	appendApproved(t, l.app, keystore.MethodOIDC)
	if !isConfirm(l.app.runReleaser(dev.Config)) {
		t.Fatal("a janela não está ativa; o teste não prova nada")
	}
	full := 0
	l.app.Releaser = func(keystore.Config) release.Releaser { full++; return fakeReleaser{grant: testGrant} }
	l.app.Exec = func([]string, []string) (int, error) { return 0, nil }
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if full != 1 {
		t.Fatal("a primeira vez não pediu a autenticação completa")
	}
}

// T319 (R57): with any problem in an origin the command does not run, and the
// message names the origin.
func TestT319FailClosed(t *testing.T) {
	other, _ := age.GenerateX25519Identity()
	for name, c := range map[string]struct {
		do   func(t *testing.T, l *inheritLab)
		want string
	}{
		"arquivo excluído": {func(t *testing.T, l *inheritLab) { _ = os.Remove(l.comDev) }, "que não existe mais"},
		"projeto fora do cofre": {func(t *testing.T, l *inheritLab) {
			if err := l.app.regUpdate(nil, "t", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
				delete(reg.Projects, l.comuns)
				return nil, nil
			}); err != nil {
				t.Fatal(err)
			}
		}, "saiu do cofre"},
		"arquivo ilegível": {func(t *testing.T, l *inheritLab) { _ = os.WriteFile(l.comDev, []byte("A=1\n"), 0o644) }, "comuns"},
		"sem acesso": {func(t *testing.T, l *inheritLab) {
			vaultEnv(t, l.app, "local/comuns", ".env.enc", "dev", "REDIS="+cCommon+"\n", other.Recipient())
		}, "não tem acesso a comuns · dev"},
		"dois arquivos": {func(t *testing.T, l *inheritLab) {
			vaultEnv(t, l.app, "local/comuns", "outro.env.enc", "dev", "REDIS="+cCommon+"\n")
		}, "mais de um arquivo com o mesmo ambiente"},
		"ligação sem assinatura": {func(t *testing.T, l *inheritLab) {
			tamper(t, l.app, func(r *registry.Registry) { r.Projects[l.loja].Inherit[0].Except = nil })
		}, "alterada fora do EnvGuard"},
		"origem apontada para outra pasta": {func(t *testing.T, l *inheritLab) {
			tamper(t, l.app, func(r *registry.Registry) { r.Projects[l.comuns].Entry = "github.com/voce/loja" })
		}, "alterado fora do EnvGuard"},
	} {
		t.Run(name, func(t *testing.T) {
			l := inheritSetup(t)
			l.link(t, "dev")
			c.do(t, l)
			l.app.regInvalidate()
			l.app.Releaser = func(keystore.Config) release.Releaser {
				t.Error("pediu aprovação")
				return fakeReleaser{grant: testGrant}
			}
			l.app.Exec = func([]string, []string) (int, error) { t.Error("rodou"); return 0, nil }
			out := l.app.Stdout.(interface{ String() string })
			mustRun(t, l.app, 1, "run", "dev", "--", "node")
			if s := out.String(); !strings.Contains(s, c.want) {
				t.Fatalf("mensagem sem %q: %s", c.want, s[max(0, len(s)-400):])
			}
		})
	}
}

// tamper changes the registry's file without signing it.
func tamper(t *testing.T, app *App, change func(*registry.Registry)) {
	t.Helper()
	reg, _, err := registry.Load(app.VaultPath)
	if err != nil {
		t.Fatal(err)
	}
	change(reg)
	b, err := reg.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry.Path(app.VaultPath), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// T319: an origin changed between the approval and the opening denies all.
func TestT319OriginChangedAfterApproval(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	l.app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(context.Context, *request.Request) (*release.Grant, error) {
			vaultEnv(t, l.app, "local/comuns", ".env.enc", "dev", "REDIS=trocado\n")
			return testGrant, nil
		}}
	}
	l.app.Exec = func([]string, []string) (int, error) { t.Error("rodou"); return 0, nil }
	mustRun(t, l.app, 3, "run", "dev", "--", "node")
}

// T319: an origin changed outside EnvGuard is marked in the request.
func TestT319OriginChangedOutside(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	l.app.commitVault(l.app.loadDeviceQuiet(), "teste", l.comDev)
	got, _ := captureRun(l.app)
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if got.Inherits[0].Changed {
		t.Fatal("marcado sem mudança")
	}
	vaultEnv(t, l.app, "local/comuns", ".env.enc", "dev", "REDIS=trocado\n")
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if !got.Inherits[0].Changed {
		t.Fatal("a origem alterada fora do EnvGuard não foi marcada")
	}
}

// T320: the choice. One line per project with the environments the two have;
// an unchecked one stays out; an environment created later in both enters by
// itself; only one level.
func TestT320Choose(t *testing.T) {
	l := inheritSetup(t)
	vaultEnv(t, l.app, "local/comuns", ".env.hml.enc", "hml", "REDIS="+cCommon+"\n")
	v := l.app.inheritView(l.loja)
	if len(v.Options) != 1 || v.Options[0].Name != "comuns" || v.Options[0].On || len(v.Options[0].Envs) != 2 ||
		v.Options[0].Envs[0].Name != "dev" || v.Options[0].Envs[1].Name != "prd" || !v.Options[0].Envs[0].On || !v.Options[0].Envs[1].On {
		t.Fatalf("opções: %+v", v.Options)
	}
	l.link(t, "dev")
	if v = l.app.inheritView(l.loja); !v.Options[0].On || !v.Options[0].Envs[0].On || v.Options[0].Envs[1].On {
		t.Fatalf("depois de salvar: %+v", v.Options)
	}
	got, _ := captureRun(l.app)
	mustRun(t, l.app, 0, "run", "prd", "--", "node")
	if len(got.Inherits) != 0 {
		t.Fatal("prd foi desmarcado e herdou")
	}
	vaultEnv(t, l.app, "github.com/voce/loja", ".env.hml.enc", "hml", "OWN="+cOwn+"\n")
	mustRun(t, l.app, 0, "run", "hml", "--", "node")
	if !slices.Equal(got.InheritNew, []string{"comuns · hml"}) {
		t.Fatalf("o ambiente novo não entrou com aviso: %v", got.InheritNew)
	}

	// One level: who inherits is not offered; who is an origin cannot inherit.
	painel := regProjectFor(t, l.app, "painel", "local/painel")
	for _, o := range l.app.inheritView(painel).Options {
		if o.ID == l.loja {
			t.Fatal("um projeto que herda foi oferecido como origem")
		}
	}
	if _, err := l.app.setInherit(painel, map[string][]string{l.loja: nil}); err == nil {
		t.Fatal("herdou de quem já herda")
	}
	if _, err := l.app.setInherit(l.comuns, map[string][]string{painel: nil}); err == nil {
		t.Fatal("uma origem passou a herdar")
	}
	if v := l.app.inheritView(l.comuns); !slices.Equal(v.Heirs, []string{"loja"}) {
		t.Fatalf("herdeiros: %v", v.Heirs)
	}
	for _, bad := range []map[string][]string{{l.loja: nil}, {"naoexiste": nil}} {
		if _, err := l.app.setInherit(l.loja, bad); err == nil {
			t.Fatalf("aceitou %v", bad)
		}
	}
	// Every environment unchecked is the same as not marked.
	l.link(t)
	if reg, _, _ := l.app.loadRegistry(); len(reg.Projects[l.loja].Inherit) != 0 {
		t.Fatal("ligação sem nenhum ambiente ficou")
	}
}

// T320: who inherits, for the warning before deleting, and the names of the
// project page.
func TestT320HeirsAndNames(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	if h := l.app.heirs(l.comDev); !slices.Equal(h, []string{"loja · dev"}) {
		t.Fatalf("herdeiros de dev: %v", h)
	}
	if h := l.app.heirs(l.comPrd); len(h) != 0 {
		t.Fatalf("herdeiros de prd: %v", h)
	}
	if h := l.app.entryHeirs("local/comuns"); !slices.Equal(h, []string{"loja"}) {
		t.Fatalf("herdeiros do projeto: %v", h)
	}
	vars, problem := l.app.inheritedNames(l.lojaDev)
	if problem != "" || len(vars) != 1 || vars[0].Name != "REDIS" || vars[0].From != "comuns · dev" {
		t.Fatalf("nomes: %v %q", vars, problem)
	}
	_ = os.Remove(l.comDev)
	if _, problem = l.app.inheritedNames(l.lojaDev); !strings.Contains(problem, "comuns · dev") {
		t.Fatalf("problema: %q", problem)
	}
}

// T320: joining keeps the inheritance: the heirs follow the project that
// stays, and the links of the absorbed one come only for its environments.
func TestT320Join(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev", "prd")
	base := regProjectFor(t, l.app, "base", "local/base")
	if _, err := l.app.joinProjects(base, l.comuns); err != nil {
		t.Fatal(err)
	}
	got, env := captureRun(l.app)
	mustRun(t, l.app, 0, "run", "dev", "--", "node")
	if !envContains(*env, "REDIS", cCommon) || got.Inherits[0].Label != "base" {
		t.Fatalf("depois de juntar a origem: %+v", got.Inherits)
	}
	vaultEnv(t, l.app, "local/site", "hml.env.enc", "hml", "SITE=1\n")
	vaultEnv(t, l.app, "local/base", "hml.env.enc", "hml", "REDIS="+cCommon+"\n")
	site := regProjectFor(t, l.app, "site", "local/site")
	if _, err := l.app.joinProjects(site, l.loja); err != nil {
		t.Fatal(err)
	}
	reg, _, _ := l.app.loadRegistry()
	h := reg.Projects[site].Inherit
	if len(h) != 1 || h[0].Skips("dev") || !h[0].Skips("hml") {
		t.Fatalf("herança depois de juntar: %+v", h)
	}
}

// T321: the editor shows the inherited variables read only, a save never
// writes them, even with a forged form, and Editar em… opens the origin's own
// request.
func TestT321Edit(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	before, _ := os.ReadFile(l.comDev)
	opened := make(chan string, 1)
	first := true
	drive := editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		if !first {
			_, csrf := getPage(t, client, base)
			opened <- "ok"
			post(t, client, base+"/cancel", url.Values{"csrf": {csrf}})
			return
		}
		first = false
		page, csrf := getPage(t, client, base)
		if !strings.Contains(page, `data-dica="Editar em comuns · dev"`) || !strings.Contains(page, `value="REDIS" readonly`) {
			t.Error("a herdada não aparece só para leitura")
		}
		ask := func(n, header string) (int, string) {
			req, _ := http.NewRequest(http.MethodPost, base+"/origem", strings.NewReader(url.Values{"csrf": {csrf}, "n": {n}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-EnvGuard", header)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(b)
		}
		for _, n := range []string{"9", "-1", "x", ""} {
			if code, _ := ask(n, "fetch"); code != http.StatusBadRequest {
				t.Errorf("linha %q = %d", n, code)
			}
		}
		if code, _ := ask("0", ""); code != http.StatusBadRequest {
			t.Errorf("sem o cabeçalho = %d", code)
		}
		if code, b := ask("0", "fetch"); code != http.StatusOK || !strings.Contains(b, "comuns · dev") || strings.Contains(b, "EGCAN") {
			t.Errorf("Editar em… = %d %s", code, b)
		}
		<-opened
		form := url.Values{"csrf": {csrf}, "o0": {"OWN"}, "k0": {"OWN"}, "v0": {cOwn}, "o1": {"SAME"}, "k1": {"SAME"}, "v1": {cSame},
			"o2": {"REDIS"}, "k2": {"REDIS"}, "v2": {"forjado"}, "nk0": {"NOVA"}, "nv0": {"1"}}
		post(t, client, base+"/save", form)
	})
	l.app.EditReleaser = drive
	mustRun(t, l.app, 0, "edit", "dev")
	got := decryptFile(t, l.lojaDev, deviceIdentity(t, l.app))
	if _, has := got["REDIS"]; has || got["OWN"] != cOwn || got["NOVA"] != "1" {
		t.Fatalf("o arquivo ganhou a herdada, ou perdeu as próprias (%d variáveis)", len(got))
	}
	if after, _ := os.ReadFile(l.comDev); string(after) != string(before) {
		t.Fatal("a origem foi gravada")
	}
	asked := 0
	events, _ := audit.ReadAll(l.app.AuditPath)
	for _, ev := range events {
		if f, _ := ev.Fields["file"].(string); ev.Type == "requested" && ev.Fields["op"] == "edit" && sameFile(f, l.comDev) {
			asked++
		}
	}
	if asked != 1 {
		t.Fatalf("pedidos próprios da origem = %d", asked)
	}
	assertNoCanaryInAudit(t, l.app, cOwn, cCommon, cSame)
}

// T321: a broken origin never keeps the person from editing the file itself.
func TestT321EditWithBrokenOrigin(t *testing.T) {
	l := inheritSetup(t)
	l.link(t, "dev")
	_ = os.Remove(l.comDev)
	opened := false
	l.app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		page, csrf := getPage(t, client, base)
		opened = strings.Contains(page, "As variáveis herdadas não puderam ser abertas.") && strings.Contains(page, "comuns · dev")
		post(t, client, base+"/cancel", url.Values{"csrf": {csrf}})
	})
	l.app.Main([]string{"edit", "dev"})
	if !opened {
		t.Fatal("o editor não abriu com o aviso")
	}
}

// T322: Baixar uma cópia takes the inherited variables along, unless the
// person unchecks them; the approval lists the origins.
func TestT322Export(t *testing.T) {
	for _, with := range []bool{true, false} {
		l := inheritSetup(t)
		l.link(t, "dev")
		var got []byte
		l.app.ExportReleaser = exportReleaserWith(t, testGrant, nil, func(t *testing.T, client *http.Client, base string) {
			page, csrf := getPage(t, client, base)
			if !strings.Contains(page, `name="herdadas" value="sim" checked`) || !strings.Contains(page, "comuns · dev") {
				t.Error("a página não oferece as herdadas já marcadas")
			}
			form := url.Values{"csrf": {csrf}, "formato": {"texto_puro"}, "entendo": {"sim"}}
			if with {
				form.Set("herdadas", "sim")
			}
			_, got = download(t, client, base+"/baixar", form)
		})
		if _, err := l.app.exportFiles(context.Background(), opExport, []string{l.lojaDev}, "teste"); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(got), "REDIS="+cCommon) != with || !strings.Contains(string(got), "SAME="+cSame) || strings.Contains(string(got), "fromcommon") {
			t.Fatalf("com herdadas = %v: cópia errada", with)
		}
		assertNoCanaryInAudit(t, l.app, cOwn, cCommon, cSame)
	}
}
