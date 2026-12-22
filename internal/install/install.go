// Package install says which installation of EnvGuard this is (doc 06 §20):
// the Windows and the WSL of the same computer are two installations, each
// with its own key, its own home and its own port.
package install

import (
	"github.com/americofreitasjr/envguard/internal/instance"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Home ports (doc 06 §20.5): one per installation, so that with the WSL's
// mirrored network one side never opens the home of the other.
const (
	PortWindows = 47613
	PortWSL     = 47614
)

// Info describes one installation. It holds nothing secret.
type Info struct {
	// ID is "windows", "wsl:<distro>", "linux" or "darwin": what the home
	// answers to "open the page again".
	ID string
	// Side is the user-facing name of the side: "Windows", "WSL (Ubuntu)",
	// "Linux", "Mac".
	Side string
	// Host is the computer name, from the system.
	Host string
	// WSL reports a Linux inside the WSL.
	WSL bool
}

// Name is "DEV-2024 · WSL (Ubuntu)".
func (i Info) Name() string {
	if i.Host == "" {
		return i.Side
	}
	return i.Host + " · " + i.Side
}

// HomePort is the fixed port of this installation's home.
func (i Info) HomePort() int {
	win, wsl := instance.Ports() // the test installation has its own (doc 06 §23)
	if i.WSL {
		return wsl
	}
	return win
}

// AltHomePort is the reserve port of this installation's home, for a
// computer that does not let the home use HomePort (instance.PickPort).
func (i Info) AltHomePort() int {
	win, wsl := instance.AltPorts()
	if i.WSL {
		return wsl
	}
	return win
}

// Current describes this installation.
func Current() Info {
	host, _ := os.Hostname()
	return detect(runtime.GOOS, os.Getenv, os.ReadFile, host)
}

func detect(goos string, getenv func(string) string, readFile func(string) ([]byte, error), host string) Info {
	switch goos {
	case "windows":
		return Info{ID: "windows", Side: "Windows", Host: host}
	case "darwin":
		return Info{ID: "darwin", Side: "Mac", Host: host}
	case "linux":
		distro := getenv("WSL_DISTRO_NAME")
		wsl := distro != ""
		if !wsl {
			if b, err := readFile("/proc/version"); err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft") {
				wsl = true
			}
		}
		if wsl {
			// On WSL, os.Hostname is the Windows computer name by default.
			side := "WSL"
			if distro != "" {
				side = "WSL (" + distro + ")"
			}
			return Info{ID: "wsl:" + distro, Side: side, Host: host, WSL: true}
		}
		return Info{ID: "linux", Side: "Linux", Host: host}
	}
	return Info{ID: goos, Side: goos, Host: host}
}

// WindowsExeGlob is where the Windows installer puts envguard.exe, seen from
// the WSL through /mnt/c (doc 06 §20.2); for the test installation,
// envguard-rc.exe (doc 06 §23).
func WindowsExeGlob() string {
	c := instance.Command()
	return "/mnt/c/Users/*/AppData/Local/Programs/" + c + "/" + c + ".exe"
}

// OtherSide reports, cheaply, whether the other side of this computer also
// has EnvGuard installed. Only the WSL side can tell without waking the
// other: it looks for envguard.exe under /mnt/c. On Windows, finding the
// WSL's installation would start the WSL, so it reports false (doc 06 §20.4).
func (i Info) OtherSide() bool {
	if !i.WSL {
		return false
	}
	return WindowsExe() != ""
}

// WindowsExe is the path, seen from the WSL, of the Windows envguard.exe of
// this computer, or "" when there is none. Only names are checked.
func WindowsExe() string { return firstFile(WindowsExeGlob()) }

// firstFile is the first regular file that matches glob, or "".
func firstFile(glob string) string {
	matches, _ := filepath.Glob(glob)
	for _, m := range matches {
		if fi, err := os.Stat(m); err == nil && fi.Mode().IsRegular() {
			return m
		}
	}
	return ""
}
