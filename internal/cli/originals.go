package cli

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/notify"
)

// Apagar o original depois do envio (doc 06 §31.5): where the home looks
// for the original of a sent file, and the audit of its removal.

// downloadDirs are ~/Downloads and, in the WSL, the Downloads of the current
// Windows user only (from %USERPROFILE%): never a glob of /mnt/c/Users.
func downloadDirs(home string, wsl bool, profile func() (string, error)) []string {
	var out []string
	if home != "" {
		out = append(out, filepath.Join(home, "Downloads"))
	}
	if wsl && profile != nil {
		if p, err := profile(); err == nil && filepath.IsAbs(p) {
			out = append(out, filepath.Join(p, "Downloads"))
		}
	}
	return out
}

// homeDownloads is the home's Downloads callback. The Windows profile is
// asked once per home (cmd.exe is slow); tests (HomePort -1) never look at
// the Windows side.
func (a *App) homeDownloads() func() []string {
	var once sync.Once
	var dirs []string
	return func() []string {
		once.Do(func() {
			home, _ := os.UserHomeDir()
			dirs = downloadDirs(home, a.HomePort >= 0 && notify.IsWSL(), notify.WindowsUserProfile)
		})
		return dirs
	}
}

// originalRemoved records the removal of a sent file's original: only its
// path (doc 04 §3).
func (a *App) originalRemoved(path string) error {
	return audit.Open(a.auditPath()).Append("original_removed", "", map[string]any{"file": path})
}
