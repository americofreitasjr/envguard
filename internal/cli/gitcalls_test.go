//go:build !windows

package cli

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/keystore"
)

// gitSpy puts a "git" first in PATH that writes one line per call to a log
// and runs the real git. count is the number of calls so far.
func gitSpy(t *testing.T) (count func() int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git não instalado")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		data, err := os.ReadFile(log)
		if err != nil {
			return 0
		}
		return strings.Count(string(data), "\n")
	}
}

// homeGitCalls opens the home over a vault with n projects (each its own git
// repository with a remote) and returns the git calls of each page, after a
// first visit of every page.
func homeGitCalls(t *testing.T, n int) map[string]int {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	chdirTemp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	// With a recovery key, Configuração also looks at the index.
	rec, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, app)
	dev.Config.RecoveryRecipient = rec.Recipient().String()
	if err := keystore.Update(app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(tmp, "projetos")
	for i := 0; i < n; i++ {
		dir := filepath.Join(work, fmt.Sprintf("p%d", i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "init", "-q")
		gitT(t, dir, "remote", "add", "origin", fmt.Sprintf("git@github.com:acme/p%d.git", i))
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("A=EGCAN-gitcalls0000000\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		chdirTemp(t, dir)
		mustRun(t, app, 0, "init", "--yes")
	}
	chdirTemp(t, tmp)

	count := gitSpy(t)
	app.HomePort = freeHomePort(t)
	homes := make(chan string, 4)
	app.OpenBrowser = func(u string) error { homes <- u; return nil }
	t.Setenv("ENVGUARD_BROWSER_PROFILE", t.TempDir())
	done := make(chan int, 1)
	go func() { done <- app.Main([]string{"home", "--scan", work}) }()
	var home string
	select {
	case home = <-homes:
	case <-time.After(10 * time.Second):
		t.Fatalf("a home não abriu: %s", out.String())
	}
	defer func() {
		closer, _, _ := newTestApp(t, tmp)
		closer.HomePort = app.HomePort
		_ = closer.Main([]string{"home", "--fechar"})
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("a home não fechou")
		}
	}()
	time.Sleep(300 * time.Millisecond) // the sync that starts with the home
	c := &http.Client{}
	pages := []string{"", "/projetos", "/cofre", "/configuracao"}
	first, got := map[string]int{}, map[string]int{}
	for round := 0; round < 2; round++ {
		for _, p := range pages {
			before := count()
			page, _ := getPage(t, c, home+p)
			if round == 0 && p == "/projetos" && !strings.Contains(page, fmt.Sprintf("p%d", n-1)) {
				t.Fatalf("a página de projetos não lista p%d", n-1)
			}
			if round == 0 {
				first[p] = count() - before
			} else {
				got[p] = count() - before
			}
		}
	}
	t.Logf("%d projetos, primeira visita: %v", n, first)
	return got
}

// The git calls of a page of the home do not grow with the number of
// projects: on Windows each one costs tens of milliseconds, and the home
// took seconds with a few projects.
func TestHomeGitCallsDoNotGrowWithProjects(t *testing.T) {
	three := homeGitCalls(t, 3)
	six := homeGitCalls(t, 6)
	t.Logf("chamadas ao git por página: 3 projetos %v; 6 projetos %v", three, six)
	for p, n := range six {
		if n != three[p] {
			t.Errorf("página %q: %d chamadas ao git com 3 projetos, %d com 6", p, three[p], n)
		}
		if n > 8 {
			t.Errorf("página %q: %d chamadas ao git", p, n)
		}
	}
}
