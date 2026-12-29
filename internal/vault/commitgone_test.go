package vault

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func committed(t *testing.T, r *Repo, name string) bool {
	t.Helper()
	out, err := git(context.Background(), r.Dir, nil, "ls-tree", "--name-only", "HEAD", "--", name)
	if err != nil {
		t.Fatal(err)
	}
	return out != ""
}

// T437 (doc 06 §67): a file made and gone before its first commit does not
// stop the others from being committed.
func TestT437CommitSkipsGoneFiles(t *testing.T) {
	r := &Repo{Dir: filepath.Join(t.TempDir(), "cofre")}
	if err := r.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "fica.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Commit("teste", []string{"fica.txt", "local/x/sumiu.env.enc"}); err != nil {
		t.Fatal(err)
	}
	if !committed(t, r, "fica.txt") {
		t.Fatal("o outro arquivo ficou sem commit")
	}
	// Only a file that is already gone: nothing to do.
	if err := r.Commit("teste", []string{"local/x/sumiu.env.enc"}); err != nil {
		t.Fatal(err)
	}
	// One that was committed and is gone now is still committed as removed.
	_ = os.Remove(filepath.Join(r.Dir, "fica.txt"))
	if err := r.Commit("teste", []string{"fica.txt", "outro.txt"}); err != nil {
		t.Fatal(err)
	}
	if committed(t, r, "fica.txt") {
		t.Fatal("a exclusão ficou sem commit")
	}
}
