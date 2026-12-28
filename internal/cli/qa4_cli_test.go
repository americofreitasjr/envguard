package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Quarta rodada da bateria de QA (grupo cli).

// Item 2 (achado 75): the protected files found in a searched folder are kept
// too, not looked for again on each visit to the Cofre page.
func TestScanEncCacheKeepsSearch(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "a"), 0o700)
	_ = os.MkdirAll(filepath.Join(dir, "b"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "a", ".env.enc"), []byte("x"), 0o600)
	if got, _ := scanEnc(dir); len(got) != 1 {
		t.Fatalf("primeira busca: %v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "b", ".env.enc"), []byte("x"), 0o600)
	if got, _ := scanEnc(dir); len(got) != 1 {
		t.Fatalf("a pasta foi varrida de novo: %v", got)
	}
	old := scanTTL
	scanTTL = 0
	defer func() { scanTTL = old }()
	if got, _ := scanEnc(dir); len(got) != 2 {
		t.Fatalf("depois do prazo: %v", got)
	}
}

// Item 5: a request started on the home says so in "Quem pediu", and the
// folder the home was opened in leaves the details.
func TestPageRequestSaysHome(t *testing.T) {
	app, _, _ := newTestApp(t, t.TempDir())
	req, err := app.pageReq(request.NewNoFile("config", []string{"config", "reauth", "5 minutos"}))
	if err != nil || req.Cwd == "" || (len(req.Origin) > 0 && req.Origin[0] == originHome) {
		t.Fatalf("fora do EnvGuard: %v %+v", err, req)
	}
	app.send = &gitQueue{a: app}
	req, err = app.pageReq(request.NewNoFile("config", []string{"config", "reauth", "5 minutos"}))
	if err != nil || req.Cwd != "" || len(req.Origin) == 0 || req.Origin[0] != originHome {
		t.Fatalf("pelo EnvGuard: %v cwd=%q origem=%v", err, req.Cwd, req.Origin)
	}
	// Once: a request that already says it came from a page keeps it.
	req.Origin = []string{originEditor}
	if req, _ = app.pageReq(req, nil); len(req.Origin) != 1 {
		t.Fatalf("origem repetida: %v", req.Origin)
	}
}

// B1: Proteger on the home does not end with the terminal's notice about
// the options of init.
func TestProtectWithoutTerminalNotice(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	proj := filepath.Join(t.TempDir(), "site")
	_ = os.MkdirAll(proj, 0o755)
	_ = os.WriteFile(filepath.Join(proj, ".env"), []byte("API_KEY=EGCAN-qa4-b1aa\n"), 0o600)
	out.Reset()
	msg, err := app.protect(proj)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg, "próxima versão") || strings.Contains(msg, "aviso:") || !strings.Contains(msg, "Sem chave de recuperação") {
		t.Fatalf("aviso do terminal no Feito: %q", msg)
	}
	// The terminal still warns.
	_ = os.WriteFile(filepath.Join(proj, "dev.env"), []byte("B=EGCAN-qa4-b1bb\n"), 0o600)
	app.Getwd = func() (string, error) { return proj, nil }
	chdirTemp(t, proj)
	out.Reset()
	mustRun(t, app, 0, "init", "--yes", "dev.env")
	if !strings.Contains(out.String(), "as opções do envguard init saem") {
		t.Fatalf("o terminal perdeu o aviso: %s", out.String())
	}
}

// B2: the same rename sent twice says what the first did, never "X agora se
// chama X", and writes nothing more.
func TestRenameTwiceSaysOldName(t *testing.T) {
	app, tmp := vaultProject(t, "", "SECRET=EGCAN-qa4-b2aa\n")
	mustRun(t, app, 0, "init", "--yes", "--nome", "site")
	id := app.regFind(tmp).ID
	msg, err := app.renameProject(id, "site-institucional")
	if err != nil || msg != "site agora se chama site-institucional." {
		t.Fatalf("primeira: %v %q", err, msg)
	}
	before, _ := audit.ReadAll(app.AuditPath)
	msg, err = app.renameProject(id, "site-institucional")
	if err != nil || msg != "site agora se chama site-institucional." {
		t.Fatalf("segunda: %v %q", err, msg)
	}
	if after, _ := audit.ReadAll(app.AuditPath); len(after) != len(before) {
		t.Fatal("a segunda vez gravou outro evento")
	}
}

// B3 e B6: the files of an approval and the lines of the terminal name the
// project ("site-institucional · .env.enc", "Arquivos sem projeto · dev.env.enc"),
// never the vault's folder.
func TestFilesNamedByProject(t *testing.T) {
	app, tmp := vaultProject(t, "", "SECRET=EGCAN-qa4-b3aa\n")
	mustRun(t, app, 0, "init", "--yes", "--nome", "site")
	id := app.regFind(tmp).ID
	if _, err := app.renameProject(id, "site-institucional"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(app.VaultPath, "local", "site", ".env.enc")
	org := filepath.Join(app.VaultPath, "a-organizar", "dev.env.enc")
	_ = os.MkdirAll(filepath.Dir(org), 0o700)
	data, _ := os.ReadFile(file)
	_ = os.WriteFile(org, data, 0o600)
	req, err := app.pageReq(request.NewBatch("delete", []string{file, org}, []string{"excluir", "2"}))
	if err != nil {
		t.Fatal(err)
	}
	if req.Files[0].Label != "site-institucional · .env.enc" || req.Files[1].Label != "Arquivos sem projeto · dev.env.enc" {
		t.Fatalf("rótulos: %+v", req.Files)
	}
	if got := app.vaultLabel("a-organizar/dev.env.enc"); got != "Arquivos sem projeto · dev.env.enc" {
		t.Fatalf("vaultLabel: %q", got)
	}
	// The audit names the project by its name now (item 12).
	ev := audit.Event{Type: "requested", Fields: map[string]any{"op": "edit", "vault": "local/site/.env.enc"}}
	if got := app.auditSummary(ev); got != "editar · site-institucional · .env.enc" {
		t.Fatalf("resumo: %q", got)
	}
}

// B5: connecting to a repository that already has a vault keeps the name
// given in this computer's setup.
func TestVaultRemoteKeepsOwnName(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-qa4-b5aa\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)

	tmpB := t.TempDir()
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	gitT(t, tmpB, "init", "-q")
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	devB := mustDevice(t, appB)
	if err := appB.vaultRepo(devB).Ensure(); err != nil {
		t.Fatal(err)
	}
	appB.setComputerName(appB.vaultRepo(devB), devB.Recipient(), "Notebook da Ana")
	mustRun(t, appB, 0, "vault", "remote", bare)
	if got := appB.machineName(); got != "Notebook da Ana" {
		t.Fatalf("nome depois de conectar: %q", got)
	}
}

// B4: on a computer that has not received access yet, the recovery key the
// vault records is not listed as a computer, and Tirar acesso refuses it.
func TestRecoveryKeyNotAComputer(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-qa4-b4aa\n")
	approveAll(app)
	mustRun(t, app, 0, "recovery", "create", "--out", filepath.Join(t.TempDir(), "rec.txt"))
	mustRun(t, app, 0, "init", "--yes")
	app.publishRecovery(mustDevice(t, app))
	rec := vaultRecovery(app.VaultPath)
	if rec == "" {
		t.Fatal("cofre sem a chave de recuperação")
	}
	// Computer B shares the vault folder but opens nothing in it.
	appB, _, _ := newTestApp(t, t.TempDir())
	appB.VaultPath = app.VaultPath
	chdirTemp(t, t.TempDir())
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	chdirTemp(t, tmp)
	hv := &homeVault{a: appB}
	for _, c := range hv.view(nil, nil).Computers {
		if c.Key == rec {
			t.Fatalf("chave de recuperação listada como computador: %+v", c)
		}
	}
	if _, err := hv.revoke(nil, rec); !errors.Is(err, errRecoveryKey) {
		t.Fatalf("Tirar acesso da recuperação: %v", err)
	}
}

// Itens 12 e 20: the audit summary names the project and the window in the
// words of the approval; a join says which projects.
func TestAuditSummaryWords(t *testing.T) {
	ev := func(typ string, f map[string]any) audit.Event { return audit.Event{Type: typ, Fields: f} }
	cases := []struct {
		ev   audit.Event
		want string
	}{
		{ev("requested", map[string]any{"op": "edit", "vault": "local/loja-api/.env.enc"}), "editar · loja-api · .env.enc"},
		{ev("requested", map[string]any{"op": "edit", "vault": "github.com/voce/api/dev.env.enc", "project_name": "API"}), "editar · API · dev.env.enc"},
		{ev("requested", map[string]any{"op": "delete", "vault": "a-organizar/x.env.enc"}), "excluir · Arquivos sem projeto · x.env.enc"},
		{ev("config", map[string]any{"reauth_window_sec": float64(0)}), "nova autenticação a cada pedido"},
		{ev("config", map[string]any{"reauth_window_sec": float64(300)}), "sem nova autenticação por 5 minutos"},
		{ev("projects", map[string]any{"action": "join", "project_name": "pagamentos", "from_name": "novo-a"}), "novo-a juntado a pagamentos"},
		{ev("projects", map[string]any{"action": "join"}), "projetos juntados"},
		{ev("init", map[string]any{"vault": "local/pagamentos/.env.enc"}), "pagamentos · .env.enc"},
	}
	for _, c := range cases {
		if got := shortField(c.ev); got != c.want {
			t.Errorf("%v: %q, quero %q", c.ev.Fields, got, c.want)
		}
	}
}

// Itens 1 e 3: the text after Juntar says which default stays, the one the
// CLI keeps; the home shows this text as it is.
func TestJoinDefaultNoteCases(t *testing.T) {
	cases := []struct{ own, lost, want string }{
		{".env.enc", "dev.env.enc", " O ambiente padrão do projeto continua .env.enc; o dev.env.enc de novo-a deixou de ser o padrão (troque em Usar como ambiente padrão)."},
		{"", "dev.env.enc", " O ambiente padrão do projeto passa a ser dev.env.enc, que era o de novo-a."},
		{".env.enc", ".env.enc", ""},
		{".env.enc", "", ""},
	}
	for _, c := range cases {
		if got := joinDefaultNote("novo-a", c.own, c.lost); got != c.want {
			t.Errorf("%q/%q: %q", c.own, c.lost, got)
		}
	}
}

// Item 13: Desinstalar from the window leaves the window's browser folder
// for when the window closes, instead of "não foi possível remover".
func TestUninstallProfileAfterWindow(t *testing.T) {
	app, _, _ := newTestApp(t, t.TempDir())
	u := newHomeUninstall(app)
	calls := 0
	u.clearProfile = func() error {
		calls++
		if calls < 3 {
			return appwindow.ErrInUse
		}
		return nil
	}
	u.profileLater = filepath.Join(t.TempDir(), "envguard", "navegador")
	start := time.Now()
	u.finishProfile(10 * time.Second)
	if calls != 3 || u.profileLater != "" || time.Since(start) > 5*time.Second {
		t.Fatalf("calls=%d resta=%q", calls, u.profileLater)
	}
}

// The window sentence keeps its words in the terminal.
func TestWindowSentenceInTerminal(t *testing.T) {
	app, _ := vaultProject(t, "", "SECRET=EGCAN-qa4-w0aa\n")
	approveAll(app)
	out := outOf(app)
	out.Reset()
	if code := app.setReauthWindow(300); code != 0 {
		t.Fatalf("código %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "Pronto: sem novo login por 5 minutos.") ||
		!strings.Contains(out.String(), "depois de aprovar com o login, run e edit") || strings.Contains(out.String(), "código") {
		t.Fatalf("saída: %s", out.String())
	}
	if dev, _ := keystore.Load(app.DevicePath); dev.Config.ReauthWindowSec != 300 {
		t.Fatal("intervalo não gravado")
	}
}

// Verificação da 4ª rodada: com a própria chave de recuperação abrindo os
// arquivos, a chave que o repositório registra como recuperação (não
// assinada) não esconde um computador nem impede Tirar acesso.
func TestVaultRecoveryCannotHideComputer(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-qa4-hide\n")
	approveAll(app)
	mustRun(t, app, 0, "recovery", "create", "--out", filepath.Join(t.TempDir(), "rec.txt"))
	mustRun(t, app, 0, "init", "--yes")
	other, _ := age.GenerateX25519Identity()
	pub := other.Recipient().String()
	mustRun(t, app, 0, "recipients", "add", pub, "--cofre")
	app.updateNames(&vault.Repo{Dir: app.VaultPath}, func(n map[string]string) { n[recoveryEntry] = pub })
	if vaultRecovery(app.VaultPath) != pub || !opensAll(&vault.Repo{Dir: app.VaultPath}, pub) {
		t.Fatal("cenário: a chave do outro computador devia estar registrada e abrir tudo")
	}
	hv := &homeVault{a: app}
	found := false
	for _, c := range hv.view(nil, nil).Computers {
		found = found || c.Key == pub
	}
	if !found {
		t.Fatal("o computador sumiu de Computadores com acesso")
	}
	if _, err := hv.revoke(nil, pub); errors.Is(err, errRecoveryKey) {
		t.Fatalf("Tirar acesso recusado: %v", err)
	}
}

// Reteste da 4ª rodada: o resumo de uma exportação de um arquivo diz o projeto.
func TestExportSummaryNamesProject(t *testing.T) {
	ev := audit.Event{Type: "requested", Fields: map[string]any{"op": "export", "file": "/c/x/.env.enc",
		"files": []any{map[string]any{"path": "/c/x/.env.enc", "label": "loja-api · .env.enc"}}}}
	if got := summaryOf(ev, vaultRelLabel); got != "baixar uma cópia · loja-api · .env.enc" {
		t.Errorf("resumo = %q", got)
	}
}

// B9 do manual: conectar o repositório já grava a chave de recuperação no
// computadores.json, sem esperar a home abrir de novo.
func TestVaultRemotePublishesRecovery(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-qa4-b9aa\n")
	approveAll(app)
	mustRun(t, app, 0, "recovery", "create", "--out", filepath.Join(t.TempDir(), "rec.txt"))
	mustRun(t, app, 0, "init", "--yes")
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	if got, want := vaultRecovery(app.VaultPath), mustDevice(t, app).Config.RecoveryRecipient; got == "" || got != want {
		t.Fatalf("recuperação no cofre = %q, quero %q", got, want)
	}
}
