package sshkeys

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Changes of authorized_keys on the server (§41.2.1, R48). The remote
// command is always "sh"; the script goes by its input, fixed, with nothing
// but validated base64 in it. The name of the key never goes.

const scriptLimit = 30 * time.Second

// has_key: a line that is not a comment with the key as one of its fields.
const scriptHead = `main() {
umask 077
cd "$HOME" || return 11
command -v awk >/dev/null 2>&1 || return 12
f=.ssh/authorized_keys
has() { awk -v b="$1" '/^[ \t]*#/ {next} {for (i=1;i<=NF;i++) if ($i==b) {n=1; exit}} END {exit !n}' "$2"; }
`

const installBody = `mkdir -p .ssh || return 13
[ -e "$f" ] || : >"$f" || return 13
if has "$new" "$f"; then echo EG-JA; return 0; fi
if [ -s "$f" ] && [ -n "$(tail -c 1 "$f")" ]; then echo >>"$f" || return 13; fi
printf '%s %s %s\n' "$type" "$new" "$mark" >>"$f" || return 13
command -v restorecon >/dev/null 2>&1 && restorecon -F .ssh "$f" >/dev/null 2>&1
has "$new" "$f" || return 13
echo EG-OK
}
main </dev/null
`

// The new key must be in the file before and after; the copy replaces the
// file only when complete, keeping its owner and permissions.
const removeBody = `[ -f "$f" ] || return 14
has "$new" "$f" || return 15
if ! has "$old" "$f"; then echo EG-JA; return 0; fi
t=".ssh/authorized_keys.envguard.$$"
cp -p "$f" "$t" || return 13
awk -v b="$old" '/^[ \t]*#/ {print; next} {for (i=1;i<=NF;i++) if ($i==b) next; print}' "$f" >"$t" || { rm -f "$t"; return 13; }
if ! has "$new" "$t" || has "$old" "$t"; then rm -f "$t"; return 13; fi
if [ -L "$f" ]; then cat "$t" >"$f"; r=$?; rm -f "$t"; [ $r -eq 0 ] || return 13
else mv -f "$t" "$f" || { rm -f "$t"; return 13; }; fi
echo EG-OK
}
main </dev/null
`

// blob is the base64 of a validated public key.
func blob(k ssh.PublicKey) string { return strings.Fields(PublicLine(k))[1] }

// Mark is the comment of the key id in the line of the server: it tells the
// keys of EnvGuard apart without their names (R48).
func Mark(id string) string {
	if !ValidID(id) {
		return "envguard"
	}
	return "envguard-" + id[:8]
}

// InstallKey adds the public key of the key id to the account, without
// repeating it and without touching the other lines. already: it was there.
func InstallKey(ctx context.Context, c *ssh.Client, id string, key ssh.PublicKey) (already bool, err error) {
	return runScript(ctx, c, fmt.Sprintf("type='%s'\nnew='%s'\nmark='%s'\n", key.Type(), blob(key), Mark(id))+scriptHead+installBody)
}

// RemoveKey takes the old key off the account: only its lines. The login
// that runs it is the new key's.
func RemoveKey(ctx context.Context, c *ssh.Client, old, current ssh.PublicKey) (already bool, err error) {
	if bytes.Equal(old.Marshal(), current.Marshal()) {
		return false, errors.New("a chave a tirar é a mesma que está em uso")
	}
	return runScript(ctx, c, fmt.Sprintf("old='%s'\nnew='%s'\n", blob(old), blob(current))+scriptHead+removeBody)
}

func runScript(ctx context.Context, c *ssh.Client, script string) (already bool, err error) {
	unsupported := errors.New("este servidor não aceitou a mudança pelo EnvGuard; copie a chave pública e inclua no servidor à mão")
	s, err := c.NewSession()
	if err != nil {
		return false, unsupported
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(ctx, scriptLimit)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	var out bytes.Buffer
	s.Stdin = strings.NewReader(script)
	s.Stdout = &limited{b: &out, n: 4096}
	err = s.Run("sh")
	text := out.String()
	switch {
	case err == nil && strings.Contains(text, "EG-JA"):
		return true, nil
	case err == nil && strings.Contains(text, "EG-OK"):
		return false, nil
	}
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitStatus() {
		case 13:
			return false, errors.New("não foi possível gravar o arquivo de chaves no servidor; nada foi removido")
		case 14, 15:
			return false, errors.New("a chave nova não está no arquivo de chaves do servidor; nada foi removido")
		}
	}
	return false, unsupported
}

// limited keeps the first n bytes; a server cannot fill the memory.
type limited struct {
	b *bytes.Buffer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.n - l.b.Len(); room > 0 {
		l.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
