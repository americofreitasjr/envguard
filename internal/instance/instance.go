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
	return base == TestName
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
