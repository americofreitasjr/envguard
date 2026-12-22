package notify

import (
	"bytes"
	"context"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/winmode"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// LinkTypeCS writes the AppUserModelID on an existing shortcut, through the
// shortcut's IPropertyStore (PKEY_AppUserModel_ID). The same text is in the
// §19 block of scripts/install.ps1; a test keeps both equal.
const LinkTypeCS = `using System;
using System.Runtime.InteropServices;
using System.Runtime.InteropServices.ComTypes;
[ComImport, Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IPropertyStore {
  void GetCount(out uint c); void GetAt(uint i, out PropertyKey k);
  void GetValue(ref PropertyKey k, out PropVariant v); void SetValue(ref PropertyKey k, ref PropVariant v); void Commit();
}
[StructLayout(LayoutKind.Sequential, Pack = 4)] public struct PropertyKey { public Guid fmtid; public uint pid; }
[StructLayout(LayoutKind.Explicit)] public struct PropVariant { [FieldOffset(0)] public ushort vt; [FieldOffset(8)] public IntPtr p; }
[ComImport, Guid("00021401-0000-0000-C000-000000000046")] class CShellLink {}
public static class EnvGuardLnk {
  public static void SetAppId(string lnk, string id) {
    var l = new CShellLink();
    ((IPersistFile)l).Load(lnk, 2);
    var k = new PropertyKey { fmtid = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"), pid = 5 };
    var v = new PropVariant { vt = 31, p = Marshal.StringToCoTaskMemUni(id) };
    try { var ps = (IPropertyStore)l; ps.SetValue(ref k, ref v); ps.Commit(); ((IPersistFile)l).Save(lnk, true); }
    finally { Marshal.FreeCoTaskMem(v.p); }
  }
}`

// Registration is what "Ligar avisos do Windows" writes on the Windows side
// (§19.4): the Start menu shortcut with the EnvGuard identity and icon, and
// the envguard: link. Paths are Windows paths.
type Registration struct {
	AppID    string // AppUserModelID; empty = AppID()
	Shortcut string // shortcut name without .lnk; empty = Shortcut()
	Scheme   string // link scheme; empty = Scheme()
	Icon     string // .ico; the .png with the same name is the logo in the body
	// Target and Args of the shortcut (opens the home).
	Target, Args string
	// Command run by the link; %1 is the address.
	Command string
}

func (r Registration) names() (appID, shortcut, scheme string) {
	appID, shortcut, scheme = r.AppID, r.Shortcut, r.Scheme
	if appID == "" {
		appID = AppID()
	}
	if shortcut == "" {
		shortcut = Shortcut()
	}
	if scheme == "" {
		scheme = Scheme()
	}
	return
}

// AssocChangedPS tells Windows that a link type was registered
// (SHChangeNotify with SHCNE_ASSOCCHANGED). Without it, the Explorer, the
// notices and Win+R may keep the old list of links and answer "Obter um
// aplicativo para abrir este link" until the next sign-in.
const AssocChangedPS = `if (-not ('EnvGuardAssoc' -as [type])) {
  Add-Type -TypeDefinition 'public static class EnvGuardAssoc { [System.Runtime.InteropServices.DllImport("shell32.dll")] public static extern void SHChangeNotify(int e, uint f, System.IntPtr a, System.IntPtr b); }'
}
[EnvGuardAssoc]::SHChangeNotify(0x08000000, 0, [IntPtr]::Zero, [IntPtr]::Zero)
`

// Script is the PowerShell that writes the registration, without administrator.
func (r Registration) Script() string {
	appID, shortcut, scheme := r.names()
	return `$ErrorActionPreference = 'Stop'
$lnk = Join-Path ([Environment]::GetFolderPath('Programs')) ` + psQuote(shortcut+".lnk") + `
$ico = ` + psQuote(r.Icon) + `
$l = (New-Object -ComObject WScript.Shell).CreateShortcut($lnk)
$l.TargetPath = ` + psQuote(r.Target) + `
$l.Arguments = ` + psQuote(r.Args) + `
$l.WorkingDirectory = $env:USERPROFILE
$l.WindowStyle = 1
$l.IconLocation = $ico + ',0'
$l.Description = 'Home do EnvGuard no navegador'
$l.Save()
# The desktop shortcut that install.ps1 may have made follows the Start menu one.
$desk = Join-Path ([Environment]::GetFolderPath('Desktop')) ` + psQuote(shortcut+".lnk") + `
if (Test-Path -LiteralPath $desk) {
  $d = (New-Object -ComObject WScript.Shell).CreateShortcut($desk)
  $d.TargetPath = $l.TargetPath
  $d.Arguments = $l.Arguments
  $d.WorkingDirectory = $l.WorkingDirectory
  $d.IconLocation = $l.IconLocation
  $d.Save()
}
Add-Type -TypeDefinition @"
` + LinkTypeCS + `
"@
[EnvGuardLnk]::SetAppId($lnk, ` + psQuote(appID) + `)
$k = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Software\Classes\` + scheme + `')
$k.SetValue('', 'URL:EnvGuard')
$k.SetValue('URL Protocol', '')
$k.CreateSubKey('DefaultIcon').SetValue('', $ico + ',0')
$k.CreateSubKey('shell\open\command').SetValue('', ` + psQuote(r.Command) + `)
$k.Close()
` + AssocChangedPS
}

// UnregisterScript removes the shortcut and the link written by Script or by
// install.ps1 (Desinstalar, §19.4).
func UnregisterScript(shortcut, scheme string) string {
	if shortcut == "" {
		shortcut = Shortcut()
	}
	if scheme == "" {
		scheme = Scheme()
	}
	return `$ErrorActionPreference = 'SilentlyContinue'
Remove-Item -LiteralPath (Join-Path ([Environment]::GetFolderPath('Programs')) ` + psQuote(shortcut+".lnk") + `) -Force
[Microsoft.Win32.Registry]::CurrentUser.DeleteSubKeyTree('Software\Classes\` + scheme + `', $false)
` + AssocChangedPS
}

// RunPowerShell runs script and returns its error, with the first line it
// printed on error.
func RunPowerShell(ctx context.Context, script string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, PowerShell(), PowerShellArgs(script)...)
	winmode.HideConsole(cmd)
	cmd.Dir = windowsCwd()
	out, err := cmd.CombinedOutput()
	if err != nil {
		line := strings.TrimSpace(string(out))
		if i := strings.IndexByte(line, '\n'); i > 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line != "" {
			return fmt.Errorf("%v: %s", err, line)
		}
		return err
	}
	return nil
}

// windowsCwd avoids the "UNC paths are not supported" warning of Windows
// programs started from a WSL folder.
func windowsCwd() string {
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/mnt/c"); err == nil {
			return "/mnt/c"
		}
	}
	return ""
}

// WindowsFolders are the user's Windows folders, as paths of this system
// (on WSL, /mnt/c/...) and as Windows paths.
type WindowsFolders struct {
	LocalAppData, AppData       string // paths here
	WinLocalAppData, WinAppData string // C:\Users\...
}

// StartMenuShortcut is the EnvGuard shortcut, as a path here.
func (f WindowsFolders) StartMenuShortcut() string {
	if f.AppData == "" {
		return ""
	}
	return filepath.Join(f.AppData, "Microsoft", "Windows", "Start Menu", "Programs", Shortcut()+".lnk")
}

// InstalledExe is envguard.exe where install.ps1 puts it by default.
func (f WindowsFolders) InstalledExe() string {
	if f.LocalAppData == "" {
		return ""
	}
	return filepath.Join(f.LocalAppData, "Programs", instance.Command(), instance.Command()+".exe")
}

// WSLIconDir is where "Ligar avisos do Windows" writes the icons.
func (f WindowsFolders) WSLIconDir() (here, win string) {
	if f.LocalAppData == "" {
		return "", ""
	}
	return filepath.Join(f.LocalAppData, instance.Folder("EnvGuard")), f.WinLocalAppData + `\` + instance.Folder("EnvGuard")
}

// FindWindowsFolders finds the user's Windows folders: from the environment on Windows,
// through cmd.exe and wslpath on WSL.
func FindWindowsFolders() (WindowsFolders, error) {
	var f WindowsFolders
	switch {
	case runtime.GOOS == "windows":
		f.LocalAppData, f.AppData = os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")
		f.WinLocalAppData, f.WinAppData = f.LocalAppData, f.AppData
	case IsWSL():
		var err error
		if f.WinLocalAppData, err = winEnv("LOCALAPPDATA"); err != nil {
			return f, err
		}
		if f.WinAppData, err = winEnv("APPDATA"); err != nil {
			return f, err
		}
		if f.LocalAppData, err = wslpath(f.WinLocalAppData); err != nil {
			return f, err
		}
		if f.AppData, err = wslpath(f.WinAppData); err != nil {
			return f, err
		}
	default:
		return f, ErrUnsupported
	}
	if f.LocalAppData == "" || f.AppData == "" {
		return f, fmt.Errorf("pastas do Windows não encontradas")
	}
	return f, nil
}

func winEnv(name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd.exe", "/c", "echo %"+name+"%")
	cmd.Dir = windowsCwd()
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cmd.exe: %v", err)
	}
	v := strings.TrimSpace(string(out))
	if v == "" || strings.Contains(v, "%") {
		return "", fmt.Errorf("%s não definido no Windows", name)
	}
	return v, nil
}

func wslpath(win string) (string, error) {
	out, err := exec.Command("wslpath", "-u", win).Output()
	if err != nil {
		return "", fmt.Errorf("wslpath: %v", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// WSLState is the Windows side as seen from WSL, for the Avisos section.
type WSLState struct {
	// WindowsInstalled: envguard.exe is installed on Windows; its
	// registration serves WSL too, and "Ligar avisos do Windows" is hidden.
	WindowsInstalled bool
	// Registered: the shortcut exists (from install.ps1 or from WSL).
	Registered bool
	// FromWSL: the registration was made by "Ligar avisos do Windows".
	FromWSL bool
	// NoWSLG: this WSL is the older one, without wslg.exe (doc 06 §30.12):
	// its shortcut opens the home with a terminal window. Not set by
	// StateOf; the caller asks FindWSLG.
	NoWSLG bool
}

// StateOf reads the Windows side from f.
func StateOf(f WindowsFolders) WSLState {
	var s WSLState
	s.Registered = exists(f.StartMenuShortcut())
	dir, _ := f.WSLIconDir()
	s.FromWSL = s.Registered && dir != "" && exists(filepath.Join(dir, "envguard.ico"))
	s.WindowsInstalled = exists(f.InstalledExe()) || (s.Registered && !s.FromWSL)
	return s
}

func exists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// RegisterFromWSL is "Ligar avisos do Windows" (§19.4, only WSL without the
// Windows installation): it writes the icons in %LOCALAPPDATA%\EnvGuard, the
// Start menu shortcut (it opens the home through wslg.exe, or wsl.exe in an
// older WSL) and the envguard: link, which calls this WSL's envguard to open
// an approval page.
func RegisterFromWSL(ctx context.Context, f WindowsFolders, distro, exe string) error {
	if distro == "" || exe == "" {
		return fmt.Errorf("distribuição do WSL ou executável não encontrados")
	}
	dir, winDir := f.WSLIconDir()
	if dir == "" {
		return fmt.Errorf("pastas do Windows não encontradas")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "envguard.ico"), IconICO(), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "envguard.png"), IconPNG(), 0o644); err != nil {
		return err
	}
	return RunPowerShell(ctx, WSLRegistration(winDir, distro, exe, FindWSLG()).Script())
}

// WindowsRegistration is the registration of the Windows installation at exe
// (envguard.exe or envguardw.exe), the same that install.ps1 writes: when
// envguardw.exe is next to envguard.exe, the shortcut and the envguard: link
// call it directly, with no terminal (doc 06 §27.6); otherwise the shortcut
// opens the home through cmd.exe, as before. The icon is envguard.ico in the
// same folder. It does not look at runtime.GOOS: the paths are Windows paths.
func WindowsRegistration(exe string) Registration {
	cli, win, ok := instance.Executables(exe)
	if !ok {
		cli, win = exe, ""
	}
	dir := cli[:strings.LastIndexAny(cli, `/\`)+1]
	r := Registration{Icon: dir + "envguard.ico"}
	if win != "" && exists(win) {
		r.Target, r.Args = win, "app"
		r.Command = `"` + win + `" __abrir "%1"`
		return r
	}
	r.Target = `C:\Windows\System32\cmd.exe`
	r.Args = `/c title ` + instance.Display() + ` - feche para encerrar & "` + cli + `" app || pause`
	r.Command = `"` + cli + `" __abrir "%1"`
	return r
}

// ShortcutUsesTerminal says whether the shortcut at path opens the home
// through cmd.exe (a terminal window): a shortcut made before envguardw.exe
// (doc 06 §27.6) or wslg.exe (§27.12). It reads the .lnk, where the target
// and the arguments are kept as text, and runs nothing.
func ShortcutUsesTerminal(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() > 1<<20 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	low := bytes.ToLower(b)
	if bytes.Contains(low, []byte("cmd.exe")) {
		return true
	}
	u := make([]byte, 0, 14)
	for _, c := range []byte("cmd.exe") {
		u = append(u, c, 0)
	}
	return bytes.Contains(low, u)
}

// ShortcutRunsHome says whether the shortcut at path runs the command
// `home`, which left with the home (doc 06 §39.1): a shortcut made by an
// older version, to be rewritten with `app`. Like ShortcutUsesTerminal, it
// reads the .lnk and runs nothing; "home" inside a path (/home/ana) does not
// count.
func ShortcutRunsHome(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() > 1<<20 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return runsHome(bytes.ToLower(b), 1) || runsHome(bytes.ToLower(b), 2)
}

// runsHome looks for the word home in b, written with width bytes per
// character (1 for text, 2 for the UTF-16 of the .lnk), not next to a slash.
func runsHome(b []byte, width int) bool {
	word := make([]byte, 0, 4*width)
	for _, c := range []byte("home") {
		word = append(word, c)
		if width == 2 {
			word = append(word, 0)
		}
	}
	isPathChar := func(i int) bool {
		if i < 0 || i+width > len(b) {
			return false
		}
		c := b[i]
		if width == 2 && b[i+1] != 0 {
			return false
		}
		return c == '/' || c == '\\' || (c >= 'a' && c <= 'z') || c == '.' || c == '-' || c == '_'
	}
	for i := 0; ; {
		j := bytes.Index(b[i:], word)
		if j < 0 {
			return false
		}
		at := i + j
		if !isPathChar(at-width) && !isPathChar(at+len(word)) {
			return true
		}
		i = at + width
	}
}

// WSLGWindowsPath is where the WSL from the Microsoft Store installs
// wslg.exe: wsl.exe built as a Windows program, which runs a command with no
// console window.
const WSLGWindowsPath = `C:\Program Files\WSL\wslg.exe`

// FindWSLG returns WSLGWindowsPath when wslg.exe is there, seen from this
// WSL; "" otherwise (an older WSL, built into Windows).
func FindWSLG() string {
	here, err := wslpath(WSLGWindowsPath)
	if err != nil || !exists(here) {
		return ""
	}
	return WSLGWindowsPath
}

// WSLRegistration is the registration that points to this WSL. With wslg
// (the path of wslg.exe), the shortcut and the link run envguard with no
// terminal window (doc 06 §27.12): the shortcut runs `home --janela`, the
// home in the foreground of that hidden session, writing to home.log, and
// closing with the window. Without wslg (older WSL), the shortcut goes
// through cmd.exe and wsl.exe, and a terminal window stays open with the home.
func WSLRegistration(winIconDir, distro, exe, wslg string) Registration {
	if wslg != "" {
		run := `"` + wslg + `" -d ` + winArg(distro) + ` -e ` + winArg(exe)
		return Registration{
			Icon:    winIconDir + `\envguard.ico`,
			Target:  wslg,
			Args:    `-d ` + winArg(distro) + ` -e ` + winArg(exe) + ` app --janela`,
			Command: run + ` __abrir "%1"`,
		}
	}
	wsl := `C:\Windows\System32\wsl.exe`
	cmdExe := `C:\Windows\System32\cmd.exe`
	return Registration{
		Icon:    winIconDir + `\envguard.ico`,
		Target:  cmdExe,
		Args:    `/c title EnvGuard - feche para encerrar & ` + wsl + ` -d ` + winArg(distro) + ` -e ` + winArg(exe) + ` app || pause`,
		Command: `"` + wsl + `" -d ` + winArg(distro) + ` -e ` + winArg(exe) + ` __abrir "%1"`,
	}
}

// UnregisterFromWSL removes what RegisterFromWSL wrote; nothing if the
// registration belongs to the Windows installation.
func UnregisterFromWSL(ctx context.Context, f WindowsFolders) error {
	if !StateOf(f).FromWSL {
		return nil
	}
	if err := RunPowerShell(ctx, UnregisterScript("", "")); err != nil {
		return err
	}
	dir, _ := f.WSLIconDir()
	return os.RemoveAll(dir)
}

func winArg(s string) string {
	if strings.ContainsAny(s, " \t&|<>^") {
		return `"` + s + `"`
	}
	return s
}

// WindowsUserProfile is the folder of the current Windows user (%USERPROFILE%)
// as seen from WSL, through cmd.exe and wslpath, like install.sh finds
// %LOCALAPPDATA% (doc 06 §31.5): never another user's folder.
func WindowsUserProfile() (string, error) {
	if !IsWSL() {
		return "", ErrUnsupported
	}
	win, err := winEnv("USERPROFILE")
	if err != nil {
		return "", err
	}
	return wslpath(win)
}
