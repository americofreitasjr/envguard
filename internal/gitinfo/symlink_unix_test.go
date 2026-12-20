//go:build !windows

package gitinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder reached by a symbolic link belongs to the repository git finds
// from the real folder, as "git rev-parse --show-toplevel" says: a link from
// outside into a repository is in git; a link from a repository to a folder
// outside it is not.
func TestToplevelThroughSymlinkMatchesGit(t *testing.T) {
	needGit(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "init", "-q")
	gitT(t, repo, "remote", "add", "origin", "git@github.com:acme/link.git")
	if err := os.MkdirAll(filepath.Join(base, "fora"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "semgit"), 0o755); err != nil {
		t.Fatal(err)
	}
	into := filepath.Join(base, "fora", "atalho")
	if err := os.Symlink(filepath.Join(repo, "sub"), into); err != nil {
		t.Skip("sem links simbólicos:", err)
	}
	out := filepath.Join(repo, "parafora")
	if err := os.Symlink(filepath.Join(base, "semgit"), out); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dir, want string }{{into, repo}, {out, ""}} {
		raw, err := Run(c.dir, nil, "rev-parse", "--show-toplevel")
		git := strings.TrimSpace(string(raw))
		if err != nil {
			git = ""
		}
		if git != c.want {
			t.Fatalf("premissa: git em %s dá %q, esperado %q", c.dir, git, c.want)
		}
		if got := Toplevel(c.dir); got != c.want {
			t.Errorf("Toplevel(%s) = %q, git dá %q", c.dir, got, c.want)
		}
	}
	if got := Origin(into); got != "git@github.com:acme/link.git" {
		t.Errorf("Origin pelo link = %q", got)
	}
	if got := Origin(out); got != "" {
		t.Errorf("Origin de pasta fora do git pelo link = %q", got)
	}
}
