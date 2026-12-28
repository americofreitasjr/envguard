// Package notify shows the approval notice (doc 06 §19): a system
// notification that a request made in the terminal waits for approval. It
// carries names only (project, file, tag, operation), never values, and never
// approves anything: the approval stays on the page.
//
// Windows and WSL use a Windows toast with the EnvGuard application identity
// (the Start menu shortcut with AppUserModelID "EnvGuard"), sent through
// PowerShell; Linux with a desktop uses notify-send; macOS shows nothing
// (decision 28). Any failure means no notice and no error on screen.
package notify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/winmode"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	_ "embed"
)

// AppID is the AppUserModelID written on the Start menu shortcut by
// install.ps1 (and by "Ligar avisos do Windows" in WSL).
func AppID() string { return instance.AppID() }

// Shortcut is the Start menu shortcut name (without .lnk).
// The test installation uses "EnvGuard RC" (doc 06 §23).
func Shortcut() string { return instance.Display() }

// Scheme is the link registered for the click on the notice (§19.3).
func Scheme() string { return instance.Scheme() }

// Title of every approval notice.
const Title = "Pedido de aprovação"

//go:embed envguard.png
var iconPNG []byte

// IconPNG is the shield logo, 128x128, used by the notices and the launchers.
func IconPNG() []byte { return append([]byte(nil), iconPNG...) }

// IconICO wraps IconPNG in a Windows .ico (one PNG entry, Vista and later).
func IconICO() []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, []uint16{0, 1, 1}) // reserved, type icon, count
	b.Write([]byte{128, 128, 0, 0})                              // width, height, colors, reserved
	_ = binary.Write(&b, binary.LittleEndian, []uint16{1, 32})   // planes, bit count
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(iconPNG)), 6 + 16})
	b.Write(iconPNG)
	return b.Bytes()
}

// Notice is what one approval notice says. Names only, never values.
type Notice struct {
	Project string
	File    string
	Tag     string
	// Op is the second line: "run · nest start --watch" or "edit".
	Op string
	// Side is the installation when it is the WSL ("WSL Ubuntu"), shown
	// after the project (doc 06 §20.4); empty elsewhere.
	Side string
	// URL is the approval page of this request; the click opens it again
	// through the envguard: link (Windows) or the notice button (Linux).
	URL string
}

// TestNotice is "Mostrar um aviso" (§19.4): no project, no request.
func TestNotice() Notice { return Notice{} }

func (n Notice) isTest() bool { return n.Project == "" && n.File == "" && n.URL == "" }

// Lines returns the title and the two lines of the notice, cleaned and cut.
func (n Notice) Lines() (title, line1, line2 string) {
	if n.isTest() {
		return "Aviso de teste", "Os pedidos de aprovação vão aparecer assim.", "Nenhum pedido foi feito."
	}
	project, file, tag := clean(n.Project, 60), clean(n.File, 60), clean(n.Tag, 30)
	if side := clean(n.Side, 30); side != "" {
		if project != "" {
			project += " (" + side + ")"
		} else {
			project = side
		}
	}
	switch {
	case project != "" && file != "":
		line1 = project + " pede os valores de " + file
	case file != "":
		line1 = "Um pedido para os valores de " + file
	default:
		line1 = project + " pede os valores de um arquivo"
	}
	if tag != "" {
		line1 += " (ambiente " + tag + ")"
	}
	return Title, line1, clean(n.Op, 100)
}

// clean removes control and direction characters (they could hide the project
// name) and cuts s to max runes.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u200b' || r == '\ufeff' {
			r = ' '
		}
		if n == max {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// LaunchURI is the envguard: link that the click on a Windows notice calls.
func LaunchURI(approvalURL string) string {
	if approvalURL == "" {
		return ""
	}
	return Scheme() + ":" + approvalURL
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ToastXML is the Windows notice. Every text goes through XML escaping, so a
// project named "<a>&" does not change the notice (T80). The logo in the body
// (appLogoOverride) is added by the script, from the shortcut's icon.
func ToastXML(n Notice) string {
	title, l1, l2 := n.Lines()
	var b strings.Builder
	b.WriteString("<toast")
	if u := LaunchURI(n.URL); u != "" {
		b.WriteString(` activationType="protocol" launch="` + xmlEscape(u) + `"`)
	}
	b.WriteString(`><visual><binding template="ToastGeneric">`)
	for _, t := range []string{title, l1, l2} {
		if t != "" {
			b.WriteString("<text>" + xmlEscape(t) + "</text>")
		}
	}
	b.WriteString("</binding></visual></toast>")
	return b.String()
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// ToastScript is the PowerShell that shows xml as a notice of appID. It does
// nothing (exit 3) unless the shortcut exists and carries appID: without the
// registration the notice would come without name and logo, or not at all.
// The XML goes in base64, so no text of the request reaches the script's code.
func ToastScript(xmlText, appID, shortcut string) string {
	return `$ErrorActionPreference = 'Stop'
$dir = [Environment]::GetFolderPath('Programs')
$name = ` + psQuote(shortcut+".lnk") + `
$lnk = Join-Path $dir $name
if (-not (Test-Path -LiteralPath $lnk)) { exit 3 }
$id = (New-Object -ComObject Shell.Application).NameSpace($dir).ParseName($name).ExtendedProperty('System.AppUserModel.ID')
if ($id -ne ` + psQuote(appID) + `) { exit 3 }
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$d = New-Object Windows.Data.Xml.Dom.XmlDocument
$d.LoadXml([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + base64.StdEncoding.EncodeToString([]byte(xmlText)) + `')))
$ico = (New-Object -ComObject WScript.Shell).CreateShortcut($lnk).IconLocation -replace ',-?\d+$', ''
if ($ico) {
  $png = [IO.Path]::ChangeExtension($ico, '.png')
  if (Test-Path -LiteralPath $png) {
    $img = $d.CreateElement('image')
    $img.SetAttribute('placement', 'appLogoOverride')
    $img.SetAttribute('src', ([Uri]$png).AbsoluteUri)
    $d.GetElementsByTagName('binding').Item(0).AppendChild($img) | Out-Null
  }
}
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier(` + psQuote(appID) + `).Show([Windows.UI.Notifications.ToastNotification]::new($d))
`
}

// EncodeCommand encodes a script for powershell.exe -EncodedCommand
// (base64 of UTF-16LE).
func EncodeCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// PowerShellArgs are the arguments of powershell.exe for script.
func PowerShellArgs(script string) []string {
	return []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", EncodeCommand(script)}
}

// NotifySendArgs builds the Linux notice. With actions, the notice has the
// "Abrir pedido" button and notify-send waits for it; without (old versions),
// the text ends saying that the approval window is open. Bodies may be read
// as markup, so <, > and & are escaped.
func NotifySendArgs(n Notice, icon string, actions bool) []string {
	title, l1, l2 := n.Lines()
	body := l1
	if l2 != "" {
		body += "\n" + l2
	}
	args := []string{"--app-name=" + instance.Display()}
	if icon != "" {
		args = append(args, "--icon="+icon)
	}
	if actions && n.URL != "" {
		args = append(args, "--action=abrir=Abrir pedido", "--wait")
	} else if n.URL != "" {
		body += "\nA janela de aprovação está aberta."
	}
	return append(args, "--", title, markupEscape(body))
}

func markupEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// Path is how this computer shows notices.
type Path int

const (
	None    Path = iota
	Windows      // toast through PowerShell (Windows and WSL)
	Linux        // notify-send
)

func (p Path) String() string {
	switch p {
	case Windows:
		return "Windows"
	case Linux:
		return "Linux"
	}
	return "nenhum"
}

// Env is what Choose looks at; tests fill it by hand.
type Env struct {
	GOOS          string
	WSL           bool
	Getenv        func(string) string
	HasNotifySend bool
}

// Choose picks the path: Windows and WSL always the Windows one (§19.6),
// Linux only with a graphical session and notify-send, macOS none.
func Choose(e Env) Path {
	switch e.GOOS {
	case "windows":
		return Windows
	case "linux":
		if e.WSL {
			return Windows
		}
		get := e.Getenv
		if get == nil {
			get = func(string) string { return "" }
		}
		if (get("DISPLAY") != "" || get("WAYLAND_DISPLAY") != "") && e.HasNotifySend {
			return Linux
		}
	}
	return None
}

// IsWSL reports whether this Linux runs inside WSL.
func IsWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	b, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// Here describes this computer.
func Here() Env {
	_, err := exec.LookPath("notify-send")
	return Env{GOOS: runtime.GOOS, WSL: IsWSL(), Getenv: os.Getenv, HasNotifySend: err == nil}
}

// LinuxIcon is where install.sh puts the icon (§19.6).
func LinuxIcon() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "icons", "hicolor", "128x128", "apps", instance.Command()+".png")
}

// LinuxDesktopFile is the launcher install.sh writes; it opens the home.
func LinuxDesktopFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "applications", instance.Command()+".desktop")
}

// Notifier shows notices on this computer.
type Notifier struct {
	// Open opens the approval page after a click on the Linux button.
	Open func(url string) error
	// Log receives one line when a notice fails (verbose mode); nil is silent.
	Log io.Writer
	// Env overrides the detection (tests).
	Env *Env
	// Run runs a program and returns its stdout (tests). Nil runs it.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// AppID and Shortcut override the registration looked for (tests with a
	// test identity); empty means AppID() and Shortcut().
	AppID, Shortcut string
}

func (nt *Notifier) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if nt.Run != nil {
		return nt.Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	winmode.HideConsole(cmd)
	cmd.Stdin = nil
	cmd.Stderr = io.Discard
	return cmd.Output()
}

func (nt *Notifier) logf(format string, a ...any) {
	if nt.Log != nil {
		fmt.Fprintf(nt.Log, "EnvGuard: aviso de aprovação não mostrado: "+format+"\n", a...)
	}
}

// Show shows n and returns when the notice is gone: at once on Windows, after
// the click or the end of ctx on Linux (ctx ends when the request ends, which
// closes notify-send, so a late click does nothing). Failures return an error
// for the test notice; callers of a real request ignore it.
func (nt *Notifier) Show(ctx context.Context, n Notice) error {
	env := Here()
	if nt.Env != nil {
		env = *nt.Env
	}
	var err error
	switch Choose(env) {
	case Windows:
		err = nt.showWindows(ctx, n)
	case Linux:
		err = nt.showLinux(ctx, n)
	default:
		err = ErrUnsupported
	}
	if err != nil && ctx.Err() == nil {
		nt.logf("%v", err)
	}
	return err
}

// ErrUnsupported: this computer has no way to show notices.
var ErrUnsupported = fmt.Errorf("este computador não mostra avisos (sem área de trabalho ou sem notify-send)")

// ErrNotRegistered: the Start menu shortcut with the EnvGuard identity is missing.
var ErrNotRegistered = fmt.Errorf("o EnvGuard não está registrado no menu Iniciar do Windows")

// PowerShell finds powershell.exe (from WSL, through the interop).
func PowerShell() string {
	if p, err := exec.LookPath("powershell.exe"); err == nil {
		return p
	}
	if runtime.GOOS == "linux" {
		const p = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "powershell.exe"
}

func (nt *Notifier) showWindows(ctx context.Context, n Notice) error {
	appID, shortcut := nt.AppID, nt.Shortcut
	if appID == "" {
		appID = AppID()
	}
	if shortcut == "" {
		shortcut = Shortcut()
	}
	// PowerShell takes about 1 s; it is not tied to the request, so a quick
	// approval does not cut the notice.
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	_, err := nt.run(pctx, PowerShell(), PowerShellArgs(ToastScript(ToastXML(n), appID, shortcut))...)
	if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 3 {
		return ErrNotRegistered
	}
	if err != nil {
		return fmt.Errorf("PowerShell: %v", err)
	}
	return nil
}

func (nt *Notifier) showLinux(ctx context.Context, n Notice) error {
	help, _ := nt.run(ctx, "notify-send", "--help")
	actions := bytes.Contains(help, []byte("--action"))
	icon := LinuxIcon()
	if icon != "" {
		if _, err := os.Stat(icon); err != nil {
			icon = ""
		}
	}
	out, err := nt.run(ctx, "notify-send", NotifySendArgs(n, icon, actions)...)
	if ctx.Err() != nil {
		return nil // the request ended: the notice is closed, nothing to do
	}
	if err != nil {
		return fmt.Errorf("notify-send: %v", err)
	}
	if actions && n.URL != "" && strings.TrimSpace(string(out)) == "abrir" && nt.Open != nil {
		return OpenIfWaiting(ctx, n.URL, nt.Open)
	}
	return nil
}
