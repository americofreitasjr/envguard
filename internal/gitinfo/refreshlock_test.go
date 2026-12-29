package gitinfo

import (
	"testing"
	"time"
)

// T439 (doc 06 §67): deciding which folders to ask opens folders on the disk,
// so it never holds the pages, and each folder is decided once.
func TestT439RefreshDecidesOutsideTheLock(t *testing.T) {
	b := &Book{live: Live{}}
	b.Toplevel("/a")
	b.FilesState("/a", []string{"1", "2", "3"})
	asked := 0
	b.RefreshWhere(func(dir string) bool {
		asked++
		page := make(chan struct{})
		go func() { b.Toplevel("/a"); close(page) }()
		select {
		case <-page:
		case <-time.After(2 * time.Second):
			t.Error("a página esperou a conferência das pastas")
		}
		return false
	})
	if asked != 1 {
		t.Fatalf("a mesma pasta foi conferida %d vezes", asked)
	}
}
