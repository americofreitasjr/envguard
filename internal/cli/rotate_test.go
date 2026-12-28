package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
)

// rotatePageUser drives the page as the person does.
type rotatePageUser struct {
	t    *testing.T
	c    *http.Client
	u    string
	csrf string
}

func (p *rotatePageUser) get(q string) string {
	p.t.Helper()
	r, err := p.c.Get(p.u + q)
	if err != nil {
		p.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

// do posts on the line of key; "" is an action of the page.
func (p *rotatePageUser) do(path, key string, kv ...string) string {
	p.t.Helper()
	f := url.Values{"csrf": {p.csrf}}
	if key != "" {
		m := regexp.MustCompile(`name="n" value="(\d+)"><input type="hidden" name="chave" value="` + key + `"`).FindStringSubmatch(p.get(""))
		if m == nil {
			p.t.Fatalf("sem a linha de %s", key)
		}
		f.Set("n", m[1])
		f.Set("chave", key)
	}
	for i := 0; i < len(kv); i += 2 {
		f.Set(kv[i], kv[i+1])
	}
	r, err := p.c.PostForm(p.u+path, f)
	if err != nil {
		p.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

// rotateWith runs the roteiro over files with the grant and the person fn.
func rotateWith(t *testing.T, app *App, grant *release.Grant, files []string, fn func(p *rotatePageUser)) (string, error) {
	t.Helper()
	app.ExportReleaser = exportReleaserWith(t, grant, nil, func(t *testing.T, c *http.Client, u string) {
		p := &rotatePageUser{t: t, c: c, u: u}
		p.csrf = regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(p.get(""))[1]
		fn(p)
	})
	return app.rotateFiles(context.Background(), files)
}

func envValue(t *testing.T, app *App, file, key string) string {
	t.Helper()
	enc, _, err := readEnc(file)
	if err != nil {
		t.Fatal(err)
	}
	kvs, err := enc.DecryptAll(deviceIdentity(t, app))
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range kvs {
		if kv.Key == key {
			return kv.Value
		}
	}
	t.Fatalf("%s sem %s", file, key)
	return ""
}

// T336, T338, T339, T341 and T342 (doc 06 §57), on real files: the origin of
// an inherited variable is in the list, once; nothing changes before the box;
// a stop loses nothing; the values never leave the encrypted files; the plan
// never goes to the vault, and is gone at the end.
func TestT339RotateStopAndContinue(t *testing.T) {
	l := inheritSetup(t)
	app := l.app
	l.link(t, "dev", "prd")
	files := []string{l.lojaDev}
	ownOld := envValue(t, app, l.lojaDev, "OWN")
	before, _ := os.ReadFile(l.lojaDev)
	var novo string
	msg, err := rotateWith(t, app, testGrant, files, func(p *rotatePageUser) {
		b := p.get("")
		for _, k := range []string{"OWN", "SAME", "REDIS"} {
			if !strings.Contains(b, `<div class="nome">`+k+`</div>`) {
				t.Errorf("falta %s", k)
			}
		}
		if strings.Count(b, `<div class="nome">REDIS</div>`) != 1 || strings.Contains(b, cOwn) {
			t.Error("a herdada aparece uma vez, na origem, e sem valor")
		}
		b = p.do("/escolher", "OWN", "acao", "gerar")
		novo = regexp.MustCompile(`<div class="nv">.*?<pre>([^<]+)</pre>`).FindStringSubmatch(b)[1]
		if now, _ := os.ReadFile(l.lojaDev); string(now) != string(before) {
			t.Fatal("o projeto mudou antes da caixa")
		}
		p.do("/depois", "")
	})
	if err != nil || !strings.Contains(msg, "0 de 4 chaves conferidas") {
		t.Fatalf("%q %v", msg, err)
	}
	kept, err := os.ReadFile(app.rotationFile())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{novo, ownOld, cOwn, cCommon, `"OWN"`} {
		if strings.Contains(string(kept), s) {
			t.Fatal("o roteiro guardado mostra nome ou valor")
		}
	}
	if v := app.rotationView(); !v.Open || v.Broken || v.Total != 4 {
		t.Fatalf("janela: %+v", v)
	}
	if err := filepath.WalkDir(app.VaultPath, func(p string, d os.DirEntry, err error) error {
		if strings.Contains(p, "roteiro") {
			t.Errorf("o roteiro foi ao cofre: %s", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rotateWith(t, app, testGrant, files, func(*rotatePageUser) { t.Error("abriu dois") }); err == nil {
		t.Fatal("começou outro por cima")
	}
	msg, err = rotateWith(t, app, testGrant, nil, func(p *rotatePageUser) {
		if b := p.get("?ver=0"); !strings.Contains(b, novo) {
			t.Fatal("a nova se perdeu")
		}
		p.do("/marcar", "OWN")
		if envValue(t, app, l.lojaDev, "OWN") != novo {
			t.Fatal("a caixa não trocou")
		}
		p.do("/voltar", "OWN")
		if envValue(t, app, l.lojaDev, "OWN") != ownOld {
			t.Fatal("não voltou à antiga")
		}
		p.do("/marcar", "OWN")
		p.do("/escolher", "REDIS", "acao", "colar")
		p.do("/guardar", "REDIS", "valor", "EGCAN-57colada")
		p.do("/marcar", "REDIS")
		if envValue(t, app, l.comDev, "REDIS") != "EGCAN-57colada" {
			t.Fatal("a origem não mudou")
		}
		for range 2 { // SAME has another value in the origin: two lines
			b := p.get("?mostrar=falta")
			n := regexp.MustCompile(`name="n" value="(\d+)"><input type="hidden" name="chave" value="SAME"`).FindStringSubmatch(b)[1]
			p.do("/escolher", "SAME", "n", n, "acao", "manter")
			p.do("/marcar", "SAME", "n", n)
		}
		if b := p.do("/concluir", "", "geral", "1"); !strings.Contains(b, "Roteiro concluído") {
			t.Fatal("não concluiu")
		}
	})
	if err != nil || msg != "Roteiro concluído: 2 chaves trocadas e 2 mantidas." {
		t.Fatalf("%q %v", msg, err)
	}
	if _, err := os.Stat(app.rotationFile()); !os.IsNotExist(err) {
		t.Fatal("o roteiro ficou no computador")
	}
	if v := app.rotationView(); v.Open || v.Ended == "" || !strings.Contains(v.Result, "2 chaves trocadas") {
		t.Fatalf("janela depois: %+v", v)
	}
	log, _ := os.ReadFile(app.auditPath())
	for _, s := range []string{novo, ownOld, cOwn, cCommon, "EGCAN-57colada"} {
		if strings.Contains(string(log), s) {
			t.Fatal("valor na auditoria")
		}
	}
	if _, err := audit.Verify(app.auditPath()); err != nil {
		t.Error("auditoria")
	}
}

// T338: the places of a line change together or none does; a file changed
// outside is refused; a change stopped in the middle comes back whole.
func TestT338AllOrNone(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "K="+cOwn+"\n")
	mustRun(t, app, 0, "init", "--yes")
	a := vaultEnv(t, app, "local/a", ".env.enc", "dev", "K="+cOwn+"\n")
	b := vaultEnv(t, app, "local/b", ".env.enc", "dev", "K="+cOwn+"\n")
	old := rotateWrite
	defer func() { rotateWrite = old }()
	_, err := rotateWith(t, app, testGrant, []string{a, b}, func(p *rotatePageUser) {
		p.do("/escolher", "K", "acao", "gerar")
		n := 0
		rotateWrite = func(path string, data []byte) error {
			if n++; n == 2 {
				return errors.New("disco cheio")
			}
			return old(path, data)
		}
		if r := p.do("/marcar", "K"); !strings.Contains(r, "nada mudou nos projetos") {
			t.Error("não disse que falhou")
		}
		rotateWrite = old
		if envValue(t, app, a, "K") != cOwn || envValue(t, app, b, "K") != cOwn {
			t.Fatal("mudou só um lugar")
		}
		data, _ := os.ReadFile(b)
		_ = os.WriteFile(b, append(data, "# fora\n"...), 0o644)
		if r := p.do("/marcar", "K"); !strings.Contains(r, "mudou fora deste roteiro") || envValue(t, app, a, "K") != cOwn {
			t.Error("trocou com um arquivo mudado fora")
		}
		_ = os.WriteFile(b, data, 0o644)
		p.do("/depois", "")
	})
	if err != nil {
		t.Fatal(err)
	}
	// As a power cut would leave it: only a has the new value.
	dev, _ := keystore.Load(app.devicePath())
	doc, _ := app.readRotation()
	plan, err := openRotation(doc, dev)
	if err != nil {
		t.Fatal(err)
	}
	enc, _, _ := readEnc(a)
	recips, _ := envfile.ParseRecipients(enc.Recipients)
	_ = enc.Set("K", plan.Items[0].New, recips)
	_ = os.WriteFile(a, enc.MarshalEnc(), 0o644)
	if _, err := rotateWith(t, app, testGrant, nil, func(p *rotatePageUser) {
		if envValue(t, app, a, "K") != cOwn {
			t.Error("ficou pela metade")
		}
		p.do("/marcar", "K")
		p.do("/encerrar", "")
	}); err != nil {
		t.Fatal(err)
	}
	if v := envValue(t, app, a, "K"); v != plan.Items[0].New || v != envValue(t, app, b, "K") {
		t.Error("a nova não vale nos dois")
	}
}

// T340 (R59): the click alone never opens the list; a plan this computer did
// not sign, or changed outside, is refused and can only be discarded.
func TestT340RotateGuards(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/loja.git", "K="+cOwn+"\n")
	mustRun(t, app, 0, "init", "--yes")
	a := vaultEnv(t, app, "local/a", ".env.enc", "dev", "K="+cOwn+"\n")
	other, _ := age.GenerateX25519Identity()
	closed := vaultEnv(t, app, "local/b", ".env.enc", "dev", "K="+cOwn+"\n", other.Recipient())
	if _, err := rotateWith(t, app, &release.Grant{Method: release.MethodConfirm}, []string{a}, func(*rotatePageUser) { t.Error("abriu só com o clique") }); err == nil {
		t.Fatal("sem erro")
	}
	if _, err := os.Stat(app.rotationFile()); !os.IsNotExist(err) {
		t.Fatal("criou o roteiro sem aprovação")
	}
	if _, err := rotateWith(t, app, testGrant, []string{a, closed}, func(p *rotatePageUser) {
		if !strings.Contains(p.get(""), "ficou de fora: este computador não tem acesso") {
			t.Error("o arquivo que não abre foi pulado em silêncio")
		}
		p.do("/escolher", "K", "acao", "gerar")
		p.do("/depois", "")
	}); err != nil {
		t.Fatal(err)
	}
	// Perdi o celular: the new key of this computer opens it too, and only
	// after the signature is made with a key this computer has.
	dev, _ := keystore.Load(app.devicePath())
	novoID, _ := age.GenerateX25519Identity()
	app.rekeyRotation(dev, novoID.Recipient().String())
	next := *dev
	next.Identity = novoID.String()
	doc, _ := app.readRotation()
	if p, err := openRotation(doc, &next); err != nil || p.Items[0].New == "" {
		t.Fatalf("a chave nova não abre: %v", err)
	}
	// Another program writes a plan with a value it knows.
	forged := *doc
	forged.Done = 1
	data, _ := json.Marshal(forged)
	_ = os.WriteFile(app.rotationFile(), data, 0o600)
	if _, err := rotateWith(t, app, testGrant, nil, func(*rotatePageUser) { t.Error("abriu um roteiro alterado") }); !errors.Is(err, errRotationOther) {
		t.Fatalf("%v", err)
	}
	_ = os.WriteFile(app.rotationFile(), []byte("{"), 0o600)
	if v := app.rotationView(); !v.Broken {
		t.Error("a janela não diz que não abre")
	}
	if msg, err := app.dropRotation(); err != nil || !strings.Contains(msg, "descartado") || app.rotationView().Open {
		t.Fatalf("%q %v", msg, err)
	}
	if envValue(t, app, a, "K") != cOwn {
		t.Error("descartar mudou o projeto")
	}
}
