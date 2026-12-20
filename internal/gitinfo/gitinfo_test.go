package gitinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func needGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParseStatusZ(t *testing.T) {
	out := []byte(" M a b/.env.enc\x00?? ção/.env.enc\x00R  novo.enc\x00velho.enc\x00A  x.enc\x00C  c.enc\x00orig.enc\x00")
	got := ParseStatusZ(out)
	want := []string{"a b/.env.enc", "ção/.env.enc", "novo.enc", "velho.enc", "x.enc", "c.enc", "orig.enc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseStatusZ = %q", got)
	}
	if got := ParseStatusZ(nil); len(got) != 0 {
		t.Fatalf("vazio = %q", got)
	}
}

func TestChunks(t *testing.T) {
	long := strings.Repeat("a", maxArgs/2)
	got := chunks([]string{long, long, "b", long})
	if len(got) != 3 || len(got[0]) != 1 || len(got[1]) != 2 || len(got[2]) != 1 {
		t.Fatalf("chunks = %d partes", len(got))
	}
	if chunks(nil) != nil {
		t.Fatal("chunks de nada")
	}
}

// FilesState answers, for all files of a repository at once, what "git status
// --porcelain -- f" and "git check-ignore -q -- f" answer file by file,
// including names with spaces and accents.
func TestFilesStateMatchesOneByOne(t *testing.T) {
	needGit(t)
	root := t.TempDir()
	gitT(t, root, "init", "-q")
	write(t, filepath.Join(root, ".gitignore"), "ign/\n*.secret.enc\n!keep.secret.enc\n")
	files := []string{"limpo.enc", "mudou.enc", "a b/.env.enc", "ção/.env.enc", "ign/x.enc", "t.secret.enc", "keep.secret.enc", "novo dir/sub/.env.enc", "rastreado.secret.enc"}
	for _, f := range files {
		write(t, filepath.Join(root, filepath.FromSlash(f)), "x\n")
	}
	gitT(t, root, "add", ".gitignore", "limpo.enc", "mudou.enc", "a b/.env.enc")
	gitT(t, root, "add", "-f", "rastreado.secret.enc")
	gitT(t, root, "commit", "-q", "-m", "i")
	write(t, filepath.Join(root, "mudou.enc"), "y\n")

	rels := make([]string, len(files))
	for i, f := range files {
		rels[i] = filepath.FromSlash(f)
	}
	st, ok := FilesState(root, rels)
	if !ok {
		t.Fatal("FilesState falhou")
	}
	for _, rel := range rels {
		out, _ := exec.Command("git", "-C", root, "status", "--porcelain", "--", rel).Output()
		dirty := strings.TrimSpace(string(out)) != ""
		ignored := exec.Command("git", "-C", root, "check-ignore", "-q", "--", rel).Run() == nil
		if st.Uncommitted[Key(rel)] != dirty || st.Ignored[Key(rel)] != ignored {
			t.Errorf("%s: em lote não commitado=%v ignorado=%v; um a um %v %v", rel, st.Uncommitted[Key(rel)], st.Ignored[Key(rel)], dirty, ignored)
		}
	}
	if !st.Uncommitted[Key("mudou.enc")] || !st.Uncommitted[Key("ção/.env.enc")] || st.Uncommitted[Key("limpo.enc")] || !st.Ignored[Key("ign/x.enc")] || st.Ignored[Key("rastreado.secret.enc")] {
		t.Fatalf("estado = %+v", st)
	}

	// None ignored: check-ignore ends with 1, which is not a failure.
	if st, ok := FilesState(root, []string{"limpo.enc"}); !ok || len(st.Ignored) != 0 {
		t.Fatalf("sem ignorados: %v %+v", ok, st)
	}
	// Outside git: a failure, so the caller asks file by file.
	if _, ok := FilesState(t.TempDir(), []string{"x.enc"}); ok {
		t.Fatal("fora do git não falhou")
	}
}

func TestRepoAndToplevel(t *testing.T) {
	needGit(t)
	// The real folder: Repo resolves links, as git does (macOS /var).
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitT(t, root, "init", "-q")
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if Repo(sub) != root {
		t.Fatalf("Repo = %q", Repo(sub))
	}
	want, _ := exec.Command("git", "-C", sub, "rev-parse", "--show-toplevel").Output()
	// In the form of this system: git answers with "/" on Windows too.
	if got := Toplevel(sub); got != filepath.Clean(filepath.FromSlash(strings.TrimSpace(string(want)))) {
		t.Fatalf("Toplevel = %q, quer %q", got, want)
	}
	plain := t.TempDir()
	if Repo(plain) != "" && Toplevel(plain) != "" {
		t.Fatal("pasta fora do git com repositório")
	}
	if Origin(plain) != "" {
		t.Fatal("remoto fora do git")
	}
}

// A worktree has ".git" as a file: its configuration is the one of the main
// repository, and a change there is seen.
func TestOriginInWorktree(t *testing.T) {
	needGit(t)
	main := t.TempDir()
	gitT(t, main, "init", "-q")
	write(t, filepath.Join(main, "f"), "x")
	gitT(t, main, "add", "f")
	gitT(t, main, "commit", "-q", "-m", "i")
	gitT(t, main, "remote", "add", "origin", "https://example.com/a.git")
	wt := filepath.Join(t.TempDir(), "wt")
	gitT(t, main, "worktree", "add", "-q", wt)
	files, ok := configFiles(wt)
	if !ok || len(files) == 0 {
		t.Fatalf("configFiles = %v %v", files, ok)
	}
	if got := Origin(wt); got != "https://example.com/a.git" {
		t.Fatalf("Origin = %q", got)
	}
	gitT(t, main, "remote", "set-url", "origin", "https://example.com/b.git")
	if got := Origin(wt); got != "https://example.com/b.git" {
		t.Fatalf("Origin depois de mudar = %q", got)
	}
}
