package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// Segunda rodada da bateria de QA (grupo cli).

// Achado 5: the recovery key's errors in the terminal, in Portuguese and
// without the system's or age's message.
func TestCheckRecoveryFileMessages(t *testing.T) {
	tmp := t.TempDir()
	bad := filepath.Join(tmp, "nao-e-chave.env")
	if err := os.WriteFile(bad, []byte("API_KEY=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, _ := age.GenerateX25519Identity()
	good := filepath.Join(tmp, "recuperacao-envguard.txt")
	if err := os.WriteFile(good, []byte(id.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, want string }{
		{filepath.Join(tmp, "nao-existe.txt"), "não achei a chave de recuperação em"},
		{tmp, "é uma pasta"},
		{bad, "não é uma chave de recuperação do EnvGuard"},
	} {
		err := checkRecoveryFile(c.path)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, queria %q", c.path, err, c.want)
			continue
		}
		for _, no := range []string{"no such file", "open ", "identidade inválido", "is a directory"} {
			if strings.Contains(err.Error(), no) {
				t.Errorf("%s: mensagem técnica %q", c.path, err)
			}
		}
	}
	if err := checkRecoveryFile(good); err != nil {
		t.Fatalf("chave boa recusada: %v", err)
	}
}

// Achados 13, 45, 69 e 140: singular and plural, never "(s)".
func TestPluralTexts(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{count(1, "arquivo", "arquivos"), "1 arquivo"},
		{count(2, "arquivo", "arquivos"), "2 arquivos"},
		{count(0, "variável", "variáveis"), "0 variáveis"},
		{theVars(1), "a variável"},
		{theVars(3), "as 3 variáveis"},
	} {
		if c.got != c.want {
			t.Errorf("%q, queria %q", c.got, c.want)
		}
	}
	ev := audit.Event{Type: "exported", Fields: map[string]any{"files": []any{"/a/.env.enc"}}}
	if got := shortField(ev); strings.Contains(got, "(s)") {
		t.Errorf("resumo com (s): %q", got)
	}
}

// Achado 30: a project without remote takes its folder's name as it is.
func TestNewProjectNameFromFolder(t *testing.T) {
	if got := newProjectName("local/Pasta_com_espa_o_e_a__o", "/home/ana/projetos/Pasta com espaço e ação"); got != "Pasta com espaço e ação" {
		t.Fatalf("nome = %q", got)
	}
	if got := newProjectName("github.com/ana-exemplo/site", "/home/ana/src/meu-site"); got != "site" {
		t.Fatalf("nome com repositório = %q", got)
	}
}

// Achado 75: the search for project folders stops at its limits.
func TestFindGitRootsLimits(t *testing.T) {
	tmp := t.TempDir()
	for _, d := range []string{"a/.git", "b/.git", "c/.git", "d/.git"} {
		if err := os.MkdirAll(filepath.Join(tmp, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := findGitRoots(tmp, 4); len(got) != 4 {
		t.Fatalf("sem limite: %v", got)
	}
	old := findRootsMaxDirs
	findRootsMaxDirs = 3
	defer func() { findRootsMaxDirs = old }()
	if got := findGitRoots(tmp, 4); len(got) >= 4 {
		t.Fatalf("passou do limite de pastas: %v", got)
	}
	findRootsMaxDirs = old
	// A deadline already gone stops the walk at the first check.
	many := filepath.Join(tmp, "muitas")
	for i := 0; i < 200; i++ {
		_ = os.MkdirAll(filepath.Join(many, "p"+strconv.Itoa(i), ".git"), 0o700)
	}
	if got := findGitRootsUntil(tmp, 4, time.Now().Add(-time.Second)); len(got) >= 204 {
		t.Fatalf("prazo: %v", got)
	}
}

// Achados 77, 78 e 79: recipients --cofre with a key that changes nothing
// asks no approval; removing this computer's own key says so in the request.
func TestRecipientsVaultRefusesNoChange(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-qa2-77\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	self := mustDevice(t, app).Recipient()
	before, _ := audit.ReadAll(app.AuditPath)

	out := app.Stdout.(interface{ String() string })
	mustRun(t, app, 0, "recipients", "add", self, "--cofre")
	if !strings.Contains(out.String(), "já tem acesso ao cofre") {
		t.Fatalf("sem aviso de acesso já dado:\n%s", out.String())
	}
	other, _ := age.GenerateX25519Identity()
	mustRun(t, app, 1, "recipients", "remove", other.Recipient().String(), "--cofre")
	if after, _ := audit.ReadAll(app.AuditPath); len(after) != len(before) {
		t.Fatalf("pedido sem mudança chegou à auditoria: %d → %d", len(before), len(after))
	}

	// This computer's key: the request carries the mark after the key.
	mustRun(t, app, 0, "recipients", "add", other.Recipient().String(), "--cofre")
	knownDoor(t, app, other.Recipient().String())
	mustRun(t, app, 0, "recipients", "remove", self, "--cofre")
	events, _ := audit.ReadAll(app.AuditPath)
	var argv string
	for _, ev := range events {
		if ev.Type == "requested" && ev.Fields["op"] == "recipients-remove" {
			argv = stringify(ev.Fields)
		}
	}
	if !strings.Contains(argv, thisComputerMark) {
		t.Fatalf("pedido sem a marca deste computador: %s", argv)
	}
}

// Achado 15: the setup that ends well opens the home in the same process.
func TestSetupOpensHomeAfter(t *testing.T) {
	app, _, _ := newTestApp(t, t.TempDir())
	opened := 0
	app.homeAfterSetup = func() int { opened++; return 0 }
	if code := app.openHomeAfterSetup(); code != 0 || opened != 1 {
		t.Fatalf("home depois do setup: code %d, aberta %d", code, opened)
	}
}
