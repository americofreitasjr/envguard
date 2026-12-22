package sshkeys

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ErrOldSSH is an ssh that does not tell the agent which server it is
// (session-bind, OpenSSH 8.9).
var ErrOldSSH = errors.New("o EnvGuard precisa do OpenSSH 8.9 ou mais novo; atualize o ssh deste computador e tente de novo")

var versionRE = regexp.MustCompile(`OpenSSH_(?:for_Windows_)?(\d+)\.(\d+)`)

// FindSSH is the system's ssh, new enough. The system's own folder comes
// first: a program called ssh earlier on the PATH is not used.
func FindSSH(ctx context.Context) (string, error) {
	p := "/usr/bin/ssh"
	if runtime.GOOS == "windows" {
		p = filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe")
	}
	if info, err := os.Stat(p); err != nil || info.IsDir() {
		if p, err = exec.LookPath("ssh"); err != nil {
			return "", errors.New("o programa ssh não foi encontrado neste computador; instale o cliente OpenSSH")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, p, "-V").CombinedOutput()
	if err != nil {
		return "", errors.New("não foi possível saber a versão do ssh deste computador")
	}
	return p, checkVersion(string(out))
}

func checkVersion(text string) error {
	m := versionRE.FindStringSubmatch(text)
	if m == nil {
		return ErrOldSSH
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 8 || major == 8 && minor < 9 {
		return ErrOldSSH
	}
	return nil
}

// CommandLine is what the server runs: ssh joins the words with spaces, and
// the approval shows exactly this.
func CommandLine(argv []string) string { return strings.Join(argv, " ") }

// Session is one approved connection by the system's ssh.
type Session struct {
	SSH     string // FindSSH
	ID      string // the server's id, for the known_hosts name
	Target  Target
	Command []string // nil: an open session
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Env     []string
	// Started runs once the ssh is up; an error stops it (the audit).
	Started func(pid int) error
}

// sshArgs isolates the ssh (§41.4): no config file, only this agent, only the
// saved server, nothing forwarded and no connection reused.
func (s *Session) sshArgs(agentPath, known string) []string {
	alias := "envguard-" + s.ID
	args := []string{"-F", "none"}
	for _, o := range []string{
		"IdentityAgent=" + quoteOpt(agentPath),
		"IdentityFile=none",
		"UserKnownHostsFile=" + quoteOpt(known),
		"GlobalKnownHostsFile=none",
		"HostKeyAlias=" + alias,
		"HostKeyAlgorithms=" + strings.Join(hostAlgorithms(s.Target.Host.Type()), ","),
		"StrictHostKeyChecking=yes",
		"UpdateHostKeys=no",
		"CheckHostIP=no",
		"PreferredAuthentications=publickey",
		"BatchMode=yes",
		"ConnectTimeout=20",
		"ForwardAgent=no",
		"ForwardX11=no",
		"ClearAllForwardings=yes",
		"PermitLocalCommand=no",
		"ControlMaster=no",
		"ControlPath=none",
		"AddKeysToAgent=no",
	} {
		args = append(args, "-o", o)
	}
	args = append(args, "-l", s.Target.User, "-p", strconv.Itoa(s.Target.Port), "--", s.Target.Addr)
	if len(s.Command) > 0 {
		args = append(args, CommandLine(s.Command))
	}
	return args
}

// quoteOpt writes a path as ssh reads it: quoted, with % doubled and, on
// Windows, with slashes (a backslash is an escape).
func quoteOpt(p string) string {
	return `"` + strings.ReplaceAll(filepath.ToSlash(p), "%", "%%") + `"`
}

// ErrNotSigned: the ssh ended before asking for the login.
var ErrNotSigned = errors.New("a conexão não chegou ao login")

// Run connects and waits for the end. It owns key: erased at the login, at
// the end or after one minute, whichever comes first. The code is the ssh's.
func (s *Session) Run(ctx context.Context, key *Private) (code int, err error) {
	dir, err := os.MkdirTemp("", "eg-known-")
	if err != nil {
		key.Wipe()
		return 1, errors.New("não foi possível preparar a conexão")
	}
	defer os.RemoveAll(dir)
	known := filepath.Join(dir, "known_hosts") // public data only
	if err := os.WriteFile(known, []byte("envguard-"+s.ID+" "+PublicLine(s.Target.Host)+"\n"), 0o600); err != nil {
		key.Wipe()
		return 1, errors.New("não foi possível preparar a conexão")
	}
	a, err := StartAgent(key, s.Target.Host, s.Target.User)
	if err != nil {
		return 1, err
	}
	defer a.Close()

	cmd := exec.Command(s.SSH, s.sshArgs(a.Path(), known)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s.Stdin, s.Stdout, s.Stderr
	cmd.Env = cleanEnv(s.Env)
	// Ctrl+C is the ssh's: this process only waits (Notify, not Ignore, which
	// the ssh would inherit). A request to end goes to both.
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, stopSignals...)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		return 1, errors.New("não foi possível iniciar o ssh")
	}
	if s.Started != nil {
		if err := s.Started(cmd.Process.Pid); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return 1, err
		}
	}
	a.Allow(cmd.Process.Pid)
	ended := make(chan struct{})
	defer close(ended)
	go func() {
		for {
			select {
			case sig := <-sigs:
				if sig != os.Interrupt {
					_ = cmd.Process.Kill()
				}
			case <-ctx.Done():
				_ = cmd.Process.Kill()
				return
			case <-ended:
				return
			}
		}
	}()
	err = cmd.Wait()
	if a.Unbound() && !a.Signed() {
		return 255, ErrOldSSH
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		return 1, fmt.Errorf("o ssh parou: %v", err)
	}
	if !a.Signed() {
		return max(code, 1), ErrNotSigned
	}
	return code, nil
}

// cleanEnv takes out what would make the ssh use another agent or ask for a
// password in a window.
func cleanEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(k) {
		case "SSH_AUTH_SOCK", "SSH_AGENT_PID", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE":
			continue
		}
		out = append(out, e)
	}
	return out
}
