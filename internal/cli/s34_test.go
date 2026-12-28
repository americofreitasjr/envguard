package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// s34Vault is a vault with a repository, one project, another computer with
// access and this computer's name in computadores.json; bin is a stand-in
// for the program.
type s34Vault struct {
	app   *App
	tmp   string
	bare  string
	enc   string // the project's file in the vault
	self  string
	other *age.X25519Identity
	bin   string
	u     *homeUninstall
}

func newS34Vault(t *testing.T, canary string) *s34Vault {
	t.Helper()
	app, tmp := vaultProject(t, "git@github.com:voce/loja.git", "SECRET="+canary+"\n")
	approveAll(app)
	v := &s34Vault{app: app, tmp: tmp}
	v.bare = filepath.Join(t.TempDir(), "cofre.git")
	gitT(t, tmp, "init", "-q", "--bare", v.bare)
	mustRun(t, app, 0, "vault", "remote", v.bare)
	mustRun(t, app, 0, "init", "--yes")
	v.other, _ = age.GenerateX25519Identity()
	mustRun(t, app, 0, "recipients", "add", v.other.Recipient().String(), "--cofre")
	knownDoor(t, app, v.other.Recipient().String())
	v.self = mustDevice(t, app).Recipient()
	app.setComputerName(app.vaultRepo(mustDevice(t, app)), v.self, "Notebook da Ana")
	v.enc = filepath.Join(app.VaultPath, "github.com", "voce", "loja", ".env.enc")
	v.bin = filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(v.bin, []byte("binario"), 0o755)
	v.u = newHomeUninstall(app)
	v.u.exe = func() (string, error) { return v.bin, nil }
	return v
}

// opens says whether this computer's key still opens the file.
func (v *s34Vault) opens(t *testing.T) bool {
	t.Helper()
	data, err := os.ReadFile(v.enc)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	id, err := mustDevice(t, v.app).AgeIdentity()
	if err != nil {
		t.Fatal(err)
	}
	_, err = enc.DecryptAll(id)
	return err == nil
}

// remoteHasSelf says whether the repository's copy still names this
// computer's key.
func (v *s34Vault) remoteHasSelf(t *testing.T) bool {
	t.Helper()
	return strings.Contains(gitT(t, v.bare, "show", vault.Branch+":github.com/voce/loja/.env.enc"), v.self)
}

// recordRequests approves with grant and keeps every request asked.
func recordRequests(app *App, grant *release.Grant, err error) *[]*request.Request {
	var reqs []*request.Request
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(_ context.Context, r *request.Request) (*release.Grant, error) {
			reqs = append(reqs, r)
			return grant, err
		}}
	}
	return &reqs
}

// eventsOf are the audit events of one request, in order.
func eventsOf(t *testing.T, app *App, id string) []string {
	t.Helper()
	events, err := audit.ReadAll(app.AuditPath)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range events {
		if ev.RequestID == id {
			out = append(out, ev.Type)
		}
	}
	return out
}

// T197: with "tirar o acesso", one approval, with both actions and the files,
// always with a full authentication; denied, nothing changes; the audit ties
// everything to the same request.
func TestT197UninstallRevokeOneRequest(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-197aa")
	app := v.app
	head := gitT(t, app.vaultDir(), "rev-parse", "HEAD")

	// Denied: nothing changes.
	reqs := recordRequests(app, nil, &release.DenyError{Reason: release.ReasonUser})
	// Denied: errUninstallDenied, which the home shows as "Negado.".
	if err := v.u.run(nil, false, true, false); !errors.Is(err, errUninstallDenied) {
		t.Fatalf("negada: %v", err)
	}
	if len(*reqs) != 1 || !v.opens(t) || !v.remoteHasSelf(t) || !fileExists(v.bin) || v.u.finished() != "" {
		t.Fatal("negada, mas mudou algo")
	}
	if got := gitT(t, app.vaultDir(), "rev-parse", "HEAD"); got != head {
		t.Fatal("negada, mas o cofre ganhou um commit")
	}

	// The click alone (the window without a new code) is refused.
	reqs = recordRequests(app, &release.Grant{Method: release.MethodConfirm}, nil)
	if err := v.u.run(nil, false, true, false); err == nil || !strings.Contains(err.Error(), "pede o código") {
		t.Fatalf("confirmação sem código: %v", err)
	}
	if !v.opens(t) || !v.remoteHasSelf(t) || !fileExists(v.bin) {
		t.Fatal("a confirmação sem código tirou o acesso ou removeu")
	}
	if ev := eventsOf(t, app, (*reqs)[0].ID); strings.Join(ev, ",") != "requested,denied" {
		t.Fatalf("eventos da confirmação sem código: %v", ev)
	}

	// Approved: one request, both actions, the key and the file.
	reqs = recordRequests(app, testGrant, nil)
	if err := v.u.run(nil, false, true, false); err != nil {
		t.Fatalf("aprovada: %v", err)
	}
	if len(*reqs) != 1 {
		t.Fatalf("aprovações: %d", len(*reqs))
	}
	req := (*reqs)[0]
	if req.Op != "uninstall" || release.UninstallRevokeKey(req) != v.self || len(req.Files) != 1 || !samePath(req.Files[0].Path, v.enc) {
		t.Fatalf("pedido: op %q argv %q arquivos %+v", req.Op, req.Argv, req.Files)
	}
	if v.opens(t) || v.remoteHasSelf(t) || fileExists(v.bin) {
		t.Fatal("o acesso não saiu ou o programa ficou")
	}
	if names := gitT(t, v.bare, "show", vault.Branch+":"+computersFile); strings.Contains(names, `"`+v.self+`"`) {
		t.Fatalf("computadores.json ainda lista este computador: %s", names)
	}
	if ev := eventsOf(t, app, req.ID); strings.Join(ev, ",") != "requested,approved,reencrypted,uninstalled" {
		t.Fatalf("eventos do pedido: %v", ev)
	}
}

// T197: the uninstall never uses the window without a new code.
func TestT197UninstallNeverUsesWindow(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	cfg := keystore.Config{ReauthWindowSec: 3600}
	_ = audit.Open(app.AuditPath).Append("approved", "r-old", map[string]any{"method": "oidc", "nonce": "n"})
	if _, isConfirm := app.releaser(cfg).(*release.Confirm); isConfirm {
		t.Fatal("a desinstalação usou a janela sem novo código")
	}
}

// T197: a vault file that only this computer opens is refused before the
// approval: the vault would have no key left.
func TestT197UninstallRevokeRefusesLastKey(t *testing.T) {
	app, _ := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-s34-197bb\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	dev := mustDevice(t, app)
	dev.Config.VaultRemote = filepath.Join(t.TempDir(), "remoto.git")
	if err := keystore.Update(app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	reqs := recordRequests(app, testGrant, nil)
	u := newHomeUninstall(app)
	bin := filepath.Join(t.TempDir(), "envguard")
	_ = os.WriteFile(bin, []byte("binario"), 0o755)
	u.exe = func() (string, error) { return bin, nil }
	err := u.run(nil, true, true, true)
	if err == nil || !strings.Contains(err.Error(), "só abre com a chave deste computador") || len(*reqs) != 0 || !fileExists(bin) {
		t.Fatalf("erro %v, pedidos %d", err, len(*reqs))
	}
}

// T198: without the repository, after the approval, the vault here goes back
// to how it was, this computer still opens the files, nothing is removed and
// the audit records reverted on the same request.
func TestT198UninstallSendFailsReverts(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-198aa")
	app := v.app
	head := gitT(t, app.vaultDir(), "rev-parse", "HEAD")
	if err := os.RemoveAll(v.bare); err != nil {
		t.Fatal(err)
	}
	reqs := recordRequests(app, testGrant, nil)
	err := v.u.run(nil, true, true, true)
	if err == nil || err.Error() != msgRevokeReverted {
		t.Fatalf("erro: %v", err)
	}
	if !v.opens(t) || !fileExists(v.bin) || !fileExists(app.vaultDir()) || !fileExists(app.devicePath()) || v.u.finished() != "" {
		t.Fatal("o envio falhou, mas o cofre não voltou ou algo foi removido")
	}
	if got := gitT(t, app.vaultDir(), "rev-parse", "HEAD"); got != head {
		t.Fatal("o cofre não voltou ao commit de antes")
	}
	if st := gitT(t, app.vaultDir(), "status", "--porcelain"); strings.TrimSpace(st) != "" {
		t.Fatalf("o cofre ficou com alterações: %s", st)
	}
	if !strings.Contains(string(mustRead(t, filepath.Join(app.vaultDir(), computersFile))), v.self) {
		t.Fatal("o nome deste computador não voltou")
	}
	if ev := eventsOf(t, app, (*reqs)[0].ID); strings.Join(ev, ",") != "requested,approved,reencrypted,reverted" {
		t.Fatalf("eventos do pedido: %v", ev)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pushFails puts a git first in PATH whose push runs first (when sent) and
// then fails; before failing, extra runs (a commit from outside, say).
func pushFails(t *testing.T, sent bool, extra string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("o git falso é um script sh")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git não instalado")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in *' push '*)\n"
	if sent {
		script += "  '" + real + "' \"$@\" >/dev/null 2>&1\n"
	}
	script += extra + "\n  echo 'fatal: the remote end hung up unexpectedly' >&2\n  exit 128 ;;\nesac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// T198: the repository took the removal and the answer was lost: the removal
// stays, and only the program is not removed.
func TestT198UninstallAnswerLostKeepsRevoke(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-198bb")
	pushFails(t, true, "")
	reqs := recordRequests(v.app, testGrant, nil)
	err := v.u.run(nil, true, true, true)
	if err == nil || err.Error() != msgRevokeKept {
		t.Fatalf("erro: %v", err)
	}
	if v.remoteHasSelf(t) || v.opens(t) {
		t.Fatal("a retirada que chegou ao repositório não ficou")
	}
	if !fileExists(v.bin) || !fileExists(v.app.vaultDir()) || v.u.finished() != "" {
		t.Fatal("removeu o programa sem a resposta do repositório")
	}
	if ev := eventsOf(t, v.app, (*reqs)[0].ID); strings.Contains(strings.Join(ev, ","), "reverted") || strings.Contains(strings.Join(ev, ","), "uninstalled") {
		t.Fatalf("eventos do pedido: %v", ev)
	}
}

// T198: with a commit from outside in between, nothing is undone and the
// page says so.
func TestT198UninstallForeignCommitNotUndone(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-198cc")
	vdir := v.app.vaultDir()
	pushFails(t, false, "  git -C '"+vdir+"' -c user.name=Fora -c user.email=fora@localhost -c commit.gpgsign=false commit -q --allow-empty -m 'run no terminal' >/dev/null 2>&1")
	reqs := recordRequests(v.app, testGrant, nil)
	err := v.u.run(nil, true, true, true)
	if err == nil || err.Error() != msgRevokeStuck {
		t.Fatalf("erro: %v", err)
	}
	if !strings.Contains(gitT(t, vdir, "log", "-1", "--format=%s"), "run no terminal") {
		t.Fatal("o commit de fora foi desfeito")
	}
	if v.opens(t) || !v.remoteHasSelf(t) || !fileExists(v.bin) || !fileExists(vdir) {
		t.Fatal("desfez com um commit de fora no meio, ou removeu")
	}
	if ev := eventsOf(t, v.app, (*reqs)[0].ID); strings.Contains(strings.Join(ev, ","), "reverted") {
		t.Fatalf("gravou reverted sem desfazer: %v", ev)
	}
}

// T198 in the home: the git queue sends; without the repository, the vault
// goes back as outside the home.
func TestT198UninstallRevertsInGitQueue(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-198dd")
	if err := os.RemoveAll(v.bare); err != nil {
		t.Fatal(err)
	}
	v.app.send = newGitQueue(v.app)
	v.app.send.interval = 50 * time.Millisecond
	defer v.app.send.close(10 * time.Second)
	if err := v.u.run(nil, false, true, false); err == nil || err.Error() != msgRevokeReverted {
		t.Fatalf("erro: %v", err)
	}
	if !v.opens(t) || !fileExists(v.bin) {
		t.Fatal("na home, o cofre não voltou")
	}
}

// T199: Remover todos os hooks takes only EnvGuard's hooks, goes on after a
// failure and asks no approval.
func TestT199RemoveAllHooks(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/api.git", "SECRET=EGCAN-s34-199aa\n")
	approveAll(app)
	mustRun(t, app, 0, "init", "--yes")
	var dirs []string
	for _, n := range []string{"a", "b"} {
		d := filepath.Join(t.TempDir(), n)
		_ = os.MkdirAll(d, 0o700)
		gitT(t, d, "init", "-q")
		app.installHookIfMissing(d)
		dirs = append(dirs, d)
	}
	foreign := filepath.Join(t.TempDir(), "outro")
	_ = os.MkdirAll(foreign, 0o700)
	gitT(t, foreign, "init", "-q")
	fh := hookPathFor(foreign)
	_ = os.WriteFile(fh, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	calls := 0
	app.Releaser = countingReleaser(&calls, nil)
	u := newHomeUninstall(app)
	view := u.view(append([]string{tmp, foreign}, dirs...))
	if view.Hooks() != 3 {
		t.Fatalf("hooks listados: %+v", view.Projects)
	}
	// One of them goes away before the click: its failure does not stop the others.
	_ = os.Remove(hookPathFor(dirs[1]))
	msg, err := homepage.RemoveAllHooks(view.Projects, u.removeHook)
	if err != nil || !strings.HasPrefix(msg, "2 hooks removidos.") || !strings.Contains(msg, "Não foi possível: "+dirs[1]+": não há hook") {
		t.Fatalf("resultado: %q %v", msg, err)
	}
	for _, d := range []string{tmp, dirs[0]} {
		if fileExists(hookPathFor(d)) {
			t.Fatalf("o hook de %s ficou", d)
		}
	}
	if !fileExists(fh) || calls != 0 {
		t.Fatal("tirou o hook de outra ferramenta ou pediu aprovação")
	}
}

// T200: in "Remover só o programa", the box unchecked changes nothing in the
// vault; checked, it takes the access in one request, and the end says how to
// come back.
func TestT200ProgramOnlyRevoke(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-200aa")
	reqs := recordRequests(v.app, testGrant, nil)
	if err := v.u.run(nil, false, false, false); err != nil {
		t.Fatal(err)
	}
	if !v.opens(t) || !v.remoteHasSelf(t) || fileExists(v.bin) || len(*reqs) != 1 || release.UninstallRevokeKey((*reqs)[0]) != "" {
		t.Fatal("desmarcada, mexeu no cofre")
	}
	if !strings.Contains(v.u.finished(), "reinstalar continua") {
		t.Fatalf("mensagem: %q", v.u.finished())
	}

	_ = os.WriteFile(v.bin, []byte("binario"), 0o755)
	v.u = newHomeUninstall(v.app)
	v.u.exe = func() (string, error) { return v.bin, nil }
	if err := v.u.run(nil, false, true, false); err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 2 || release.UninstallRevokeKey((*reqs)[1]) != v.self {
		t.Fatalf("pedidos: %d", len(*reqs))
	}
	if v.opens(t) || v.remoteHasSelf(t) || fileExists(v.bin) {
		t.Fatal("marcada, o acesso não saiu ou o programa ficou")
	}
	if !fileExists(v.app.vaultDir()) || !fileExists(v.app.devicePath()) {
		t.Fatal("só o programa removeu o cofre ou a chave")
	}
	if v.u.finished() != msgProgramRevoked || !strings.Contains(msgProgramRevoked, "Dar acesso a este computador") {
		t.Fatalf("mensagem: %q", v.u.finished())
	}
	// Again, with nothing left to take: one plain request.
	_ = os.WriteFile(v.bin, []byte("binario"), 0o755)
	v.u = newHomeUninstall(v.app)
	v.u.exe = func() (string, error) { return v.bin, nil }
	if err := v.u.run(nil, false, true, false); err != nil || len(*reqs) != 3 || release.UninstallRevokeKey((*reqs)[2]) != "" {
		t.Fatalf("de novo: %v", err)
	}
}

// T197: no vault file opens with this computer's key any more, but
// computadores.json still names it: the request still takes the name out
// (the order of §34.1), with no file to show, before anything is removed.
func TestT197UninstallRevokeNameOnly(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-197cc")
	app := v.app
	mustRun(t, app, 0, "recipients", "remove", v.self, "--cofre")
	if v.opens(t) {
		t.Fatal("o acesso não saiu dos arquivos")
	}
	repo := app.vaultRepo(mustDevice(t, app))
	app.setComputerName(repo, v.self, "Notebook da Ana")
	if !strings.Contains(gitT(t, v.bare, "show", vault.Branch+":"+computersFile), v.self) {
		t.Fatal("o nome não chegou ao repositório")
	}
	reqs := recordRequests(app, testGrant, nil)
	if err := v.u.run(nil, false, true, false); err != nil {
		t.Fatal(err)
	}
	if len(*reqs) != 1 || release.UninstallRevokeKey((*reqs)[0]) != v.self || len((*reqs)[0].Files) != 0 {
		t.Fatalf("pedidos: %d", len(*reqs))
	}
	if strings.Contains(gitT(t, v.bare, "show", vault.Branch+":"+computersFile), `"`+v.self+`"`) {
		t.Fatal("computadores.json do repositório ainda lista este computador")
	}
	if fileExists(v.bin) || v.u.finished() != msgProgramRevoked {
		t.Fatalf("o programa ficou: %q", v.u.finished())
	}
	if ev := eventsOf(t, app, (*reqs)[0].ID); strings.Join(ev, ",") != "requested,approved,uninstalled" {
		t.Fatalf("eventos do pedido: %v", ev)
	}
}

// T198 in the home: a page's write still waiting for its commit when the
// round starts goes before the HEAD kept, so undoing the removal never takes
// it (§34.2: "antes de recifrar, a fila guarda o HEAD do cofre").
func TestT198UninstallRevertKeepsPendingWrite(t *testing.T) {
	v := newS34Vault(t, "EGCAN-s34-198ee")
	app := v.app
	if err := os.RemoveAll(v.bare); err != nil {
		t.Fatal(err)
	}
	app.send = newGitQueue(app)
	app.send.interval = time.Hour
	defer app.send.close(10 * time.Second)
	q := app.send
	q.hold.Lock() // the worker stops before its round: the write and the job meet in it
	other := v.other.Recipient().String()
	app.setComputerName(app.vaultRepo(mustDevice(t, app)), other, "Desktop do escritório")
	errc := make(chan error, 1)
	go func() { errc <- v.u.run(nil, false, true, false) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		q.mu.Lock()
		n := len(q.queue)
		q.mu.Unlock()
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			q.hold.Unlock()
			t.Fatal("o pedido não chegou à fila")
		}
		time.Sleep(10 * time.Millisecond)
	}
	q.hold.Unlock()
	if err := <-errc; err == nil || err.Error() != msgRevokeReverted {
		t.Fatalf("erro: %v", err)
	}
	names := string(mustRead(t, filepath.Join(app.vaultDir(), computersFile)))
	if !strings.Contains(names, "Desktop do escritório") || !strings.Contains(names, `"`+v.self+`"`) {
		t.Fatalf("desfazer levou a gravação da página: %s", names)
	}
	if !strings.Contains(gitT(t, app.vaultDir(), "show", "HEAD:"+computersFile), "Desktop do escritório") {
		t.Fatal("a gravação da página não entrou num commit")
	}
	if !v.opens(t) || !fileExists(v.bin) {
		t.Fatal("o cofre não voltou ou o programa saiu")
	}
}
