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
func ShellDir(dir string) string { return shellDir(dir, runtime.GOOS) }

func shellDir(dir, goos string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			if safeShell(rel, goos) {
				return "~" + string(filepath.Separator) + rel
			}
		}
	}
	return shellArg(dir, goos)
}

// ShellArg is a word to paste in the terminal, such as a file name with a
// space: as it is when it needs no quotes, else in single quotes.
func ShellArg(s string) string { return shellArg(s, runtime.GOOS) }

func shellArg(dir, goos string) string {
	if safeShell(dir, goos) {
		return dir
	}
	// Single quotes in both shells: nothing inside expands ($, $(...), the
	// backquote, the ! of the bash history), so a folder name never runs as
	// a command when the line is pasted.
	if goos == "windows" {
		// PowerShell also ends a single-quoted string at the typographic
		// quotes; each one is doubled like the plain one.
		return "'" + strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b").Replace(dir) + "'"
	}
	return "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
}

// safeShell is a path that needs no quotes. The \ is a separator only on
// Windows; elsewhere the shell would take it as an escape.
func safeShell(s, goos string) bool {
	for _, r := range s {
		if r == '\\' && goos == "windows" {
			continue
		}
		if !(r == '/' || r == '.' || r == '-' || r == '_' || r == '~' || r == ':' || r == '@' || r == '+' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}
