// Package instance tells the main installation from the test one (doc 06
// §23). The test installation is the same binary installed as envguard-rc
// (envguard-rc.exe on Windows); it keeps its own key, vault, audit, port,
// link, shortcut and window profile, and never touches the main one.
package instance

import (
	"os"
	"path/filepath"
	"strings"
)

// TestName is the command (and folder) name of the test installation.
const TestName = "envguard-rc"

// WindowTestName is the window executable of the test installation on
// Windows (doc 06 §27.6): envguardw-rc.exe, next to envguard-rc.exe.
const WindowTestName = "envguardw-rc"

// ShortName and ShortTestName are the short commands the installer makes when
// the name is free (doc 06 §42): eg, and eg-rc for the test installation.
const (
	ShortName     = "eg"
	ShortTestName = "eg-rc"
)

var test = detect()

func detect() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return isTestExe(exe)
}

func isTestExe(exe string) bool {
	base := strings.ToLower(filepath.Base(exe))
	if i := strings.LastIndex(base, `\`); i >= 0 { // a Windows path read elsewhere
		base = base[i+1:]
	}
	base = strings.TrimSuffix(base, ".exe")
	return base == TestName || base == WindowTestName || base == ShortTestName
}

// Test reports whether this is the test installation.
func Test() bool { return test }

// SetForTest switches the installation for a test and returns the undo.
func SetForTest(v bool) (restore func()) {
	old := test
	test = v
	return func() { test = old }
}

// Folder is the folder name for this installation's files: main (the name the
// main installation has always used, "envguard" or "EnvGuard") or TestName.
func Folder(main string) string {
	if test {
		return TestName
	}
	return main
}

// Command is the command name: envguard or envguard-rc.
func Command() string { return Folder("envguard") }

// WindowCommand is the window executable on Windows, without ".exe"
// (doc 06 §27.6): envguardw or envguardw-rc.
func WindowCommand() string {
	if test {
		return WindowTestName
	}
	return "envguardw"
}

// Executables returns, for exe (either of the two), the terminal executable
// and the window executable next to it on Windows (doc 06 §27.6):
// envguard.exe and envguardw.exe, or envguard-rc.exe and envguardw-rc.exe.
// The window one may not exist; ok is false when exe has another name (a
// build of its own), and then cli is exe. It accepts Windows paths read from
// elsewhere (WSL) too.
func Executables(exe string) (cli, window string, ok bool) {
	i := strings.LastIndexAny(exe, `/\`)
	dir, base := exe[:i+1], exe[i+1:]
	name := strings.TrimSuffix(base, filepath.Ext(base))
	ext := base[len(name):]
	switch strings.ToLower(name) {
	case "envguard", "envguardw", ShortName:
		return dir + "envguard" + ext, dir + "envguardw" + ext, true
	case TestName, WindowTestName, ShortTestName:
		return dir + TestName + ext, dir + WindowTestName + ext, true
	}
	return exe, "", false
}

// Display is the name shown to people: shortcut, notices, window title.
func Display() string {
	if test {
		return "EnvGuard RC"
	}
	return "EnvGuard"
}

// Scheme is the link scheme of the approval notices (envguard: or envguard-rc:).
func Scheme() string { return Command() }

// AppID is the Windows AppUserModelID of the shortcut and the notices.
func AppID() string {
	if test {
		return "EnvGuard.RC"
	}
	return "EnvGuard"
}

// Ports of the home page on Windows and in WSL (doc 06 §20, §23).
func Ports() (windows, wsl int) {
	if test {
		return 47615, 47616
	}
	return 47613, 47614
}

// Shortcut is the short command next to cli, an executable of this
// installation: eg or eg-rc, with the same extension. "" when cli has a name
// of its own.
func Shortcut(cli string) string {
	c, _, ok := Executables(cli)
	if !ok {
		return ""
	}
	i := strings.LastIndexAny(c, `/\`)
	base := c[i+1:]
	name := strings.TrimSuffix(base, filepath.Ext(base))
	short := ShortName
	if strings.EqualFold(name, TestName) {
		short = ShortTestName
	}
	return c[:i+1] + short + base[len(name):]
}
