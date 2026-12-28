package cli

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// autoApprover faz o papel da pessoa no navegador: configura o computador na
// página do setup com o app autenticador e aprova cada pedido com um código
// novo (um passo de 30 s depois do anterior, porque cada código vale uma vez).
// Quando a aprovação continua numa página (editor, exportação), next age nela.
type autoApprover struct {
	t      *testing.T
	c      *http.Client
	mu     sync.Mutex
	now    time.Time
	secret string
	next   func(c *http.Client, page string)
	wg     sync.WaitGroup
	count  int
}

func (a *autoApprover) clock() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now
}

func (a *autoApprover) code() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = a.now.Add(totp.Period * time.Second)
	c, err := totp.Code(a.secret, a.now)
	if err != nil {
		a.t.Error(err)
	}
	return c
}

// postPage pega o csrf da página e envia a ação; devolve o endereço final
// (depois dos redirecionamentos) e o corpo.
func (a *autoApprover) postPage(page, action string, form url.Values) (string, string) {
	m := csrfFieldRE.FindStringSubmatch(a.get(page))
	if m == nil {
		a.t.Errorf("csrf não encontrado em %s", page)
		return "", ""
	}
	form.Set("csrf", m[1])
	resp, err := a.c.PostForm(page+"/"+action, form)
	if err != nil {
		a.t.Error(err)
		return "", ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.Request.URL.String(), string(b)
}

func (a *autoApprover) get(u string) string {
	resp, err := a.c.Get(u)
	if err != nil {
		a.t.Error(err)
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func (a *autoApprover) open(u string) error {
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		if strings.Contains(u, "/s/") {
			a.setup(u)
			return
		}
		a.mu.Lock()
		a.count++
		next := a.next
		a.next = nil
		a.mu.Unlock()
		final, body := a.postPage(u, "approve", url.Values{"code": {a.code()}})
		if next != nil {
			if !strings.Contains(final, "/e/") {
				a.t.Errorf("a aprovação não continuou na página da operação: %s %.200s", final, body)
				return
			}
			next(a.c, final)
		}
	}()
	return nil
}

func (a *autoApprover) setup(u string) {
	a.postPage(u, "choose", url.Values{"method": {"totp"}})
	m := totpKeyRE.FindStringSubmatch(a.get(u))
	if m == nil {
		a.t.Error("chave do app ausente na página do setup")
		return
	}
	a.mu.Lock()
	a.secret = strings.ReplaceAll(m[1], " ", "")
	a.mu.Unlock()
	a.postPage(u, "totp", url.Values{"code": {a.code()}})
	a.postPage(u, "vault", url.Values{"cofre": {"novo"}})
	a.postPage(u, "recovery", url.Values{"action": {"guardar"}, "lugar": {keySystem().Downloads()}})
	a.postPage(u, "recovery", url.Values{"action": {"finish"}, "nome": {"Notebook da Ana"}})
}

// findFile acha um arquivo pelo nome dentro do cofre.
func findFile(t *testing.T, root, name string) string {
	t.Helper()
	var found string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == name && !strings.Contains(p, string(filepath.Separator)+".git"+string(filepath.Separator)) {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("%s não está em %s", name, root)
	}
	return found
}

// TestSmokeJourney percorre a jornada inteira com aprovação automática pelo
// app autenticador, como a pessoa faria: setup, proteger, rodar, editar, tags,
// juntar, renomear, exportar, excluir, conectar o repositório, dar e tirar
// acesso, recuperar num computador novo. No fim, a auditoria de cada
// computador está íntegra, o log abre e nenhum valor apareceu numa saída
// (os invariantes de newTestApp conferem de novo na limpeza).
func TestSmokeJourney(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	const (
		cSecret = "ENVGUARD_CANARY_e2e_secret_a1"
		cEdited = "ENVGUARD_CANARY_e2e_edited_b2"
		cAdded  = "ENVGUARD_CANARY_e2e_added_c3"
		cDev    = "ENVGUARD_CANARY_e2e_dev_d4"
		cPrd    = "ENVGUARD_CANARY_e2e_prd_e5"
	)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	ap := &autoApprover{t: t, c: &http.Client{Timeout: 10 * time.Second}, now: time.Unix(1_800_000_000, 0)}
	app.Now = ap.clock
	app.OpenBrowser = ap.open
	step := func(name string) { t.Helper(); ap.wg.Wait(); t.Logf("ok: %s", name) }

	// 1. Setup com o app autenticador, cofre novo e chave de recuperação.
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup")
	step("setup")
	rec := mustDevice(t, app).Config.RecoveryFile
	if !fileExists(rec) || filepath.Dir(rec) != keySystem().Downloads() {
		t.Fatalf("chave de recuperação não foi gravada no lugar escolhido: %q", rec)
	}

	// 2. Proteger o .env do projeto loja (vai para o cofre).
	proj := filepath.Join(t.TempDir(), "loja")
	_ = os.MkdirAll(proj, 0o755)
	gitT(t, proj, "init", "-q")
	chdirTemp(t, proj)
	if err := os.WriteFile(".env", []byte("SECRET="+cSecret+"\nOTHER=valor-comum\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--yes", "--nome", "loja")
	if fileExists(filepath.Join(proj, ".env")) {
		t.Fatal(".env continua no projeto")
	}
	mainEnc := findFile(t, app.VaultPath, ".env.enc")
	step("init")

	// 3. Rodar: o valor chega só ao processo.
	var env []string
	app.Exec = func(argv, e []string) (int, error) { env = append([]string(nil), e...); return 0, nil }
	mustRun(t, app, 0, "run", "--", "node", "server.js")
	if !envContains(env, "SECRET", cSecret) {
		t.Fatal("run: o segredo não chegou ao processo")
	}
	step("run")

	// 4. Editar no navegador: troca um valor e cria outro.
	ap.next = func(c *http.Client, page string) {
		m := csrfFieldRE.FindStringSubmatch(ap.get(page))
		if m == nil {
			t.Error("editor sem csrf")
			return
		}
		resp, err := c.PostForm(page+"/save", url.Values{"csrf": {m[1]},
			"o0": {"SECRET"}, "k0": {"SECRET"}, "v0": {cEdited},
			"o1": {"OTHER"}, "k1": {"OTHER"}, "v1": {"valor-comum"},
			"nk0": {"ADDED"}, "nv0": {cAdded}})
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "salvas") {
			t.Errorf("salvar no editor = %d %.300s", resp.StatusCode, b)
		}
	}
	mustRun(t, app, 0, "edit")
	step("edit")
	mustRun(t, app, 0, "run", "--", "node")
	if !envContains(env, "SECRET", cEdited) || !envContains(env, "ADDED", cAdded) {
		t.Fatal("run depois do edit: valores antigos")
	}
	step("run depois do edit")

	// 5. Tags: dev.env vira a tag dev; trocar para hml; run por tag.
	_ = os.WriteFile("dev.env", []byte("DB_URL="+cDev+"\n"), 0o600)
	mustRun(t, app, 0, "init", "--yes", "dev.env")
	devEnc := findFile(t, app.VaultPath, "dev.env.enc")
	mustRun(t, app, 0, "run", "dev", "--", "node")
	if !envContains(env, "DB_URL", cDev) {
		t.Fatal("run dev: valor errado")
	}
	if _, err := app.setTag(devEnc, "hml"); err != nil {
		t.Fatalf("trocar a tag: %v", err)
	}
	env = nil
	mustRun(t, app, 0, "run", "hml", "--", "node")
	if !envContains(env, "DB_URL", cDev) {
		t.Fatal("run hml: valor errado")
	}
	step("tags")

	// 6. Juntar com o projeto da outra pasta, depois renomear.
	into := app.regFind(proj).ID
	other := filepath.Join(t.TempDir(), "loja-wsl")
	_ = os.MkdirAll(other, 0o755)
	gitT(t, other, "init", "-q")
	chdirTemp(t, other)
	_ = os.WriteFile("prd.env", []byte("PAY_KEY="+cPrd+"\n"), 0o600)
	mustRun(t, app, 0, "init", "--yes", "--nome", "loja-wsl", "prd.env")
	from := app.regFind(other).ID
	if into == "" || from == "" || from == into {
		t.Fatalf("projetos: into=%q from=%q", into, from)
	}
	if _, err := app.joinProjects(into, from); err != nil {
		t.Fatalf("juntar: %v", err)
	}
	if app.regFind(other).ID != into {
		t.Fatal("a pasta não seguiu o projeto juntado")
	}
	if _, err := app.renameProject(into, "loja-api"); err != nil {
		t.Fatalf("renomear: %v", err)
	}
	prdEnc := findFile(t, app.VaultPath, "prd.env.enc")
	step("juntar e renomear")

	// 7. Exportar um arquivo em texto puro (a única saída com valores).
	var exported []byte
	ap.next = func(c *http.Client, page string) {
		m := csrfFieldRE.FindStringSubmatch(ap.get(page))
		if m == nil {
			t.Error("exportação sem csrf")
			return
		}
		resp, err := c.PostForm(page+"/baixar", url.Values{"csrf": {m[1]}, "formato": {"texto_puro"}, "entendo": {"sim"}})
		if err != nil {
			t.Error(err)
			return
		}
		exported, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("download = %d %v", resp.StatusCode, resp.Header)
		}
	}
	if _, err := app.exportFiles(context.Background(), opExport, []string{mainEnc}, originHome); err != nil {
		t.Fatalf("exportar: %v", err)
	}
	step("exportar") // o download termina de chegar depois que a CLI encerra a página
	if !strings.Contains(string(exported), "SECRET="+cEdited) {
		t.Fatal("exportação sem o valor atual")
	}

	// 8. Excluir o arquivo de produção.
	if _, err := app.deleteNow([]string{prdEnc}); err != nil {
		t.Fatalf("excluir: %v", err)
	}
	if fileExists(prdEnc) {
		t.Fatal("o arquivo excluído continua no cofre")
	}
	step("excluir")

	// 9. Conectar um repositório bare local ao cofre.
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	hv := &homeVault{a: app}
	if err := hv.test(bare); err != nil {
		t.Fatalf("testar o repositório: %v", err)
	}
	if _, err := hv.connect(nil, bare); err != nil {
		t.Fatalf("conectar: %v", err)
	}
	step("conectar repositório")
	if gitT(t, bare, "rev-list", "--count", "--all") == "0" {
		t.Fatal("o cofre não foi enviado ao repositório")
	}

	// 10. Dar acesso a outro computador, que lê o cofre; depois tirar.
	tmpB := t.TempDir()
	appB, outB, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	pubB := mustDevice(t, appB).Recipient()
	chdirTemp(t, proj)
	if _, err := hv.grant(nil, pubB, "Desktop"); err != nil {
		t.Fatalf("dar acesso: %v", err)
	}
	step("dar acesso")
	chdirTemp(t, tmpB)
	mustRun(t, appB, 0, "vault", "clone", bare)
	if got := decryptFile(t, findFile(t, appB.VaultPath, ".env.enc"), deviceIdentity(t, appB)); got["SECRET"] != cEdited {
		t.Fatal("o outro computador não lê o cofre depois de ganhar acesso")
	}
	chdirTemp(t, proj)
	if _, err := hv.revoke(nil, pubB); err != nil {
		t.Fatalf("tirar acesso: %v", err)
	}
	if hasRecipient(mainEnc, pubB) {
		t.Fatal("o outro computador continua com acesso")
	}
	step("tirar acesso")

	// 11. Recuperação: um computador novo abre o cofre com a chave de
	// recuperação do setup e troca a chave.
	homeC := t.TempDir()
	t.Setenv("HOME", homeC)
	t.Setenv("USERPROFILE", homeC)
	_ = os.MkdirAll(filepath.Join(homeC, "Downloads"), 0o755)
	tmpC := t.TempDir()
	appC, outC, _ := newTestApp(t, tmpC)
	approveAll(appC)
	chdirTemp(t, tmpC)
	mustRun(t, appC, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appC, 0, "vault", "clone", bare)
	if code := appC.recoverVault(rec, true); code != 0 {
		t.Fatalf("recuperar = %d", code)
	}
	if got := decryptFile(t, findFile(t, appC.VaultPath, ".env.enc"), deviceIdentity(t, appC)); got["SECRET"] != cEdited {
		t.Fatal("o computador recuperado não lê o cofre")
	}
	step("recuperação")

	// 12. Fim: auditoria íntegra e log sem erro em cada computador.
	for name, a := range map[string]*App{"A": app, "B": appB, "C": appC} {
		if n, err := audit.Verify(a.AuditPath); err != nil || n == 0 {
			t.Errorf("computador %s: auditoria %d eventos, %v", name, n, err)
		}
		mustRun(t, a, 0, "log", "--verify")
		mustRun(t, a, 0, "log", "-n", "200")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	for _, typ := range []string{"setup", "init", "approved", "executed", "edited", "tag", "projects", "exported", "deleted"} {
		if !hasType(events, typ) {
			t.Errorf("evento %q ausente na auditoria", typ)
		}
	}
	if ap.count < 8 {
		t.Errorf("%d aprovações pelo app autenticador; esperava ao menos 8", ap.count)
	}
	for name, b := range map[string]string{"A": out.String(), "B": outB.String(), "C": outC.String()} {
		if m := canaryRe.FindString(b); m != "" {
			t.Errorf("computador %s: valor %q na saída", name, m)
		}
	}
}
