package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Avisos de aprovação (doc 06 §19). A request made in the terminal (run, edit)
// shows a system notice next to the approval page; requests started in the
// home do not. The notice has names only and never approves anything.

// approvalNotice returns the function that shows the notice for req, or nil
// when the notices are off on this computer.
func (a *App) approvalNotice(cfg keystore.Config, req *request.Request) func(ctx context.Context, approvalURL string) {
	if cfg.NoApprovalNotice {
		return nil
	}
	n := noticeOf(req)
	n.Side = noticeSide(install.Current())
	show := a.Notify
	if show == nil {
		show = a.defaultNotify
	}
	return func(ctx context.Context, approvalURL string) {
		n := n
		n.URL = approvalURL
		_ = show(ctx, n)
	}
}

func (a *App) defaultNotify(ctx context.Context, n notify.Notice) error {
	return systemNotify(ctx, n, a.openFunc())
}

// systemNotify shows a notice on this computer; tests replace it, so that
// they never show a real notice.
var systemNotify = func(ctx context.Context, n notify.Notice, open func(string) error) error {
	return (&notify.Notifier{Open: open}).Show(ctx, n)
}

// openFunc opens pages the way every other page opens (doc 06 §18): the
// EnvGuard window, or the default browser when the user chose it.
func (a *App) openFunc() func(string) error { return a.openPage }

// noticeSide names the WSL in the notice (doc 06 §20.4): its notices land in
// the Windows notification center, next to the Windows installation's.
func noticeSide(inst install.Info) string {
	if !inst.WSL {
		return ""
	}
	return strings.NewReplacer("(", "", ")", "").Replace(inst.Side)
}

// noticeOf takes from req only what the approval page already shows.
func noticeOf(req *request.Request) notify.Notice {
	n := notify.Notice{Project: projectName(req), Tag: req.Tag, Op: req.Op}
	if req.File != "" {
		n.File = filepath.Base(req.File)
	}
	if req.Op == "run" && len(req.Argv) > 0 {
		n.Op = "run · " + strings.Join(req.Argv, " ")
	}
	if s := req.SSH; s != nil {
		n.Project, n.File, n.Op = s.Server, "", "ssh · "+s.User
		if s.Server == "" {
			n.Project, n.Op = s.Key, "ssh"
			if len(s.Targets) > 0 {
				n.Project = strings.Join(s.TargetNames(), ", ")
			}
		}
	}
	return n
}

// projectName is the project's folder name, as in the approval page title.
func projectName(req *request.Request) string {
	name := ""
	switch {
	case req.Vault != "":
		name = req.Vault
		if i := strings.LastIndex(name, "/"); i > 0 {
			name = name[:i]
		}
	case req.ProjectRoot != "":
		name = req.ProjectRoot
	}
	name = strings.TrimRight(name, `/\`)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// withNotice sets the notice on the releasers that open an approval page.
func withNotice(r release.Releaser, fn func(ctx context.Context, approvalURL string)) release.Releaser {
	if fn == nil {
		return r
	}
	switch v := r.(type) {
	case *release.TOTP:
		v.Notify = fn
	case *release.OIDC:
		v.Notify = fn
	case *release.Confirm:
		v.Notify = fn
	case *release.Passkey:
		v.Notify = fn
		if v.Login != nil {
			withNotice(v.Login, fn)
		}
	}
	return r
}

// cmdOpenApproval is the hidden `envguard __abrir <endereço>`, called by the
// envguard: link of a Windows notice (§19.3). It opens the address only if it
// is an approval page of this computer whose request still waits; anything
// else does nothing, silently. It never approves.
func (a *App) cmdOpenApproval(args []string) int {
	if len(args) != 1 {
		return 2
	}
	if err := notify.OpenIfWaiting(context.Background(), args[0], a.openFunc()); err != nil {
		return 1
	}
	return 0
}

// cmdIcon is the hidden `envguard __icone png|ico <arquivo>`: the installers
// take the shield icon from the program they just installed (§19.4, §19.6).
func (a *App) cmdIcon(args []string) int {
	if len(args) != 2 {
		return 2
	}
	var data []byte
	switch args[0] {
	case "png":
		data = notify.IconPNG()
	case "ico":
		data = notify.IconICO()
	default:
		return 2
	}
	if err := os.MkdirAll(filepath.Dir(args[1]), 0o755); err != nil {
		fmt.Fprintf(a.stderr(), "erro: %v\n", err)
		return 1
	}
	if err := os.WriteFile(args[1], data, 0o644); err != nil {
		fmt.Fprintf(a.stderr(), "erro: %v\n", err)
		return 1
	}
	return 0
}

// ---------------------------------------------------------------- home

// noticesView is the Avisos section of Configuração.
func (a *App) noticesView() homepage.NoticesView {
	v := homepage.NoticesView{On: true}
	if dev := a.loadDeviceQuiet(); dev != nil {
		v.On = !dev.Config.NoApprovalNotice
	}
	env := notify.Here()
	if a.NoticeEnv != nil {
		env = *a.NoticeEnv
	}
	switch notify.Choose(env) {
	case notify.Windows:
		v.Where = "Windows"
		if env.WSL {
			v.Where = "WSL"
			if st, ok := a.wslNoticeState(); ok {
				v.Registered = st.Registered
				v.CanRegisterWSL = !st.WindowsInstalled
				v.FromWSL = st.FromWSL
				// The shortcut opens this WSL's home (doc 06 §30.12).
				v.OldWSL = st.NoWSLG && !st.WindowsInstalled
			}
		} else if runtime.GOOS == "windows" {
			if f, err := notify.FindWindowsFolders(); err == nil {
				v.Registered = fileExists(f.StartMenuShortcut())
			}
		}
	case notify.Linux:
		v.Where = "Linux"
		v.Registered = true
	default:
		if env.GOOS == "darwin" {
			v.Unsupported = "No Mac, o EnvGuard ainda não mostra avisos."
		} else {
			v.Unsupported = "Este computador não tem área de trabalho com notify-send; os pedidos não mostram aviso."
		}
	}
	return v
}

func (a *App) wslNoticeState() (notify.WSLState, bool) {
	if a.WSLState != nil {
		return a.WSLState()
	}
	f, err := notify.FindWindowsFolders()
	if err != nil {
		return notify.WSLState{}, false
	}
	st := notify.StateOf(f)
	st.NoWSLG = notify.FindWSLG() == ""
	return st, true
}

// setNotices turns the notices on or off. It does not decide who releases
// the secrets, so it needs no approval; it is recorded as config.
func (a *App) setNotices(on bool) error {
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	dev.Config.NoApprovalNotice = !on
	if err := audit.Open(a.auditPath()).Append("config", "", map[string]any{"approval_notice": on}); err != nil {
		return fmt.Errorf("auditoria indisponível: %w", err)
	}
	return keystore.Update(a.devicePath(), dev)
}

// testNotice is "Mostrar um aviso": an example notice, without request.
func (a *App) testNotice() error {
	show := a.Notify
	if show == nil {
		show = a.defaultNotify
	}
	err := show(context.Background(), notify.TestNotice())
	switch {
	case err == nil:
		return nil
	case errors.Is(err, notify.ErrNotRegistered):
		if notify.IsWSL() {
			return errors.New("o EnvGuard não está registrado no Windows. Use Ligar avisos do Windows ou instale o EnvGuard no Windows")
		}
		return errors.New("o EnvGuard não está registrado no menu Iniciar. Instale de novo com o " + installerName("ps1"))
	case errors.Is(err, notify.ErrUnsupported):
		return err
	}
	return fmt.Errorf("o aviso não pôde ser mostrado (%v)", err)
}

// registerWSLNotices is "Ligar avisos do Windows" (only WSL without the
// Windows installation): shortcut and envguard: link on the Windows side,
// pointing to this WSL's envguard.
func (a *App) registerWSLNotices() error {
	if !notify.IsWSL() {
		return errors.New("só no WSL")
	}
	f, err := notify.FindWindowsFolders()
	if err != nil {
		return err
	}
	if st := notify.StateOf(f); st.WindowsInstalled {
		return errors.New("o EnvGuard do Windows já está instalado; os avisos dele valem para o WSL")
	}
	exe, err := currentExecutable()
	if err != nil {
		return err
	}
	if err := notify.RegisterFromWSL(context.Background(), f, os.Getenv("WSL_DISTRO_NAME"), exe); err != nil {
		return fmt.Errorf("não foi possível registrar no Windows: %v", err)
	}
	_ = audit.Open(a.auditPath()).Append("config", "", map[string]any{"approval_notice_windows": "registered"})
	return nil
}
