package projects

import (
	"os"
	"path/filepath"
	"testing"
)

// T440 (doc 06 §67): one index resolves each folder once, and the next index
// looks again.
func TestT440EachFolderResolvedOnce(t *testing.T) {
	dir := realDir(t.TempDir())
	a, b, link := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "link")
	for _, d := range []string{a, b} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(a, link); err != nil {
		t.Skip("sem links aqui")
	}
	real := realDirs()
	if real(link) != a {
		t.Fatalf("link = %s", real(link))
	}
	_ = os.Remove(link)
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	if real(link) != a {
		t.Error("perguntou de novo ao sistema na mesma tela")
	}
	if realDirs()(link) != b {
		t.Error("a tela seguinte ficou com a resposta antiga")
	}
}
