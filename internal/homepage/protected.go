package homepage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ProtectedBox is the result of Proteger (doc 06 §30.7): a short box with
// "<projeto> protegido", the command to copy (folder and the file's real tag)
// and the notes, one per line. It travels as the action's message (the
// notice after the redirect, or Later), marked so that the page shows the
// box instead of a paragraph.
type ProtectedBox struct {
	Name    string
	Command string
	Notes   []string
}

const protectedMark = "\x1eenvguard-protegido\n"

// String encodes the box as an action's message.
func (b ProtectedBox) String() string {
	lines := append([]string{b.Name, b.Command}, b.Notes...)
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(l, "\n", " ")
	}
	return protectedMark + strings.Join(lines, "\n")
}

// Text is the box as a paragraph, for a page without the box.
func (b ProtectedBox) Text() string {
	parts := []string{b.Name + " protegido. Para usar: " + b.Command + "."}
	return strings.Join(append(parts, b.Notes...), " ")
}

// parseProtected reads a message made by ProtectedBox.String.
func parseProtected(msg string) (ProtectedBox, bool) {
	rest, ok := strings.CutPrefix(msg, protectedMark)
	if !ok {
		return ProtectedBox{}, false
	}
	lines := strings.Split(rest, "\n")
	if len(lines) < 2 {
		return ProtectedBox{}, false
	}
	return ProtectedBox{Name: lines[0], Command: lines[1], Notes: lines[2:]}, true
}

// ShellDir is dir to paste after cd: ~ for the personal folder, and quoted
// when it has spaces or other characters the shell would split.
func ShellDir(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			if safeShell(rel) {
				return "~" + string(filepath.Separator) + rel
			}
		}
	}
	if safeShell(dir) {
		return dir
	}
	if runtime.GOOS == "windows" {
		return `"` + dir + `"` // PowerShell: \ is the separator, not an escape
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(dir) + `"`
}

func safeShell(s string) bool {
	for _, r := range s {
		if !(r == '/' || r == '.' || r == '-' || r == '_' || r == '~' || r == ':' || r == '\\' || r == '@' || r == '+' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}
