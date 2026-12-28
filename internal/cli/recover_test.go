package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
)

// Perdi meu computador (doc 06 J5, §13.2-2): the new computer opens the vault
// with the recovery key in one approval; with rotation, the old recovery key no
// longer opens anything and the new one does.
func TestRecoverVaultRotates(t *testing.T) {
	canary := "EGCAN-71rv00aa11bb22cc"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	recov := filepath.Join(t.TempDir(), "recuperacao-antiga.txt")
	mustRun(t, app, 0, "recovery", "create", "--out", recov)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")
	oldID, _ := loadIdentityFile(recov)
	oldRec := oldID.(*age.X25519Identity).Recipient().String()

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

	if code := appB.recoverVault(filepath.Join(tmpB, "nao-existe.txt"), true); code == 0 {
		t.Fatal("aceitou chave de recuperação inexistente")
	}
	if code := appB.recoverVault(recov, true); code != 0 {
		t.Fatalf("recoverVault = %d: %s", code, outB.String())
	}
	if strings.Contains(outB.String(), canary) {
		t.Fatal("valor na saída")
	}
	var env []string
	appB.Exec = func(argv, e []string) (int, error) { env = e; return 0, nil }
	mustRun(t, appB, 0, "run", "--", "node")
	if !envContains(env, "SECRET", canary) {
		t.Fatal("o computador novo não leu o cofre")
	}
	newRec := mustDevice(t, appB).Config.RecoveryRecipient
	if newRec == "" || newRec == oldRec {
		t.Fatal("a chave de recuperação não foi trocada")
	}
	if f := mustDevice(t, appB).Config.RecoveryFile; filepath.Dir(f) != filepath.Join(home, "Downloads") || !fileExists(f) {
		t.Fatal("a nova chave não foi para Downloads")
	}
	data, _ := os.ReadFile(filepath.Join(appB.VaultPath, "github.com", "voce", "api", ".env.enc"))
	if strings.Contains(string(data), oldRec) || !strings.Contains(string(data), newRec) {
		t.Fatal("o cofre ainda abre com a chave antiga ou não abre com a nova")
	}
	assertNoCanaryInAudit(t, appB, canary)
}

// Criar outra chave de recuperação (Configuração): one approval, the vault opens
// with the new key and no longer with the old one; denied, nothing changes.
func TestNewRecoveryKeyFromHome(t *testing.T) {
	canary := "EGCAN-72nr00aa11bb22cc"
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = os.MkdirAll(filepath.Join(home, "Downloads"), 0o755)
	old := filepath.Join(t.TempDir(), "antiga.txt")
	mustRun(t, app, 0, "recovery", "create", "--out", old)
	mustRun(t, app, 0, "init", "--yes")
	oldRec := mustDevice(t, app).Config.RecoveryRecipient

	// The previous key, copied to the personal folder (doc 06 §33.5): known
	// by the key inside it, never by the name alone.
	oldData, _ := os.ReadFile(old)
	_ = os.WriteFile(filepath.Join(home, "recuperacao-envguard.txt"), oldData, 0o600)
	_ = os.WriteFile(filepath.Join(home, "recuperacao-envguard-9.txt"), []byte("outra coisa"), 0o600)
	msg, err := app.newRecoveryKey("")
	if err != nil {
		t.Fatal(err)
	}
	p := mustDevice(t, app).Config.RecoveryFile
	if filepath.Dir(p) != filepath.Join(home, "Downloads") || !fileExists(p) || !strings.Contains(msg, p) {
		t.Fatalf("chave fora de Downloads: %s", msg)
	}
	// Achado 89: o resultado pede para apagar a anterior e diz onde ela está.
	if !strings.Contains(msg, "Chave anterior em "+filepath.Join(home, "recuperacao-envguard.txt")+":") || !strings.Contains(msg, "histórico") || strings.Contains(msg, "envguard-9") {
		t.Fatalf("resultado: %s", msg)
	}
	newRec := mustDevice(t, app).Config.RecoveryRecipient
	data, _ := os.ReadFile(filepath.Join(app.VaultPath, "github.com", "voce", "api", ".env.enc"))
	if newRec == oldRec || strings.Contains(string(data), oldRec) || !strings.Contains(string(data), newRec) {
		t.Fatal("o cofre não trocou a chave de recuperação")
	}
	app.Releaser = countingReleaser(new(int), errors.New("negado"))
	if _, err := app.newRecoveryKey(""); err == nil {
		t.Fatal("aprovação negada deveria falhar")
	}
	if mustDevice(t, app).Config.RecoveryRecipient != newRec {
		t.Fatal("negado, mas a configuração mudou")
	}
}
