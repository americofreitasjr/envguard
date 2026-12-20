package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/winmode"
)

// Criar repositório privado com o gh (doc 06 §32.5, decisão 71, R37). The gh
// (GitHub's command line program) is optional and external: EnvGuard runs it,
// never reads its token, and only fills the address field; connecting still
// asks for the approval, which shows the address.

// ghProgram is the gh program; the tests put a fake one.
var ghProgram = "gh"

// ghTimeout bounds each call to gh.
var ghTimeout = 30 * time.Second

// ghState is what the home knows about gh: asked once, by the git queue.
type ghState struct {
	mu    sync.Mutex
	asked bool
	ready bool
}

// ghNameRE: letters, numbers, ".", "_" and "-", up to 100, not starting with
// "-" (it goes after "--" anyway).
var ghNameRE = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]{0,99}$`)

// ghDetect reports whether gh is installed and logged in (gh auth status).
func ghDetect() bool {
	if _, err := exec.LookPath(ghProgram); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	_, err := ghRun(ctx, "auth", "status")
	return err == nil
}

// ghReady is the detection for the pages: the first call asks the git queue
// to run it and answers false; the next pages have the answer. Outside the
// home it runs now.
func (a *App) ghReady() bool {
	q := a.send
	if q == nil || q.wake == nil {
		return ghDetect()
	}
	q.gh.mu.Lock()
	ask, ready := !q.gh.asked, q.gh.ready
	q.gh.asked = true
	q.gh.mu.Unlock()
	if ask {
		q.add(gitEvent{kind: evJob, job: func() {
			ok := ghDetect()
			q.gh.mu.Lock()
			q.gh.ready = ok
			q.gh.mu.Unlock()
		}})
	}
	return ready
}

// ghRun runs gh with args; the error carries the first line gh wrote.
func ghRun(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, ghProgram, args...)
	// From envguardw.exe (no console), gh would open a terminal window of
	// its own each time the home asks it (doc 06 §27.6).
	winmode.HideConsole(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.Stdin = nil
	if err := cmd.Run(); err != nil {
		line := strings.TrimSpace(errb.String())
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		if line == "" {
			line = err.Error()
		}
		return "", errors.New(line)
	}
	return out.String(), nil
}

// ghCreateRepo creates a private repository named name with gh and returns
// its address (SSH or HTTPS, as gh is set), after checking with gh that it is
// private. It writes nothing on this computer.
func ghCreateRepo(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !ghNameRE.MatchString(name) || name == "." || name == ".." {
		return "", errors.New("nome inválido: use letras, números, ponto, sublinhado e hífen, sem começar com hífen, até 100 caracteres")
	}
	if _, err := exec.LookPath(ghProgram); err != nil {
		return "", errors.New("o gh, o programa do GitHub, não está instalado neste computador")
	}
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	if _, err := ghRun(ctx, "repo", "create", "--private", "--", name); err != nil {
		return "", ghError(err)
	}
	out, err := ghRun(ctx, "repo", "view", "--json", "visibility,url,sshUrl", "--", name)
	if err != nil {
		return "", fmt.Errorf("o repositório foi criado, mas o gh não confirmou que ele é privado; confira no GitHub antes de usar (%v)", err)
	}
	var v struct {
		Visibility string `json:"visibility"`
		URL        string `json:"url"`
		SSHURL     string `json:"sshUrl"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || v.URL == "" {
		return "", errors.New("o repositório foi criado, mas o gh não confirmou que ele é privado; confira no GitHub antes de usar")
	}
	if !strings.EqualFold(v.Visibility, "PRIVATE") {
		return "", errors.New("o repositório criado não está privado; torne-o privado no GitHub (ou apague-o) antes de usar")
	}
	addr := v.URL
	if p, err := ghRun(ctx, "config", "get", "git_protocol"); err == nil && strings.TrimSpace(p) == "ssh" && v.SSHURL != "" {
		addr = v.SSHURL
	}
	return addr, nil
}

// ghError says in Portuguese why gh did not create the repository.
func ghError(err error) error {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "already exists"):
		return errors.New("já existe um repositório com esse nome na sua conta; escolha outro nome")
	case strings.Contains(low, "auth") || strings.Contains(low, "login"):
		return errors.New("o gh não está logado; rode gh auth login num terminal e tente de novo")
	}
	return fmt.Errorf("o gh não criou o repositório (%s)", msg)
}

// ghCreateFromHome is Criar repositório privado no GitHub on the home: gh runs
// in the git queue (doc 06 §32.5).
func (a *App) ghCreateFromHome(name string) (string, error) {
	return a.pageGit(func(*App) (string, error) { return ghCreateRepo(name) })
}
