//go:build !windows

package projects

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// The index asks git about what is not committed or is ignored once per
// repository, however many files it has (on Windows each call costs tens of
// milliseconds, and the home builds the index on every page).
func TestBuildAsksGitOncePerRepository(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("sem git")
	}
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	var files []string
	for _, repo := range []string{"um", "dois"} {
		root := filepath.Join(dir, repo)
		if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		for _, f := range []string{".env.enc", ".env.qa.enc", "api/.env.enc", "web app/.env.enc", "ção/.env.enc"} {
			p := filepath.Join(root, filepath.FromSlash(f))
			writeEnc(t, p, id, "A=1\n")
			files = append(files, p)
		}
		// Committed and clean, with spaces and accents (no file is asked
		// again by itself), and one changed and one new.
		for _, args := range [][]string{{"add", "."}, {"commit", "-q", "-m", "i"}} {
			cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
		writeEnc(t, filepath.Join(root, ".env.qa.enc"), id, "A=2\n")
		novo := filepath.Join(root, "novo", ".env.enc")
		writeEnc(t, novo, id, "A=1\n")
		files = append(files, novo)
	}
	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	for _, f := range files {
		_ = log.Append("requested", "r", map[string]any{"op": "run", "file": f})
	}

	bin := t.TempDir()
	calls := filepath.Join(bin, "calls.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + calls + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	list, _ := Build(Options{AuditPath: auditPath})
	if len(list) != len(files) {
		t.Fatalf("índice com %d arquivos, esperado %d", len(list), len(files))
	}
	for _, p := range list {
		dirty := strings.HasSuffix(p.File, ".env.qa.enc") || strings.Contains(p.File, "novo")
		if p.NotGit || p.Uncommitted != dirty || p.Ignored {
			t.Errorf("%s: %+v", p.File, p)
		}
	}
	data, _ := os.ReadFile(calls)
	status, ignore := 0, 0
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.Contains(line, " status "):
			status++
		case strings.Contains(line, " check-ignore "):
			ignore++
		}
	}
	// On macOS a clean name with accents is asked once more by itself
	// (gitinfo.askAlone): one "ção/.env.enc" per repository.
	want := 2
	if runtime.GOOS == "darwin" {
		want = 4
	}
	if status != want || ignore != want {
		t.Fatalf("para 2 repositórios com 6 arquivos cada: %d status e %d check-ignore\n%s", status, ignore, data)
	}
}
