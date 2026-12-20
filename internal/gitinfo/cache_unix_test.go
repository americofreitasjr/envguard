//go:build !windows

package gitinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// spy puts a "git" first in PATH that counts its calls and runs the real one.
func spy(t *testing.T) func() int {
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
		data, _ := os.ReadFile(log)
		return strings.Count(string(data), "\n")
	}
}

// The remote and the root of a repository are asked once and kept while its
// configuration does not change; a change of .git/config (a new remote) is
// seen on the next call. git status in between does not count as a change.
func TestCacheInvalidatesOnConfigChange(t *testing.T) {
	needGit(t)
	root := t.TempDir()
	gitT(t, root, "init", "-q")
	gitT(t, root, "remote", "add", "origin", "git@github.com:acme/um.git")
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	count := spy(t)

	if got := Origin(sub); got != "git@github.com:acme/um.git" {
		t.Fatalf("Origin = %q", got)
	}
	top := Toplevel(sub)
	if top == "" {
		t.Fatal("Toplevel vazio")
	}
	if n := count(); n != 2 {
		t.Fatalf("primeira vez: %d chamadas", n)
	}
	// git status writes the index (the time of .git changes): still cached.
	if _, ok := FilesState(root, []string{"x.enc"}); !ok {
		t.Fatal("FilesState falhou")
	}
	before := count()
	for i := 0; i < 3; i++ {
		if Origin(root) != "git@github.com:acme/um.git" || Toplevel(sub) != top {
			t.Fatal("resposta mudou")
		}
	}
	if n := count() - before; n != 0 {
		t.Fatalf("sem mudança: %d chamadas", n)
	}

	// A new remote rewrites .git/config: asked again.
	cmd := exec.Command("git", "-C", root, "remote", "set-url", "origin", "https://github.com/acme/dois.git")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	before = count()
	if got := Origin(sub); got != "https://github.com/acme/dois.git" {
		t.Fatalf("Origin depois de mudar = %q", got)
	}
	if n := count() - before; n != 1 {
		t.Fatalf("depois de mudar: %d chamadas", n)
	}
	// Without a remote, "" (and kept as well).
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[core]\n\trepositoryformatversion = 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Origin(sub); got != "" {
		t.Fatalf("Origin sem remoto = %q", got)
	}
	before = count()
	_ = Origin(sub)
	if n := count() - before; n != 0 {
		t.Fatalf("sem remoto, de novo: %d chamadas", n)
	}
	// Outside git, no call at all.
	before = count()
	if Origin(t.TempDir()) != "" || Toplevel(t.TempDir()) != "" {
		t.Fatal("fora do git")
	}
	if n := count() - before; n != 0 {
		t.Fatalf("fora do git: %d chamadas", n)
	}
}
