package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

// hookScript is the pre-commit hook. Without envguard on the PATH (after
// uninstalling) it warns and lets the commit go on (doc 06 §11).
const hookScript = "#!/bin/sh\n# envguard-hook\nif command -v envguard >/dev/null 2>&1; then exec envguard check; fi\necho \"aviso: envguard não encontrado; o check do EnvGuard foi pulado\" >&2\n"

// egRun finds a script that calls EnvGuard, by either name.
var egRun = regexp.MustCompile(`\b(envguard|eg)(-rc)? run\b`)

const hookMarker = "# envguard-hook"

// homeUninstall is "Desinstalar" on the Configuração page (doc 06 §11).
type homeUninstall struct {
	a       *App
	exe     func() (string, error)
	mu      sync.Mutex
	done    string
	stopped chan struct{}
	once    sync.Once
	roots   []string // the home's index the last time the page was shown
	// profileLater is the window's browser folder, still in use when
	// Desinstalar ran from the window itself: it goes when the window closes
	// (item 13 do reteste).
	profileLater string
	left         []string // what could not be removed
	// clearProfile is appwindow.Clear (tests replace it).
	clearProfile func() error
}

func newHomeUninstall(a *App) *homeUninstall {
	return &homeUninstall{a: a, exe: currentExecutable, stopped: make(chan struct{}), clearProfile: appwindow.Clear}
}

func currentExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

func (u *homeUninstall) finished() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.done
}

// view lists what each option removes and the projects that still use envguard.
func (u *homeUninstall) view(roots []string) homepage.UninstallView {
	a := u.a
	v := homepage.UninstallView{Which: whichExecutable()}
	if v.Which == "WSL" && a.windowsExe() != "" {
		v.OtherSide = "Windows"
	}
	if exe, err := u.exe(); err == nil {
		for _, p := range programFiles(exe) {
			v.Program = append(v.Program, p)
			if old := oldExecutable(p); fileExists(old) {
				v.Program = append(v.Program, old)
			}
		}
	}
	v.Program = append(v.Program, shortcuts()...)
	v.Program = append(v.Program, noticeRegistrationFor().items...)
	for _, p := range []string{a.devicePath(), a.vaultDir(), a.linksPath(), a.defaultsPath(), a.auditPath()} {
		if p != "" && fileExists(p) {
			v.Data = append(v.Data, p)
		}
	}
	if p, err := appwindow.ProfileDir(); err == nil && fileExists(p) {
		v.Data = append(v.Data, p)
	}
	dev := a.loadDeviceQuiet()
	if dev != nil {
		v.HasRemote = dev.Config.VaultRemote != ""
		v.LastDoor = a.lastDoor(dev)
		if a.annexOf() != nil {
			for _, e := range dev.WSL {
				v.Program = append(v.Program, "O EnvGuard do "+e.Distro+" (WSL), do mesmo jeito que aqui")
			}
		}
	}
	u.mu.Lock()
	u.roots = append([]string(nil), roots...)
	u.mu.Unlock()
	v.Projects = u.cleanups(roots)
	return v
}

// cleanups returns the folders (from the home's index and the audit) whose
// pre-commit hook or package.json still call envguard.
func (u *homeUninstall) cleanups(roots []string) []homepage.Cleanup {
	src := u.a.gitSource()
	seen := map[string]bool{}
	var dirs []string
	add := func(d string) {
		if d == "" || !filepath.IsAbs(d) {
			return
		}
		// The same folder by a link and by its resolved path (/var and
		// /private/var on macOS) is listed once, in the first form seen.
		k := canonDir(d)
		if seen[k] {
			return
		}
		seen[k] = true
		dirs = append(dirs, d)
	}
	for _, r := range roots {
		add(r)
	}
	// Every folder the audit names, so that projects that left the vault (or
	// were never in the index) are listed too (achado 88 da bateria de QA).
	if events, err := audit.ReadAll(u.a.auditPath()); err == nil {
		for _, ev := range events {
			for _, k := range []string{"project_root", "project", "cwd", "folder", "previous_folder"} {
				if s, ok := ev.Fields[k].(string); ok && s != "" {
					if r := src.Toplevel(s); r != "" {
						add(sameForm(s, r))
					} else {
						add(s)
					}
				}
			}
		}
	}
	vdir := u.a.vaultDir()
	var out []homepage.Cleanup
	for _, d := range dirs {
		if vdir != "" && (d == vdir || strings.HasPrefix(d, vdir+string(filepath.Separator))) {
			continue
		}
		c := homepage.Cleanup{Dir: d}
		if hook := hookPathIn(src, d); hook != "" {
			if b, err := os.ReadFile(hook); err == nil && bytes.Contains(b, []byte(hookMarker)) {
				c.Hook = true
			}
		}
		if b, err := os.ReadFile(filepath.Join(d, "package.json")); err == nil && egRun.Match(b) {
			c.Scripts = true
		}
		if c.Hook || c.Scripts {
			if c.Hook && !c.Scripts && hookSeen(src, out, c.Dir) {
				continue
			}
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out
}

// hookSeen tells whether a folder of out already has the same hook as dir (a
// subfolder of a repository listed before).
func hookSeen(src gitinfo.Source, out []homepage.Cleanup, dir string) bool {
	h := hookPathIn(src, dir)
	for _, c := range out {
		if c.Hook && hookPathIn(src, c.Dir) == h {
			return true
		}
	}
	return false
}

func hookPathFor(dir string) string { return hookPathIn(gitinfo.Live{}, dir) }

// hookPathIn is the pre-commit hook of dir's repository, by what src says;
// in the home, the git queue's answers (doc 06 §25.8).
func hookPathIn(src gitinfo.Source, dir string) string {
	if src.Toplevel(dir) == "" {
		return ""
	}
	hooks := src.Hooks(dir)
	if hooks == "" {
		return ""
	}
	return filepath.Join(hooks, "pre-commit")
}

// removeHook deletes the EnvGuard pre-commit hook of dir; another hook is kept.
func (u *homeUninstall) removeHook(dir string) error {
	hook := hookPathIn(u.a.gitSource(), dir)
	if hook == "" {
		return errors.New("não é um repositório git")
	}
	b, err := os.ReadFile(hook)
	if err != nil {
		return errors.New("não há hook")
	}
	if !bytes.Contains(b, []byte(hookMarker)) {
		return errors.New("o hook não é do EnvGuard; nada foi mudado")
	}
	return os.Remove(hook)
}

// run removes the program (all=false) or everything on this computer. It asks
// for the code or the login first, never by the window without a new code.
// With revoke, the same request also takes this computer's key out of the
// vault files (doc 06 §34.1, decisão 76): the approval shows both actions,
// the end of the key and the files; the removal reaches the repository before
// anything is removed, and a sending that fails changes nothing (§34.2).
//
// From the home, the approval comes in its window (doc 06 §29.2) and the
// result page shows there; the home closes after showing it. The error says
// why nothing was removed; a denied or expired approval is
// errUninstallDenied, which the home shows as "Negado.".
func (u *homeUninstall) run(w *homepage.Window, all, revoke, lose bool) error {
	if w == nil {
		return u.runWith(u.a, all, revoke, lose)
	}
	var err error
	_, _ = u.a.withHomeWindow(w, "", "", func(b *App) int {
		err = u.runWith(b, all, revoke, lose)
		return 0
	})
	return err
}

// errUninstallDenied: the approval was denied or expired; the home says
// "Negado." (doc 06 §29.4).
var errUninstallDenied = homepage.ErrUninstallDenied

// errUninstallFull: an approval by the click alone (the window without a new
// code) never uninstalls (doc 06 §34.1).
var errUninstallFull = errors.New("a desinstalação pede o código, a passkey ou o login; nada foi removido")

func (u *homeUninstall) runWith(a *App, all, revoke, lose bool) error {
	stderr := a.stderr()
	fail := func(err error) error {
		fmt.Fprintf(stderr, "EnvGuard: %s\n", sentence(err.Error()))
		return err
	}
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	mode := "programa"
	if all {
		mode = "tudo"
	}
	if all && !lose && a.lastDoor(dev) {
		return fail(fmt.Errorf("nada foi removido: %w. Para perder os segredos de propósito, marque isso na página", errLastDoor))
	}
	var rv *revokePlan
	if revoke && dev.Config.VaultRemote != "" {
		p, err := a.planRevoke(dev, lose)
		if err != nil {
			return fail(fmt.Errorf("o acesso deste computador não foi tirado e nada foi removido: %w", err))
		}
		rv = p
	}
	argv := []string{"uninstall", mode}
	var req *request.Request
	var err error
	if rv != nil {
		argv = append(argv, release.UninstallRevokeMark, rv.pub)
	}
	if rv != nil && len(rv.plans) > 0 {
		req, err = a.pageReq(request.NewBatchWith("uninstall", rv.paths(), argv, a.reqGit()))
		if err == nil {
			for i, ref := range req.Files {
				if ref.SHA256 != sha256Hex(rv.plans[i].data) {
					err = errors.New("um arquivo do cofre mudou enquanto o pedido era preparado; tente de novo")
				}
			}
		}
	} else {
		req, err = a.pageReq(request.NewNoFile("uninstall", argv))
	}
	if err != nil {
		return fail(fmt.Errorf("nada foi removido: %w", err))
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return fail(fmt.Errorf("não foi possível gravar a auditoria (%v); nada foi removido", err))
	}
	grant, err := a.releaser(dev.Config).Release(a.baseCtx(), req)
	if err != nil {
		a.releaseFailed(log, req.ID, err)
		fmt.Fprintln(stderr, "EnvGuard: a desinstalação não foi aprovada; nada foi removido.")
		return errUninstallDenied
	}
	if grant == nil || grant.Method == release.MethodConfirm {
		_ = log.Append("denied", req.ID, map[string]any{"reason": "a desinstalação exige autenticação completa"})
		return fail(errUninstallFull)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return fail(fmt.Errorf("não foi possível gravar a auditoria (%v); nada foi removido", err))
	}
	if rv != nil {
		id, err := dev.AgeIdentity()
		if err != nil {
			return fail(fmt.Errorf("o acesso deste computador não foi tirado e nada foi removido: %v", err))
		}
		if _, err := a.revokeAndSend(id, rv, req, log); err != nil {
			return fail(err)
		}
	}
	// The WSL that follows this computer goes too (doc 06 §44), after the
	// access of this side reached the repository.
	wslNote := a.annexUninstallAll(dev, all, revoke)
	fields := map[string]any{"mode": mode}
	if rv != nil {
		fields["revoked"] = true
	}
	if err := log.Append("uninstalled", req.ID, fields); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	var removed, failed []string
	var clean cleanup
	rm := func(p string, dir bool) {
		var err error
		if dir {
			err = os.RemoveAll(p)
		} else {
			err = os.Remove(p)
		}
		if err != nil && !os.IsNotExist(err) {
			failed = append(failed, p)
			return
		}
		removed = append(removed, p)
	}
	if all {
		// The pre-commit hooks of EnvGuard in the projects (another hook is
		// kept); package.json scripts stay, listed on the page. Before
		// the audit goes: it names the projects.
		u.mu.Lock()
		roots := u.roots
		u.mu.Unlock()
		for _, c := range u.cleanups(roots) {
			if !c.Hook {
				continue
			}
			if err := u.removeHook(c.Dir); err != nil {
				failed = append(failed, hookPathIn(u.a.gitSource(), c.Dir))
			} else {
				removed = append(removed, hookPathIn(u.a.gitSource(), c.Dir))
			}
		}
	}
	if all {
		if vdir := a.vaultDir(); vdir != "" && fileExists(vdir) {
			if fileExists(filepath.Join(vdir, ".git")) || isEmptyDir(vdir) {
				rm(vdir, true)
			} else {
				failed = append(failed, vdir+" (não parece o cofre; apague você)")
			}
		}
		for _, p := range []string{a.linksPath(), a.defaultsPath(), a.rotationFile(), a.rotationFile() + ".aberto", a.devicePath(), a.auditPath()} {
			if p != "" && fileExists(p) {
				rm(p, false)
				_ = os.Remove(filepath.Dir(p)) // only if empty
			}
		}
		// The window's browser profile (doc 06 §18.5); "só o programa" keeps it.
		// Desinstalar usually runs in that window: the folder is still in
		// use and goes when the window closes (finishProfile).
		if p, err := appwindow.ProfileDir(); err == nil && fileExists(p) {
			switch err := u.clearProfile(); {
			case err == nil:
				removed = append(removed, p)
				_ = os.Remove(filepath.Dir(p)) // only if empty
			case errors.Is(err, appwindow.ErrInUse):
				u.mu.Lock()
				u.profileLater = p
				u.mu.Unlock()
				if runtime.GOOS == "windows" {
					clean.addWindow(p)
				}
			default:
				failed = append(failed, p)
			}
		}
	}
	r := &removal{removed: removed, failed: failed, clean: clean}
	u.removeProgram(r)
	r.report(stderr)
	if all {
		// Last, so the lines above still go to home.log. The log of the home apart from the terminal and the key of home
		// --fechar (doc 06 §27.12), with the folder of the audit if it is
		// left empty.
		u.removeHomeFiles(r)
	}
	r.finish()
	failed = r.failed
	msg := "O EnvGuard foi removido deste computador."
	switch {
	case !all && rv != nil:
		msg = msgProgramRevoked
	case !all:
		msg = "O programa foi removido. A chave deste computador, o cofre e a auditoria continuam; reinstalar continua de onde parou."
	}
	msg += wslNote
	u.mu.Lock()
	if u.profileLater != "" || r.clean.pending() {
		msg += " O que esta janela ainda usa sai quando ela fechar."
	}
	u.done, u.left = msg, failed
	u.mu.Unlock()
	if len(failed) == 0 {
		// The page closes it before (doc 06 §48.1); this is for a page
		// that never showed. With something left, it stays to be read.
		go func() {
			time.Sleep(time.Minute)
			u.once.Do(func() { close(u.stopped) })
		}()
	}
	return nil
}

// leftovers is what could not be removed, listed on the last page.
func (u *homeUninstall) leftovers() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.left...)
}

// removal is what a removal did and what goes after EnvGuard closes.
type removal struct {
	removed, failed []string
	clean           cleanup
}

// file removes p. In use on Windows, it goes after EnvGuard closes.
func (r *removal) file(p string) {
	err := os.Remove(p)
	switch {
	case err == nil || os.IsNotExist(err):
		r.removed = append(r.removed, p)
	case runtime.GOOS == "windows":
		r.clean.Files = append(r.clean.Files, p)
	default:
		r.failed = append(r.failed, p)
	}
}

// addWindow adds the window's browser folder at p and the window program's
// folder next to it.
func (c *cleanup) addWindow(p string) {
	c.Dirs = append(c.Dirs, p, filepath.Join(filepath.Dir(p), "janela"))
	c.Empty = append(c.Empty, filepath.Dir(p))
}

// removeProgram removes this installation's shortcuts, notices, executables
// and PATH line.
func (u *homeUninstall) removeProgram(r *removal) {
	for _, s := range shortcuts() {
		r.file(s)
	}
	reg := noticeRegistrationFor()
	for _, p := range reg.files {
		r.file(p)
	}
	if reg.remove != nil {
		if err := reg.remove(); err != nil {
			r.failed = append(r.failed, reg.what)
		} else {
			r.removed = append(r.removed, reg.what)
		}
	}
	exe, err := u.exe()
	if err != nil {
		return
	}
	// Both executables on Windows: envguard.exe and envguardw.exe (doc 06 §27.6).
	for _, p := range programFiles(exe) {
		if old := oldExecutable(p); fileExists(old) {
			r.file(old)
		}
		r.file(p)
	}
	if runtime.GOOS == "windows" {
		r.clean.Empty = append(r.clean.Empty, filepath.Dir(exe))
		return
	}
	// The PATH line of install.sh (doc 06 §30.2), only this
	// installation's and only if no EnvGuard is left in that folder.
	for _, rc := range removePathLines(filepath.Dir(exe), instance.Display()) {
		r.removed = append(r.removed, rc+" (linha do PATH; cópia do arquivo antes em "+rc+rcBackupSuffix+")")
	}
}

// finish starts the cleanup of what is in use.
func (r *removal) finish() {
	if r.clean.pending() || len(r.clean.Empty) > 0 {
		if err := startCleanup(r.clean); err != nil {
			r.failed = append(append(r.failed, r.clean.Files...), r.clean.Dirs...)
			r.clean = cleanup{}
		}
	}
}

// report says what was done, in the terminal or in home.log.
func (r *removal) report(stderr io.Writer) {
	for _, p := range r.removed {
		fmt.Fprintf(stderr, "EnvGuard: removido %s\n", p)
	}
	for _, p := range append(append([]string(nil), r.clean.Files...), r.clean.Dirs...) {
		fmt.Fprintf(stderr, "EnvGuard: sai quando o EnvGuard fechar: %s\n", p)
	}
	for _, p := range r.failed {
		fmt.Fprintf(stderr, "EnvGuard: não foi possível remover %s\n", p)
	}
}

// Desinstalar before the setup (doc 06 §48.2): without a configuration there
// is no key and no method to approve with, so one click removes the program.
// The vault and the audit of an earlier installation stay, and are listed.

// setupView is what goes and what stays.
func (u *homeUninstall) setupView() (program, kept []string) {
	program = u.view(nil).Program
	if p, err := appwindow.ProfileDir(); err == nil {
		for _, d := range []string{p, filepath.Join(filepath.Dir(p), "janela")} {
			if fileExists(d) {
				program = append(program, d)
			}
		}
	}
	for _, p := range []string{u.a.vaultDir(), u.a.auditPath()} {
		if p != "" && fileExists(p) {
			kept = append(kept, p)
		}
	}
	return program, kept
}

var errSetupConfigured = errors.New("este computador já foi configurado; abra o EnvGuard e desinstale por Configuração")

// setupRun removes the program. With a configuration on this computer, even
// one that does not open, nothing goes: that uninstall asks for the approval.
func (u *homeUninstall) setupRun() (left []string, err error) {
	a := u.a
	if p := a.devicePath(); p == "" || fileExists(p) {
		return nil, errSetupConfigured
	}
	if p := a.auditPath(); p != "" && fileExists(p) {
		_ = audit.Open(p).Append("uninstalled", "", map[string]any{"mode": "programa", "configured": false})
	}
	r := &removal{}
	if p, err := appwindow.ProfileDir(); err == nil && fileExists(p) {
		switch err := u.clearProfile(); {
		case err == nil:
			r.removed = append(r.removed, p)
			_ = os.Remove(filepath.Dir(p)) // only if empty
		case errors.Is(err, appwindow.ErrInUse):
			u.mu.Lock()
			u.profileLater = p
			u.mu.Unlock()
			if runtime.GOOS == "windows" {
				r.clean.addWindow(p)
			}
		default:
			r.failed = append(r.failed, p)
		}
	}
	u.removeProgram(r)
	r.report(a.stderr())
	u.removeHomeFiles(r)
	r.finish()
	return r.failed, nil
}

// msgProgramRevoked ends "Remover só o programa" with the access taken (doc
// 06 §34.4).
const msgProgramRevoked = "O programa saiu, e este computador não abre mais o cofre. Para voltar, reinstale e, em outro computador, use Cofre → Dar acesso a este computador (a chave dele continua a mesma)."

// finishProfile removes the window's browser folder left by Desinstalar
// while the window was open: the home has closed, and the browser lets the
// folder go a moment after its window closes. It tries for up to wait.
func (u *homeUninstall) finishProfile(wait time.Duration) {
	u.mu.Lock()
	p := u.profileLater
	u.mu.Unlock()
	if p == "" {
		return
	}
	deadline := time.Now().Add(wait)
	for {
		err := u.clearProfile()
		if err == nil {
			_ = os.Remove(filepath.Dir(p)) // only if empty
			u.mu.Lock()
			u.profileLater = ""
			u.mu.Unlock()
			return
		}
		if !errors.Is(err, appwindow.ErrInUse) || time.Now().After(deadline) {
			fmt.Fprintf(u.a.stderr(), "EnvGuard: não foi possível remover %s; feche as janelas do EnvGuard e apague a pasta.\n", p)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// sendVault sends the vault to its repository now and confirms that nothing
// is left to send. The home's background sending finishes first.
func (u *homeUninstall) sendVault(repo *vault.Repo) error {
	a := u.a
	if a.send != nil {
		// The git queue sends what is pending and says what is left (doc 06
		// §25.8).
		o, ok := a.send.syncNow("", 3*vault.GitTimeout)
		switch {
		case !ok:
			return errGitLate
		case o.err != nil:
			return plainGitError(o.err)
		case o.res.RegistryDropped:
			return ErrRegistryConflict
		case o.pending > 0:
			return errors.New("ainda há alterações não enviadas")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*vault.GitTimeout)
	defer cancel()
	res, err := repo.Sync(ctx)
	a.regInvalidate()
	if err != nil {
		return plainGitError(err)
	}
	if res.RegistryDropped {
		return ErrRegistryConflict
	}
	if st := repo.Status(); st.Pending > 0 {
		return errors.New("ainda há alterações não enviadas")
	}
	return nil
}

// removeHomeFiles removes home.log (and home.log.old), the key of the control
// port of home --fechar and the note the WSL reads to open its page in this
// window. The home still running may hold home.log open: on Windows it goes
// after the home closes.
func (u *homeUninstall) removeHomeFiles(r *removal) {
	a := u.a
	auditFile := a.auditPath()
	if auditFile == "" {
		return
	}
	dir := filepath.Dir(auditFile)
	if port := instance.ControlPort(a.homePort()); port > 0 {
		_ = os.Remove(a.controlFile(port))
	}
	_ = os.Remove(instance.WSLWindowFile(dir))
	if log := winmode.LogPath(auditFile); log != "" {
		for _, p := range []string{log, log + ".old"} {
			if fileExists(p) {
				r.file(p)
			}
		}
	}
	if runtime.GOOS == "windows" {
		r.clean.Empty = append(r.clean.Empty, dir)
	}
	_ = os.Remove(dir) // only if empty
}

// noticeReg is what the approval notices registered (doc 06 §19.4, §19.6):
// items to list on the page, files to delete and the Windows registration.
type noticeReg struct {
	items  []string
	files  []string
	what   string
	remove func() error
}

// noticeRegistrationFor is replaced in tests, which never touch the real
// registration.
var noticeRegistrationFor = noticeRegistration

func noticeRegistration() noticeReg {
	var r noticeReg
	switch {
	case runtime.GOOS == "windows":
		exe, err := currentExecutable()
		if err == nil {
			for _, name := range []string{"envguard.png", "envguard.ico"} {
				if p := filepath.Join(filepath.Dir(exe), name); fileExists(p) {
					r.files = append(r.files, p)
				}
			}
		}
		r.what = `HKCU\Software\Classes\` + notify.Scheme()
		r.items = append(append(r.items, r.files...), r.what)
		r.remove = func() error { return notify.RunPowerShell(context.Background(), notify.UnregisterScript("", "")) }
	case notify.IsWSL():
		f, err := notify.FindWindowsFolders()
		if err != nil || !notify.StateOf(f).FromWSL {
			return r
		}
		_, winDir := f.WSLIconDir()
		r.what = "atalho " + notify.Shortcut() + " e link " + notify.Scheme() + ": do Windows (" + winDir + ")"
		r.items = []string{f.WinAppData + `\Microsoft\Windows\Start Menu\Programs\` + notify.Shortcut() + `.lnk`, winDir, `HKCU\Software\Classes\` + notify.Scheme()}
		r.remove = func() error { return notify.UnregisterFromWSL(context.Background(), f) }
	case runtime.GOOS == "linux":
		for _, p := range []string{notify.LinuxIcon(), notify.LinuxDesktopFile()} {
			if p != "" && fileExists(p) {
				r.files = append(r.files, p)
			}
		}
		r.items = r.files
	}
	return r
}

// programFiles are the executables of this installation: exe and, on
// Windows, the other of envguard.exe and envguardw.exe when it is there
// (doc 06 §27.6), and the window program next to it (envguard-janela,
// §39.2). The terminal one comes first.
func programFiles(exe string) []string {
	cli, win, ok := instance.Executables(exe)
	if !ok {
		return []string{exe}
	}
	out := []string{exe}
	if strings.ToLower(filepath.Ext(exe)) == ".exe" {
		out = out[:0]
		for _, p := range []string{cli, win} {
			if p == exe || fileExists(p) {
				out = append(out, p)
			}
		}
	}
	if j := appwindow.WindowProgramFor(cli); fileExists(j) {
		out = append(out, j)
	}
	if s := ownShortcut(cli); s != "" {
		out = append(out, s)
	}
	return out
}

// ownShortcut is the short command (eg) next to cli, only when it is
// EnvGuard's: a link to cli or, on Windows, a copy with the same content
// (doc 06 §42). Another program called eg is never touched.
func ownShortcut(cli string) string {
	p := instance.Shortcut(cli)
	if p == "" {
		return ""
	}
	if target, err := os.Readlink(p); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(p), target)
		}
		if filepath.Clean(target) == filepath.Clean(cli) || sameFile(target, cli) {
			return p
		}
		return ""
	}
	if strings.ToLower(filepath.Ext(cli)) != ".exe" {
		return ""
	}
	a, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(cli)
	if err != nil || !bytes.Equal(a, b) {
		return ""
	}
	return p
}

func oldExecutable(exe string) string {
	ext := filepath.Ext(exe)
	return filepath.Join(filepath.Dir(exe), strings.TrimSuffix(filepath.Base(exe), ext)+".old"+ext)
}

// shortcuts are the Windows Start menu and desktop shortcuts made by install.ps1.
func shortcuts() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	var out []string
	if d := os.Getenv("APPDATA"); d != "" {
		out = append(out, filepath.Join(d, "Microsoft", "Windows", "Start Menu", "Programs", instance.Display()+".lnk"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(h, "Desktop", instance.Display()+".lnk"))
	}
	var have []string
	for _, p := range out {
		if fileExists(p) {
			have = append(have, p)
		}
	}
	return have
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func isEmptyDir(p string) bool {
	entries, err := os.ReadDir(p)
	return err == nil && len(entries) == 0
}

// removePathLines takes out of ~/.bashrc and ~/.zshrc the line install.sh
// added for dir with this installation's mark (doc 06 §30.2): exactly
// `export PATH="<dir>:$PATH" # <mark>`, so the line of the other installation
// (EnvGuard or EnvGuard RC) and the user's own lines stay. Nothing is touched
// while another EnvGuard executable is still in dir. It returns the files
// changed.
func removePathLines(dir, mark string) []string {
	for _, name := range []string{"envguard", "envguard-rc", "envguardw", "envguard-rcw"} {
		for _, ext := range []string{"", ".exe"} {
			if fileExists(filepath.Join(dir, name+ext)) {
				return nil
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	line := `export PATH="` + dir + `:$PATH" # ` + mark
	var changed []string
	for _, rc := range []string{".bashrc", ".zshrc"} {
		p := filepath.Join(home, rc)
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		lines := strings.SplitAfter(string(data), "\n")
		out := make([]string, 0, len(lines))
		found := false
		for i, l := range lines {
			if strings.TrimRight(l, "\r\n") == line {
				found = true
				// The blank line install.sh put before it goes too.
				if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" && i > 0 {
					out = out[:n-1]
				}
				continue
			}
			out = append(out, l)
		}
		if !found {
			continue
		}
		if replaceFileSafely(p, data, []byte(strings.Join(out, "")), info.Mode().Perm()) == nil {
			changed = append(changed, p)
		}
	}
	return changed
}

// rcBackupSuffix names the copy of a shell file kept before the Desinstalar
// changes it (issue #30): ~/.bashrc.envguard-antes.
const rcBackupSuffix = ".envguard-antes"

// replaceFileSafely writes data in place of path without ever leaving it cut
// (issue #30): first a copy of the old content next to it (kept, never
// overwritten), then the new content in a temporary file of the same folder,
// synced, renamed over path. A failure at any step leaves path as it was.
func replaceFileSafely(path string, old, data []byte, perm os.FileMode) error {
	backup := path + rcBackupSuffix
	if _, err := os.Lstat(backup); os.IsNotExist(err) {
		if err := os.WriteFile(backup, old, perm); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".envguard-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // gone after the rename; left only on failure
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		return err
	}
	return os.Rename(name, path)
}
