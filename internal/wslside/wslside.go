// Package wslside reaches the WSL of this computer from Windows (doc 06 §44),
// always by wsl.exe: the other direction, the interop, hung in the tests.
package wslside

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/americofreitasjr/envguard/internal/winmode"
)

// Runner runs wsl.exe with args and stdin, and returns its output. What is
// sent goes only by stdin: arguments are seen by any program of the computer.
type Runner func(ctx context.Context, stdin []byte, args ...string) ([]byte, error)

// Run is the Runner of this Windows.
func Run(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "wsl.exe")
	if _, err := os.Stat(exe); err != nil {
		return nil, errors.New("o WSL não está instalado")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	winmode.HideConsole(cmd)
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = bytes.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		err = errors.New("o WSL não respondeu a tempo")
	}
	return out.Bytes(), err
}

// distroRE keeps out names that could be read as options.
var distroRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._ -]{0,63}$`)

// List names the distributions, the default first, without those that Docker,
// Rancher and Podman create for themselves. It does not start the WSL.
func List(ctx context.Context, run Runner) ([]string, error) {
	out, err := run(ctx, nil, "--list", "--quiet")
	if err != nil {
		return nil, err
	}
	var list []string
	for _, l := range strings.Split(decode(out), "\n") {
		l = strings.TrimSpace(l)
		low := strings.ToLower(l)
		if !distroRE.MatchString(l) || strings.HasPrefix(low, "docker-desktop") || strings.HasPrefix(low, "rancher-desktop") || strings.HasPrefix(low, "podman-") {
			continue
		}
		list = append(list, l)
	}
	return list, nil
}

// decode reads the output of wsl.exe itself, UTF-16 without a mark (or UTF-8,
// with WSL_UTF8=1).
func decode(b []byte) string {
	if bytes.IndexByte(b, 0) < 0 {
		return strings.TrimPrefix(string(b), "\ufeff")
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return strings.TrimPrefix(string(utf16.Decode(u)), "\ufeff")
}

// Mark starts the lines of the answers: the person's profile may print others.
const Mark = "ENVGUARD "

// Answers are the lines of out that start with Mark, without it.
func Answers(out []byte) []string {
	var list []string
	for _, l := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(strings.TrimRight(l, "\r"), Mark); ok {
			list = append(list, s)
		}
	}
	return list
}

// Script runs a shell script in the distribution, sent by stdin. It carries
// nothing that a program of the WSL could not know.
func Script(ctx context.Context, run Runner, distro, script string) ([]byte, error) {
	return run(ctx, []byte(script), "-d", distro, "--exec", "sh", "-ls")
}

// Call runs the installed EnvGuard with the internal command and data in its
// standard input. command is EnvGuard's own name, never from outside.
func Call(ctx context.Context, run Runner, distro, command, internal string, data []byte) ([]byte, error) {
	return run(ctx, data, "-d", distro, "--exec", "sh", "-lc", "exec ~/.local/bin/"+command+" "+internal)
}

// Quote quotes s for the shell.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// CheckScript says which version of command is there and whether the git of
// the WSL reaches remote.
func CheckScript(command, remote string) string {
	return fmt.Sprintf(`v=$(~/.local/bin/%[1]s version 2>/dev/null | head -n 1) || v=
echo "%[2]sversao=${v##* }"
command -v curl >/dev/null 2>&1 || echo "%[2]scurl=falta"
if ! command -v git >/dev/null 2>&1; then echo "%[2]sgit=falta"
elif GIT_TERMINAL_PROMPT=0 GIT_ASKPASS= SSH_ASKPASS= GIT_SSH_COMMAND='ssh -o BatchMode=yes' timeout 30 git ls-remote -- %[3]s </dev/null >/dev/null 2>&1; then echo "%[2]sgit=ok"
else echo "%[2]sgit=erro"; fi
`, command, Mark, Quote(remote))
}

// InstallScript installs version (a tag) with the installer of that release.
func InstallScript(installer, version string) string {
	return fmt.Sprintf(`s=$(curl -fsSL https://github.com/americofreitasjr/envguard/releases/download/%[2]s/%[1]s) &&
printf '%%s\n' "$s" | ENVGUARD_VERSION=%[2]s sh >/dev/null 2>&1 && echo "%[3]sinstalado"
`, installer, version, Mark)
}
