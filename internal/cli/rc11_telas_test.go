package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Achado 4 das telas da v0.5.0-rc.11: connecting the repository in the home
// commits the vault's shared file (the recovery key, the computer's name)
// in the git queue before this computer saved the address; the queue must
// send that commit by itself in a next round, without Tentar de novo.
func TestHomeConnectSendsWhatItCommitted(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET=EGCAN-rc11tl00aa11bb\n")
	approveAll(app)
	mustRun(t, app, 0, "recovery", "create", "--out", filepath.Join(t.TempDir(), "rec.txt"))
	mustRun(t, app, 0, "init", "--yes")
	// The vault does not record the recovery key yet: connecting does.
	names := loadComputerNames(app.VaultPath)
	delete(names, recoveryEntry)
	data, _ := json.MarshalIndent(names, "", "  ")
	if err := os.WriteFile(filepath.Join(app.VaultPath, computersFile), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := app.vaultRepo(mustDevice(t, app))
	_ = repo.Commit("sem recuperação", []string{computersFile})

	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	app.send = newGitQueue(app)
	app.send.interval = 20 * time.Millisecond
	defer app.send.close(30 * time.Second)
	mustRun(t, app, 0, "vault", "remote", bare)
	if vaultRecovery(app.VaultPath) == "" {
		t.Fatal("conectar não gravou a chave de recuperação no cofre")
	}
	head := func(dir string) string {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", "refs/heads/main").Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		app.send.wait(5 * time.Second)
		if h := head(app.VaultPath); h != "" && h == head(bare) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("o commit feito ao conectar ficou sem envio: cofre %s, repositório %s", head(app.VaultPath), head(bare))
}
