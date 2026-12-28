package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// A test commit never depends on the machine's git identity (CI has none).
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Teste", "GIT_AUTHOR_EMAIL=teste@example.com",
		"GIT_COMMITTER_NAME=Teste", "GIT_COMMITTER_EMAIL=teste@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// vaultProject makes a git project with origin (if set), a device and a .env.
func vaultProject(t *testing.T, origin string, kv string) (*App, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	gitT(t, tmp, "init", "-q")
	if origin != "" {
		gitT(t, tmp, "remote", "add", "origin", origin)
	}
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	if err := os.WriteFile(".env", []byte(kv), 0o600); err != nil {
		t.Fatal(err)
	}
	return app, tmp
}

func approveAll(app *App) {
	app.Releaser = func(keystore.Config) release.Releaser { return fakeReleaser{grant: testGrant} }
}

// T54: init writes to the vault at the entry from the remote; SSH and HTTPS
// remotes of the same repository give the same entry; the commit message has no
// names or values; nothing goes to the project.
func TestVaultInitWritesToVault(t *testing.T) {
	canary := "EGCAN-54a1b2c3d4e5f607"
	app, tmp := vaultProject(t, "git@github.com:Voce/api.git", "SECRET_NAME_X="+canary+"\n")
	mustRun(t, app, 0, "init", "--yes")

	want := filepath.Join(app.VaultPath, "github.com", "Voce", "api", ".env.enc")
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("arquivo não está no cofre: %v", err)
	}
	if strings.Contains(string(data), canary) {
		t.Fatal("valor em texto puro no cofre")
	}
	if _, err := os.Stat(filepath.Join(tmp, ".env.enc")); !os.IsNotExist(err) {
		t.Fatal("init gravou no projeto")
	}
	if _, err := os.Stat(filepath.Join(tmp, ".env")); !os.IsNotExist(err) {
		t.Fatal(".env não foi removido")
	}
	msg := gitT(t, app.VaultPath, "log", "-1", "--format=%B")
	if msg != "init github.com/Voce/api/.env.enc" {
		t.Fatalf("mensagem do commit: %q", msg)
	}
	all := gitT(t, app.VaultPath, "log", "--all", "--format=%B")
	if strings.Contains(all, "SECRET_NAME_X") || strings.Contains(all, canary) {
		t.Fatal("mensagem de commit com nome ou valor")
	}
	if out := gitT(t, app.VaultPath, "status", "--porcelain"); out != "" {
		t.Fatalf("cofre sujo depois do init: %q", out)
	}

	// The HTTPS clone of the same repository resolves to the same file.
	other := t.TempDir()
	gitT(t, other, "init", "-q")
	gitT(t, other, "remote", "add", "origin", "https://github.com/Voce/api")
	app.Getwd = func() (string, error) { return other, nil }
	got, err := app.resolveEnc(".env.enc")
	if err != nil || got.Path != want || !got.InVault || got.VaultRel != "github.com/Voce/api/.env.enc" {
		t.Fatalf("resolveEnc no clone HTTPS = %+v, %v", got, err)
	}
}

// Projects without remote get local/<name> and a link on this machine.
func TestVaultInitWithoutRemoteLinks(t *testing.T) {
	app, tmp := vaultProject(t, "", "A=EGCAN-0000000000000a01\n")
	mustRun(t, app, 0, "init", "--yes", "--nome", "scripts")
	if _, err := os.Stat(filepath.Join(app.VaultPath, "local", "scripts", ".env.enc")); err != nil {
		t.Fatal(err)
	}
	// The folder goes to the registry of the vault (doc 06 §24.6).
	if lk := app.regFind(tmp); lk.Project == nil || lk.Project.Entry != "local/scripts" || lk.Project.Name != "scripts" {
		t.Fatalf("registro = %+v", lk)
	}
	// A second project cannot take the same name.
	other := t.TempDir()
	gitT(t, other, "init", "-q")
	_ = os.WriteFile(filepath.Join(other, ".env"), []byte("B=1\n"), 0o600)
	chdirTemp(t, other)
	app.Getwd = func() (string, error) { return other, nil }
	mustRun(t, app, 1, "init", "--yes", "--nome", "scripts")
}

// T55: run uses the vault file when the project has none; with both, the
// project wins and the request says so.
func TestVaultRunResolution(t *testing.T) {
	canary := "EGCAN-55aa00bb11cc22dd"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	mustRun(t, app, 0, "init", "--yes")

	var got *request.Request
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, r *request.Request) (*release.Grant, error) {
			got = r
			return testGrant, nil
		}}
	}
	var env []string
	app.Exec = func(argv, e []string) (int, error) { env = e; return 0, nil }
	mustRun(t, app, 0, "run", "--", "node", "x.js")
	if !envContains(env, "SECRET", canary) {
		t.Fatal("run não usou o arquivo do cofre")
	}
	if got.Vault != "github.com/voce/api/.env.enc" || got.EncUncommitted || got.Twin != "" {
		t.Fatalf("pedido: vault=%q uncommitted=%v twin=%q", got.Vault, got.EncUncommitted, got.Twin)
	}
	if root := gitT(t, tmp, "rev-parse", "--show-toplevel"); got.ProjectRoot != root {
		t.Fatalf("ProjectRoot = %q, quer o projeto %q", got.ProjectRoot, root)
	}

	// Both: the project copy wins, with a warning.
	_ = os.WriteFile(".env", []byte("SECRET=EGCAN-55project0000001\n"), 0o600)
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
	mustRun(t, app, 0, "run", "--", "node", "x.js")
	if !envContains(env, "SECRET", "EGCAN-55project0000001") || got.Twin == "" || got.Vault != "" {
		t.Fatalf("com as duas versões: twin=%q vault=%q", got.Twin, got.Vault)
	}
	out := app.Stdout.(interface{ String() string }).String()
	if !strings.Contains(out, "duas versões") {
		t.Fatal("sem aviso de duas versões")
	}
	mustRun(t, app, 0, "check") // aviso, não erro (doc 05 §4)
	if !strings.Contains(app.Stdout.(interface{ String() string }).String(), "Segredos → Projetos → Mover para o cofre") {
		t.Fatal("check não sugere vault move")
	}
}

// T56: a vault file changed outside EnvGuard shows in the request, and the next
// automatic commit leaves that change out.
func TestVaultTamperDetected(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-56aa00bb11cc22dd\nOTHER=x\n")
	mustRun(t, app, 0, "init", "--yes")
	path := filepath.Join(app.VaultPath, "github.com", "voce", "api", ".env.enc")

	// An agent swaps a value directly in the vault, with the public key.
	data, _ := os.ReadFile(path)
	f, _ := envfile.ParseEnc(data)
	recips, _ := envfile.ParseRecipients(f.Recipients)
	_ = f.Set("SECRET", "EGCAN-56attacker000001", recips)
	_ = os.WriteFile(path, f.MarshalEnc(), 0o644)

	var got *request.Request
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, r *request.Request) (*release.Grant, error) {
			got = r
			return nil, release.ErrDenied
		}}
	}
	mustRun(t, app, 3, "run", "--", "node")
	if !got.EncUncommitted || len(got.ChangedVars) != 1 || got.ChangedVars[0] != "~SECRET" {
		t.Fatalf("alteração não detectada: %v %v", got.EncUncommitted, got.ChangedVars)
	}

	// Another file is created: its commit does not take the tampered one along.
	_ = os.WriteFile(".env.staging", []byte("S=EGCAN-56staging00000001\n"), 0o600)
	mustRun(t, app, 0, "init", "--yes", ".env.staging")
	if out := gitT(t, app.VaultPath, "status", "--porcelain"); !strings.Contains(out, "github.com/voce/api/.env.enc") {
		t.Fatalf("a alteração de fora entrou no commit: status %q", out)
	}
	if st := (&vault.Repo{Dir: app.VaultPath}).Status(); len(st.Dirty) != 1 || st.Dirty[0] != "github.com/voce/api/.env.enc" {
		t.Fatalf("dirty = %v", st.Dirty)
	}
}

// T57 and the remote command: setting the remote authenticates; commits push;
// a failing push does not fail the operation and stays pending.
func TestVaultRemoteAndPush(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-57aa00bb11cc22dd\n")
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)

	calls := 0
	app.Releaser = countingReleaser(&calls, release.ErrDenied)
	mustRun(t, app, 3, "vault", "remote", bare)
	if dev, _ := keystore.Load(app.DevicePath); dev.Config.VaultRemote != "" {
		t.Fatal("remote gravado sem aprovação")
	}
	app.Releaser = countingReleaser(&calls, nil)
	mustRun(t, app, 0, "vault", "remote", bare)
	if calls != 2 {
		t.Fatalf("aprovações = %d", calls)
	}
	if dev, _ := keystore.Load(app.DevicePath); dev.Config.VaultRemote != bare {
		t.Fatal("remote não gravado")
	}
	events, _ := audit.ReadAll(app.AuditPath)
	found := false
	for _, ev := range events {
		if ev.Type == "config" && ev.Fields["vault_remote"] == bare {
			found = true
		}
	}
	if !found {
		t.Fatal("auditoria sem a mudança de remote")
	}

	mustRun(t, app, 0, "init", "--yes")
	if n := gitT(t, tmp, "-C", bare, "rev-list", "--count", "main"); n == "0" {
		t.Fatal("init não fez push")
	}
	if st := app.vaultRepo(mustDevice(t, app)).Status(); st.Pending != 0 {
		t.Fatalf("pendente = %d", st.Pending)
	}

	// Push failing: the operation succeeds and the change stays pending.
	_ = os.RemoveAll(bare)
	_ = os.WriteFile(".env.staging", []byte("S=EGCAN-57staging00000001\n"), 0o600)
	mustRun(t, app, 0, "init", "--yes", ".env.staging")
	if st := app.vaultRepo(mustDevice(t, app)).Status(); st.Pending == 0 {
		t.Fatal("push que falhou deveria ficar pendente")
	}
}

func mustDevice(t *testing.T, app *App) *keystore.Device {
	t.Helper()
	dev, err := keystore.Load(app.DevicePath)
	if err != nil {
		t.Fatal(err)
	}
	return dev
}

// T61: vault move copies, commits in the vault, and removes from the project
// only after confirmation.
func TestVaultMove(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-61aa00bb11cc22dd\n")
	mustRun(t, app, 0, "init", "--no-cofre", "--yes")
	orig, _ := os.ReadFile(filepath.Join(tmp, ".env.enc"))

	app.Stdin = strings.NewReader("n\n")
	mustRun(t, app, 0, "vault", "move")
	if _, err := os.Stat(filepath.Join(tmp, ".env.enc")); err != nil {
		t.Fatal("removeu sem confirmação")
	}
	dst := filepath.Join(app.VaultPath, "github.com", "voce", "api", ".env.enc")
	if got, _ := os.ReadFile(dst); string(got) != string(orig) {
		t.Fatal("cópia diferente no cofre")
	}
	if msg := gitT(t, app.VaultPath, "log", "-1", "--format=%s"); msg != "move github.com/voce/api/.env.enc" {
		t.Fatalf("commit: %q", msg)
	}

	app.Stdin = strings.NewReader("s\n")
	mustRun(t, app, 0, "vault", "move")
	if _, err := os.Stat(filepath.Join(tmp, ".env.enc")); !os.IsNotExist(err) {
		t.Fatal("não removeu depois de confirmar")
	}
	if tgt, err := app.resolveEnc(".env.enc"); err != nil || !tgt.InVault {
		t.Fatalf("depois do move o cofre deveria valer: %+v %v", tgt, err)
	}
}

// recipients add --cofre re-encrypts every vault file in one approval and one
// commit; the new device reads them (part of T60).
func TestVaultRecipientsWholeVault(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-60aa00bb11cc22dd\n")
	mustRun(t, app, 0, "init", "--yes")
	_ = os.WriteFile(".env.staging", []byte("S=EGCAN-60staging00000001\n"), 0o600)
	mustRun(t, app, 0, "init", "--yes", ".env.staging")

	newID, _ := age.GenerateX25519Identity()
	calls := 0
	app.Releaser = countingReleaser(&calls, nil)
	mustRun(t, app, 0, "recipients", "add", newID.Recipient().String(), "--cofre")
	if calls != 1 {
		t.Fatalf("aprovações = %d", calls)
	}
	for _, rel := range []string{".env.enc", ".env.staging.enc"} {
		p := filepath.Join(app.VaultPath, "github.com", "voce", "api", rel)
		if len(decryptFile(t, p, newID)) != 1 {
			t.Fatalf("o dispositivo novo não lê %s", rel)
		}
	}
	if msg := gitT(t, app.VaultPath, "log", "-2", "--format=%s"); msg != "computadores\nrecipients-add 2 arquivos" {
		t.Fatalf("commit: %q", msg)
	}
	if out := gitT(t, app.VaultPath, "status", "--porcelain"); out != "" {
		t.Fatalf("cofre sujo: %q", out)
	}
}

// T62: no value in the vault, in its .git or in commit messages.
func TestVaultCanaryScan(t *testing.T) {
	c1, c2 := "EGCAN-62aa00bb11cc22dd", "EGCAN-62ee33ff44aa55bb"
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+c1+"\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	_ = os.WriteFile(".env", []byte("SECRET="+c2+"\n"), 0o600)
	mustRun(t, app, 0, "encrypt", "--yes")

	_ = filepath.WalkDir(app.VaultPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, _ := os.ReadFile(p)
		for _, c := range []string{c1, c2} {
			if strings.Contains(string(data), c) {
				t.Errorf("valor em %s", p)
			}
		}
		return nil
	})
	history := gitT(t, app.VaultPath, "log", "--all", "-p", "--format=%B")
	for _, c := range []string{c1, c2} {
		if strings.Contains(history, c) {
			t.Fatal("valor no histórico do cofre")
		}
	}
	if !strings.Contains(history, "encrypt github.com/voce/api/.env.enc") {
		t.Fatal("encrypt não commitou no cofre")
	}
	assertNoCanaryInAudit(t, app, c1, c2)
}

// edit in the vault commits after saving (doc 05 §5).
func TestVaultEditCommits(t *testing.T) {
	c2 := "EGCAN-edaa00bb11cc22dd"
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-ed0000000000000a\n")
	mustRun(t, app, 0, "init", "--yes")
	app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		form := url.Values{"csrf": {csrf}, "o0": {"SECRET"}, "k0": {"SECRET"}, "v0": {c2}}
		if code, body := post(t, client, base+"/save", form); code != http.StatusOK {
			t.Errorf("save = %d %s", code, body)
		}
	})
	mustRun(t, app, 0, "edit")
	p := filepath.Join(app.VaultPath, "github.com", "voce", "api", ".env.enc")
	if decryptFile(t, p, deviceIdentity(t, app))["SECRET"] != c2 {
		t.Fatal("edit não gravou no cofre")
	}
	if msg := gitT(t, app.VaultPath, "log", "-1", "--format=%s"); msg != "edit github.com/voce/api/.env.enc" {
		t.Fatalf("commit: %q", msg)
	}
	if strings.Contains(gitT(t, app.VaultPath, "log", "--all", "-p"), c2) {
		t.Fatal("valor no histórico")
	}
}

// T60: a new machine clones the vault, gets access through the recovery key and
// reads the project.
func TestVaultNewMachine(t *testing.T) {
	canary := "EGCAN-60nm00bb11cc22dd"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	recov := filepath.Join(tmp, "..", filepath.Base(tmp)+"-recuperacao.txt")
	mustRun(t, app, 0, "recovery", "create", "--out", recov)
	t.Cleanup(func() { os.Remove(recov) })
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")

	// Machine B: own device, own vault, same project cloned elsewhere.
	tmpB := t.TempDir()
	appB, outB, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	gitT(t, tmpB, "init", "-q")
	gitT(t, tmpB, "remote", "add", "origin", "https://github.com/voce/api.git")
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "clone", bare)
	if !strings.Contains(outB.String(), "recipients add") {
		t.Fatal("clone não explica como dar acesso")
	}
	pubB := mustDevice(t, appB).Recipient()
	mustRun(t, appB, 0, "recipients", "add", pubB, "--cofre", "--identity", recov)

	var env []string
	appB.Exec = func(argv, e []string) (int, error) { env = e; return 0, nil }
	mustRun(t, appB, 0, "run", "--", "node")
	if !envContains(env, "SECRET", canary) {
		t.Fatal("a máquina nova não leu o cofre")
	}
	// The change reached the remote; machine A syncs and sees the new key.
	app.Getwd = func() (string, error) { return tmp, nil }
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "vault", "sync")
	data, _ := os.ReadFile(filepath.Join(app.VaultPath, "github.com", "voce", "api", ".env.enc"))
	if !strings.Contains(string(data), pubB) {
		t.Fatal("a máquina A não recebeu a chave nova")
	}
}

// A device configured before the vault existed (envguard updated): setup is
// refused, so `vault remote` creates the vault, brings it from the remote, or
// replaces an empty one with the remote's.
func TestVaultRemoteOnUpdatedDevice(t *testing.T) {
	// Machine A fills a remote.
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-63up00aa11bb22cc\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, t.TempDir(), "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "init", "--yes")

	newDevice := func() (*App, *bytes.Buffer) {
		tmp := t.TempDir()
		a, out, _ := newTestApp(t, tmp)
		approveAll(a)
		chdirTemp(t, tmp)
		mustRun(t, a, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
		return a, out
	}

	// Setup again is refused, with the way to the vault.
	b, outB := newDevice()
	mustRun(t, b, 1, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	if !strings.Contains(outB.String(), "→ Cofre") {
		t.Fatalf("setup recusado sem caminho para o cofre: %q", outB.String())
	}
	// No vault here, remote with files: brought from the remote.
	mustRun(t, b, 0, "vault", "remote", bare)
	if _, err := os.Stat(filepath.Join(b.VaultPath, "github.com", "voce", "api", ".env.enc")); err != nil {
		t.Fatalf("cofre não veio do remote: %v", err)
	}
	if mustDevice(t, b).Config.VaultRemote != bare {
		t.Fatal("remote não gravado")
	}

	// Remote already on the device but the folder is gone: brought back
	// without a new approval.
	_ = os.RemoveAll(b.VaultPath)
	b.Releaser = nil
	mustRun(t, b, 0, "vault", "remote", bare)
	if _, err := os.Stat(filepath.Join(b.VaultPath, "github.com", "voce", "api", ".env.enc")); err != nil {
		t.Fatalf("cofre apagado não voltou: %v", err)
	}

	// Empty vault created here (init of the vault only), remote with files.
	c, _ := newDevice()
	if err := (&vault.Repo{Dir: c.VaultPath}).Ensure(); err != nil {
		t.Fatal(err)
	}
	mustRun(t, c, 0, "vault", "remote", bare)
	if _, err := os.Stat(filepath.Join(c.VaultPath, "github.com", "voce", "api", ".env.enc")); err != nil {
		t.Fatalf("cofre vazio não recebeu o remote: %v", err)
	}

	// No vault here, empty remote: created and sent.
	d, _ := newDevice()
	empty := filepath.Join(t.TempDir(), "vazio.git")
	gitT(t, t.TempDir(), "init", "-q", "--bare", empty)
	mustRun(t, d, 0, "vault", "remote", empty)
	if !(&vault.Repo{Dir: d.VaultPath}).Exists() {
		t.Fatal("cofre não criado")
	}
	if gitT(t, empty, "rev-parse", "refs/heads/main") == "" {
		t.Fatal("cofre não enviado ao remote")
	}
}

// Two devices with different keys on the same remote: the second does not read
// until the first gives it access from the home, then reads after a sync.
func TestVaultGrantFromHome(t *testing.T) {
	canary := "EGCAN-64gr00aa11bb22cc"
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET="+canary+"\n")
	approveAll(app)
	bare := filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	mustRun(t, app, 0, "vault", "remote", bare)
	mustRun(t, app, 0, "recovery", "create", "--out", filepath.Join(t.TempDir(), "rec-a.txt"))
	mustRun(t, app, 0, "init", "--yes")
	recA := mustDevice(t, app).Config.RecoveryRecipient
	// A vault from before v0.4.1 has no recovery entry; A records it.
	if vaultRecovery(app.VaultPath) != "" {
		t.Fatal("cofre já tem a recuperação antes de publicar")
	}
	app.publishRecovery(mustDevice(t, app))
	if vaultRecovery(app.VaultPath) != recA {
		t.Fatal("A não registrou a chave de recuperação no cofre")
	}

	tmpB := t.TempDir()
	appB, _, _ := newTestApp(t, tmpB)
	approveAll(appB)
	chdirTemp(t, tmpB)
	gitT(t, tmpB, "init", "-q")
	gitT(t, tmpB, "remote", "add", "origin", "https://github.com/voce/api.git")
	mustRun(t, appB, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	mustRun(t, appB, 0, "vault", "remote", bare)
	// A key made in B's setup before the fix: it opens nothing (achado A2).
	mustRun(t, appB, 0, "recovery", "create", "--force", "--out", filepath.Join(t.TempDir(), "rec-b.txt"))
	recB := mustDevice(t, appB).Config.RecoveryRecipient
	hvB := &homeVault{a: appB}
	if v := hvB.view(nil, nil); v.NoAccess != 1 || v.Readable != 0 || v.Device == "" {
		t.Fatalf("B: NoAccess=%d Readable=%d", v.NoAccess, v.Readable)
	}

	hvA := &homeVault{a: app}
	if v := hvA.view(nil, nil); v.Readable != 1 {
		t.Fatalf("A: Readable=%d", v.Readable)
	}
	pubB := mustDevice(t, appB).Recipient()
	if err := hvA.checkKey(mustDevice(t, app).Recipient()); err == nil {
		t.Fatal("aceitou a própria chave")
	}
	if err := hvA.checkKey("age1invalida"); err == nil {
		t.Fatal("aceitou chave inválida")
	}
	if err := hvA.checkKey(pubB); err != nil {
		t.Fatal(err)
	}
	// B's setup writes its name and pushes first (achado A1): A's grant must
	// still reach the repository.
	appB.setComputerName(appB.vaultRepo(mustDevice(t, appB)), pubB, "NOTEBOOK-CASA")
	if _, err := hvA.grant(nil, pubB, "Notebook novo"); err != nil {
		t.Fatal(err)
	}
	if st := app.vaultRepo(mustDevice(t, app)).Status(); st.Pending != 0 {
		t.Fatalf("dar acesso ficou pendente: %d commits", st.Pending)
	}

	mustRun(t, appB, 0, "vault", "sync")
	if v := hvB.view(nil, nil); v.NoAccess != 0 || v.Readable != 1 {
		t.Fatalf("B depois do acesso: NoAccess=%d Readable=%d", v.NoAccess, v.Readable)
	}
	var env []string
	appB.Exec = func(argv, e []string) (int, error) { env = e; return 0, nil }
	mustRun(t, appB, 0, "run", "--", "node")
	if !envContains(env, "SECRET", canary) {
		t.Fatal("B não leu depois do acesso")
	}
	// The name travels with the vault (computadores.json) and shows on both sides.
	var named bool
	for _, c := range hvB.view(nil, nil).Computers {
		if c.Key == pubB && c.Name == "Notebook novo" && c.This && c.Files == 1 {
			named = true
		}
	}
	if !named {
		t.Fatalf("B não aparece com nome: %+v", hvB.view(nil, nil).Computers)
	}
	// B takes the vault's recovery key, and it is not listed as a computer
	// (achados A2 e A3).
	if got := mustDevice(t, appB).Config.RecoveryRecipient; got != recA {
		t.Fatalf("recuperação de B = %s, queria a do cofre %s", got, recA)
	}
	// Nothing is encrypted to it before the person confirms it (doc 06 §58).
	if v := hvB.view(nil, nil); len(v.Strangers) != 2 || v.Checked || !appB.homeStatus().RecoveryUnknown {
		t.Fatalf("B sem conferir: %+v", v.Strangers)
	}
	if _, err := appB.confer(nil, []string{recA, mustDevice(t, app).Recipient()}); err != nil {
		t.Fatal(err)
	}
	if v := hvB.view(nil, nil); len(v.Strangers) != 0 || !v.Checked || appB.homeStatus().RecoveryUnknown {
		t.Fatalf("B conferido: %+v", v.Strangers)
	}
	for _, c := range hvB.view(nil, nil).Computers {
		if c.Key == recA {
			t.Fatalf("recuperação listada como computador: %+v", c)
		}
	}
	// A recovery entry the files do not open is never taken from the repository.
	devB := mustDevice(t, appB)
	devB.Config.RecoveryRecipient = recB
	names := loadComputerNames(appB.VaultPath)
	names[recoveryEntry] = recB
	data, _ := json.Marshal(names)
	_ = os.WriteFile(filepath.Join(appB.VaultPath, computersFile), data, 0o644)
	appB.adoptVaultRecovery(devB)
	if devB.Config.RecoveryRecipient != recB {
		t.Fatal("adotou uma chave que não abre o cofre")
	}

	// Tirar acesso: B no longer opens the vault, and its name is gone.
	if _, err := hvA.revoke(nil, pubB); err != nil {
		t.Fatal(err)
	}
	for _, c := range hvA.view(nil, nil).Computers {
		if c.Key == pubB {
			t.Fatal("B continua com acesso")
		}
	}
	if _, ok := loadComputerNames(app.VaultPath)[pubB]; ok {
		t.Fatal("nome de B continua no cofre")
	}
	// Remover do cofre: approved, files gone, one commit.
	if _, err := hvA.removeEntry(nil, "github.com/voce/api"); err != nil {
		t.Fatal(err)
	}
	if files := (&vault.Repo{Dir: app.VaultPath}).Files(); len(files) != 0 {
		t.Fatalf("arquivos continuam no cofre: %v", files)
	}
	// One commit for the files, one for the registry (achado 99 da bateria
	// de QA): the project leaves the list of projects too.
	if msg := gitT(t, app.VaultPath, "log", "-2", "--format=%s"); !strings.Contains(msg, "remove github.com/voce/api") {
		t.Fatalf("commits = %q", msg)
	}
	app.regInvalidate()
	if reg, _, err := app.loadRegistry(); err != nil || reg.ByEntry("github.com/voce/api") != "" {
		t.Fatalf("projeto continua no registro (%v)", err)
	}
	assertNoCanaryInAudit(t, app, canary)
}

// Running at the repository root when the project's file is in a subfolder
// (api/.env.enc) points to that folder instead of suggesting init.
func TestVaultRunPointsToSubfolder(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/gateway.git", "")
	approveAll(app)
	api := filepath.Join(tmp, "api")
	if err := os.MkdirAll(api, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(tmp, ".env"))
	if err := os.WriteFile(filepath.Join(api, ".env"), []byte("SECRET=EGCAN-sub0000000000001\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chdirTemp(t, api)
	app.Getwd = func() (string, error) { return api, nil }
	mustRun(t, app, 0, "init", "--yes")

	chdirTemp(t, tmp)
	app.Getwd = func() (string, error) { return tmp, nil }
	errBuf := app.Stderr.(interface{ String() string })
	mustRun(t, app, 1, "run", "--", "node", "x.js")
	all := errBuf.String()
	msg := all[strings.LastIndex(all, "erro:"):]
	if !strings.Contains(msg, "api/.env.enc") || !strings.Contains(msg, "cd api") || strings.Contains(msg, "envguard init") {
		t.Fatalf("erro sem apontar a subpasta: %q", msg)
	}
	if strings.Contains(msg, "EGCAN") {
		t.Fatal("valor no erro")
	}
}
