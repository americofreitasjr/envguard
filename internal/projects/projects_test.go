package projects

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
)

// writeEnc writes a .env.enc with the given plain values, encrypted to id.
func writeEnc(t *testing.T, path string, id *age.X25519Identity, plain string) {
	t.Helper()
	f, err := envfile.ParsePlain([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	f.Recipients = []string{id.Recipient().String()}
	if err := f.EncryptAll([]age.Recipient{id.Recipient()}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, f.MarshalEnc(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func byFile(list []Project) map[string]Project {
	m := map[string]Project{}
	for _, p := range list {
		m[p.File] = p
	}
	return m
}

// T45: the index comes from the audit; gone or forged paths never break it and
// nothing outside a .env.enc name is read.
func TestBuildFromAudit(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	proj := filepath.Join(dir, "api")
	if _, err := exec.LookPath("git"); err == nil {
		_ = exec.Command("git", "init", "-q", proj).Run()
	}
	enc := filepath.Join(proj, ".env.enc")
	writeEnc(t, enc, id, "DB_PASSWORD=ENVGUARD_CANARY_projects\nPORT=3000\n")
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("X=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "segredo.txt")
	_ = os.WriteFile(secret, []byte("NAO_LISTAR=1\n"), 0o600)

	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	_ = log.Append("requested", "r1", map[string]any{"op": "run", "file": enc})
	_ = log.Append("approved", "r1", map[string]any{"method": "oidc"})
	_ = log.Append("init", "", map[string]any{"file": filepath.Join(dir, "apagado", ".env.enc")})
	_ = log.Append("requested", "r2", map[string]any{"op": "run", "file": secret})              // not a .env.enc name
	_ = log.Append("requested", "r3", map[string]any{"op": "run", "file": "relativo/.env.enc"}) // not absolute

	list, notes := Build(Options{AuditPath: auditPath, DeviceRecipient: id.Recipient().String()})
	if len(notes) != 0 {
		t.Fatalf("notas inesperadas: %v", notes)
	}
	if len(list) != 2 {
		t.Fatalf("esperava 2 arquivos, veio %d: %+v", len(list), list)
	}
	m := byFile(list)
	p, ok := m[enc]
	if !ok {
		t.Fatal("projeto da auditoria ausente")
	}
	if len(p.Vars) != 2 || p.Vars[0] != "DB_PASSWORD" || p.Vars[1] != "PORT" {
		t.Errorf("nomes = %v", p.Vars)
	}
	if !p.PlainEnv || !p.Device || p.Recips != 1 || p.LastOp != "run" {
		t.Errorf("estado = %+v", p)
	}
	gone := m[filepath.Join(dir, "apagado", ".env.enc")]
	if !gone.Missing || len(gone.Warnings()) != 1 || gone.Warnings()[0] != "não encontrado" {
		t.Errorf("caminho apagado = %+v", gone)
	}
}

// T46: the scan skips node_modules and .git and never follows symlinks.
func TestScan(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	root := t.TempDir()
	outside := t.TempDir()
	writeEnc(t, filepath.Join(root, "a", ".env.enc"), id, "A=1\n")
	writeEnc(t, filepath.Join(root, "a", ".env.staging.enc"), id, "A=2\n")
	writeEnc(t, filepath.Join(root, "a", "node_modules", "x", ".env.enc"), id, "A=3\n")
	writeEnc(t, filepath.Join(root, ".git", ".env.enc"), id, "A=4\n")
	writeEnc(t, filepath.Join(outside, "b", ".env.enc"), id, "B=1\n")
	if err := os.Symlink(filepath.Join(outside, "b"), filepath.Join(root, "link")); err != nil {
		t.Skip("sem suporte a symlink:", err)
	}
	_ = os.Symlink(filepath.Join(outside, "b", ".env.enc"), filepath.Join(root, "a", ".env.link.enc"))

	found, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		filepath.Join(root, "a", ".env.enc"):         true,
		filepath.Join(root, "a", ".env.staging.enc"): true,
	}
	if len(found) != len(want) {
		t.Fatalf("varredura achou %v", found)
	}
	for _, f := range found {
		if !want[f] {
			t.Errorf("arquivo inesperado: %s", f)
		}
	}
	if _, err := Scan(filepath.Join(root, "a", ".env.enc")); err == nil {
		t.Error("varrer um arquivo deveria falhar")
	}
}

func TestSymlinkFromAuditIsNotRead(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	real := filepath.Join(dir, "real", ".env.enc")
	writeEnc(t, real, id, "A=1\n")
	link := filepath.Join(dir, "p", ".env.enc")
	_ = os.MkdirAll(filepath.Dir(link), 0o755)
	if err := os.Symlink(real, link); err != nil {
		t.Skip("sem suporte a symlink:", err)
	}
	auditPath := filepath.Join(dir, "audit.jsonl")
	_ = audit.Open(auditPath).Append("requested", "r1", map[string]any{"op": "run", "file": link})
	list, _ := Build(Options{AuditPath: auditPath})
	if len(list) != 1 || list[0].Problem != "link simbólico ignorado" || len(list[0].Vars) != 0 {
		t.Fatalf("link = %+v", list)
	}
}

func TestIsEncName(t *testing.T) {
	for name, want := range map[string]bool{
		".env.enc": true, ".env.staging.enc": true, ".env": false, ".env.": false,
		".env..enc": true, "env.enc": false, ".env.enc.bak": false, "segredo.txt": false,
	} {
		if got := IsEncName(name); got != want {
			t.Errorf("IsEncName(%q) = %v", name, got)
		}
	}
}

// Vault files show under their project (doc 05), not as a project "cofre".
func TestVaultFilesShowTheirProject(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	vault := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vault).Run()
	web := filepath.Join(vault, "github.com", "acme", "loja", "web", ".env.enc")
	writeEnc(t, web, id, "K=ENVGUARD_CANARY_vault\n")
	other := filepath.Join(vault, "local", "site", ".env.prd.enc")
	writeEnc(t, other, id, "K=ENVGUARD_CANARY_vault2\n")
	folder := filepath.Join(dir, "src", "loja")

	list, _ := Build(Options{Scan: []string{vault}, VaultDir: vault,
		VaultEntries: map[string][]string{"github.com/acme/loja": {folder}, "local/site": nil}})
	m := byFile(list)
	p := m[web]
	if p.Name != "loja/web" || p.Root != filepath.Join(folder, "web") || p.Rel != ".env.enc" || p.Entry != "github.com/acme/loja/web" {
		t.Errorf("arquivo do cofre com projeto conhecido = %+v", p)
	}
	q := m[other]
	if q.Name != "site" || q.Root != filepath.Join(vault, "local", "site") || q.Rel != ".env.prd.enc" {
		t.Errorf("arquivo do cofre sem pasta conhecida = %+v", q)
	}
}

// T96 (index): a vault project cloned in two folders shows its file under each
// one; Dir is the folder where run finds it, "" without a folder here.
func TestVaultFileUnderTwoClones(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	vault := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vault).Run()
	f := filepath.Join(vault, "github.com", "acme", "loja", "dev.env.enc")
	writeEnc(t, f, id, "K=ENVGUARD_CANARY_clone\n")
	lost := filepath.Join(vault, "local", "site", ".env.enc")
	writeEnc(t, lost, id, "K=ENVGUARD_CANARY_clone2\n")
	a, b := filepath.Join(dir, "src", "loja"), filepath.Join(dir, "outro", "loja-2")
	local := filepath.Join(dir, "src", "api", "web", ".env.enc")
	writeEnc(t, local, id, "K=ENVGUARD_CANARY_clone3\n")

	list, _ := Build(Options{Scan: []string{vault, filepath.Join(dir, "src", "api")}, VaultDir: vault,
		VaultEntries: map[string][]string{"github.com/acme/loja": {b, a}}})
	var dirs []string
	for _, p := range list {
		switch p.File {
		case f:
			dirs = append(dirs, p.Dir)
			if p.Root != p.Dir {
				t.Errorf("Root %s, Dir %s", p.Root, p.Dir)
			}
		case lost:
			if p.Dir != "" {
				t.Errorf("arquivo sem pasta aqui com Dir %q", p.Dir)
			}
		case local:
			if p.Dir != filepath.Dir(local) {
				t.Errorf("arquivo da pasta com Dir %q", p.Dir)
			}
		}
	}
	if len(dirs) != 2 || !(dirs[0] == a && dirs[1] == b || dirs[0] == b && dirs[1] == a) {
		t.Fatalf("pastas do arquivo = %v", dirs)
	}
}

// Achados 24 e 65 da bateria de QA: only the download marks a file as
// exported, and the files moved by Juntar are listed under the new path.
func TestBuildExportAndJoin(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	a := filepath.Join(dir, "a", ".env.enc")
	b := filepath.Join(dir, "b", ".env.enc")
	moved := filepath.Join(dir, "b", "dev.env.enc")
	old := filepath.Join(dir, "c", "dev.env.enc")
	writeEnc(t, a, id, "X=1\n")
	writeEnc(t, b, id, "X=1\n")
	writeEnc(t, moved, id, "X=1\n")

	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	_ = log.Append("requested", "r0", map[string]any{"op": "run", "file": a})
	_ = log.Append("approved", "r0", map[string]any{"method": "oidc"})
	_ = log.Append("requested", "r1", map[string]any{"op": "export_all", "files": []any{map[string]any{"path": a}, map[string]any{"path": b}}})
	_ = log.Append("denied", "r1", map[string]any{"reason": "negado pelo usuário"})
	_ = log.Append("requested", "r2", map[string]any{"op": "export_all", "files": []any{map[string]any{"path": b}}})
	_ = log.Append("exported", "r2", map[string]any{"format": "senha", "files": []any{b}})
	_ = log.Append("init", "", map[string]any{"file": old})
	_ = log.Append("projects", "", map[string]any{"action": "join", "files": []any{moved}, "moved_from": []any{old}})

	list, _ := Build(Options{AuditPath: auditPath, DeviceRecipient: id.Recipient().String()})
	m := byFile(list)
	if m[a].LastOp != "run" {
		t.Errorf("exportação negada marcou %s: %q", a, m[a].LastOp)
	}
	if m[b].LastOp != "export" {
		t.Errorf("exportado: %q", m[b].LastOp)
	}
	if _, ok := m[moved]; !ok {
		t.Error("arquivo juntado ausente no novo caminho")
	}
	if _, ok := m[old]; ok {
		t.Error("caminho antigo do arquivo juntado continua no índice")
	}
}

// T181 (doc 06 §31.6): Último uso counts only what happened. A request
// denied, cancelled before the approval or expired does not change it; an
// edit approved and closed without saving is "edit-open"; saved, "edited";
// a run counts only when approved. The events stay as they are (G4).
func TestLastUseOnlyWhatHappened(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	file := func(name string) string {
		p := filepath.Join(dir, name, ".env.enc")
		writeEnc(t, p, id, "X=1\n")
		return p
	}
	denied, cancelled, expired, opened, saved, runOK, runDenied, later :=
		file("negado"), file("cancelado"), file("expirado"), file("aberto"), file("salvo"), file("run"), file("runnegado"), file("depois")
	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	req := func(rid, op, f string) { _ = log.Append("requested", rid, map[string]any{"op": op, "file": f}) }
	req("e1", "edit", denied)
	_ = log.Append("denied", "e1", map[string]any{"reason": "negado pelo usuário"})
	req("e2", "edit", cancelled)
	_ = log.Append("cancelled", "e2", nil)
	req("e3", "edit", expired)
	_ = log.Append("expired", "e3", nil)
	req("e4", "edit", opened)
	_ = log.Append("approved", "e4", map[string]any{"method": "totp"})
	_ = log.Append("cancelled", "e4", nil) // closed without saving
	req("e5", "edit", saved)
	_ = log.Append("approved", "e5", map[string]any{"method": "totp"})
	_ = log.Append("edited", "e5", map[string]any{"added": []any{}, "changed": []any{"X"}, "removed": []any{}})
	req("r1", "run", runOK)
	_ = log.Append("approved", "r1", map[string]any{"method": "oidc"})
	req("r2", "run", runDenied)
	_ = log.Append("denied", "r2", map[string]any{"reason": "negado pelo usuário"})
	// A file used before keeps that use when a later request is denied.
	req("r3", "run", later)
	_ = log.Append("approved", "r3", map[string]any{"method": "oidc"})
	req("e6", "edit", later)
	_ = log.Append("denied", "e6", map[string]any{"reason": "negado pelo usuário"})
	// A file deleted from Downloads (doc 06 §31.5) is not a project file.
	_ = log.Append("original_removed", "", map[string]any{"file": filepath.Join(dir, "Downloads", "x.env.enc")})

	list, _ := Build(Options{AuditPath: auditPath, DeviceRecipient: id.Recipient().String()})
	m := byFile(list)
	if _, ok := m[filepath.Join(dir, "Downloads", "x.env.enc")]; ok {
		t.Error("o original apagado entrou no índice")
	}
	for f, want := range map[string]string{
		denied: "", cancelled: "", expired: "", opened: "edit-open", saved: "edited",
		runOK: "run", runDenied: "", later: "run",
	} {
		p, ok := m[f]
		if !ok {
			t.Fatalf("%s fora do índice", f)
		}
		if p.LastOp != want || (want == "") != p.LastTime.IsZero() {
			t.Errorf("%s: último uso %q em %v, quero %q", filepath.Base(filepath.Dir(f)), p.LastOp, p.LastTime, want)
		}
	}
}

// The git states of the index (remote, not committed, ignored) are the ones
// git gives file by file, now asked once per repository; a file in the vault
// shown under its project keeps them empty; outside git, NotGit.
func TestGitStatesPerRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	proj := filepath.Join(dir, "loja api")
	git(dir, "init", "-q", proj)
	git(proj, "remote", "add", "origin", "git@github.com:acme/loja.git")
	if err := os.WriteFile(filepath.Join(proj, ".gitignore"), []byte("segredos/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clean := filepath.Join(proj, ".env.enc")
	changed := filepath.Join(proj, "serviço", ".env.qa.enc")
	untracked := filepath.Join(proj, "novo dir", ".env.enc")
	ignored := filepath.Join(proj, "segredos", ".env.enc")
	for _, f := range []string{clean, changed, untracked, ignored} {
		writeEnc(t, f, id, "A=1\n")
	}
	git(proj, "add", ".gitignore", ".env.enc", "serviço/.env.qa.enc")
	git(proj, "commit", "-q", "-m", "i")
	writeEnc(t, changed, id, "A=2\n")

	vaultDir := filepath.Join(dir, "cofre")
	git(dir, "init", "-q", vaultDir)
	inVault := filepath.Join(vaultDir, "github.com", "acme", "loja", ".env.enc")
	writeEnc(t, inVault, id, "A=3\n")
	outside := filepath.Join(dir, "solto", ".env.enc")
	writeEnc(t, outside, id, "A=4\n")

	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	for _, f := range []string{clean, changed, untracked, ignored, inVault, outside} {
		_ = log.Append("requested", "r", map[string]any{"op": "run", "file": f})
	}
	list, _ := Build(Options{AuditPath: auditPath, VaultDir: vaultDir, VaultEntries: map[string][]string{"github.com/acme/loja": {proj}}})
	m := byFile(list)
	for _, c := range []struct {
		file                 string
		uncommitted, ignored bool
	}{{clean, false, false}, {changed, true, false}, {untracked, true, false}, {ignored, false, true}} {
		p := m[c.file]
		if p.NotGit || p.Remote != "git@github.com:acme/loja.git" || p.Uncommitted != c.uncommitted || p.Ignored != c.ignored {
			t.Errorf("%s: %+v", c.file, p)
		}
	}
	if p := m[inVault]; p.Entry != "github.com/acme/loja" || p.Remote != "" || p.Uncommitted || p.Ignored {
		t.Errorf("arquivo do cofre: %+v", p)
	}
	if p := m[outside]; !p.NotGit || p.Remote != "" || p.Uncommitted || p.Ignored {
		t.Errorf("fora do git: %+v", p)
	}
}

// T182 (doc 06 §31.7): in the vault model the plain .env that counts is the
// one in the project folder of this computer: a .env.prd there lights the
// warning of .env.prd.enc; one next to the copy in the vault does not, and
// a link is not followed. Only names are looked at.
func TestVaultPlainEnvInProjectFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	vault := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vault).Run()
	prd := filepath.Join(vault, "local", "loja", ".env.prd.enc")
	dev := filepath.Join(vault, "local", "loja", ".env.dev.enc")
	writeEnc(t, prd, id, "K=1\n")
	writeEnc(t, dev, id, "K=1\n")
	// Next to the copy in the vault: not the project's folder.
	if err := os.WriteFile(filepath.Join(vault, "local", "loja", ".env.dev"), []byte("K=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "src", "loja")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ".env.prd"), []byte("K=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, _ := Build(Options{Scan: []string{vault}, VaultDir: vault,
		VaultEntries: map[string][]string{"local/loja": {folder}}})
	m := byFile(list)
	if !m[prd].PlainEnv || m[prd].Root != folder {
		t.Errorf(".env.prd na pasta do projeto não acendeu o aviso: %+v", m[prd])
	}
	if m[dev].PlainEnv {
		t.Error("um .env ao lado da cópia no cofre acendeu o aviso")
	}
	// A link is not a file left there.
	_ = os.Remove(filepath.Join(folder, ".env.prd"))
	if err := os.Symlink(filepath.Join(dir, "fora"), filepath.Join(folder, ".env.prd")); err != nil {
		t.Skip("sem symlink")
	}
	list, _ = Build(Options{Scan: []string{vault}, VaultDir: vault,
		VaultEntries: map[string][]string{"local/loja": {folder}}})
	if byFile(list)[prd].PlainEnv {
		t.Error("um link acendeu o aviso")
	}
}

// Achado 1 das telas da v0.5.0-rc.11: on a second computer the audit names no
// vault file; the index still lists them, under their project, without the
// vault being among the folders searched (and never A organizar).
func TestVaultFilesListedWithoutAuditOrScan(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	vault := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vault).Run()
	f := filepath.Join(vault, "github.com", "acme", "loja", ".env.enc")
	writeEnc(t, f, id, "K=ENVGUARD_CANARY_segundo\n")
	org := filepath.Join(vault, OrganizeDir, "dev.env.enc")
	writeEnc(t, org, id, "K=ENVGUARD_CANARY_organizar\n")
	folder := filepath.Join(dir, "src", "loja")

	list, notes := Build(Options{AuditPath: filepath.Join(dir, "sem-auditoria.jsonl"), VaultDir: vault,
		VaultEntries: map[string][]string{"github.com/acme/loja": {folder}}})
	if len(notes) != 0 {
		t.Errorf("notas = %v", notes)
	}
	m := byFile(list)
	if p, ok := m[f]; !ok || p.Name != "loja" || p.Root != folder || p.Entry != "github.com/acme/loja" {
		t.Errorf("arquivo do cofre sem auditoria = %+v (lista %d)", p, len(list))
	}
	if _, ok := m[org]; ok {
		t.Error("arquivo de A organizar listado como projeto")
	}
	if len(list) != 1 {
		t.Errorf("lista = %d itens", len(list))
	}
}
