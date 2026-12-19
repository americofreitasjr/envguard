//go:build unix

package audit

import (
	"os"
	"path/filepath"
	"testing"
)

// release solta a trava de arquivo, e não só a do processo: outro descritor
// do mesmo arquivo consegue travar logo depois, sem fechar o primeiro.
func TestLockReleaseFreesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	release, err := lockAudit(f)
	if err != nil {
		t.Fatal(err)
	}
	g, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if busy, err := tryLock(g); err != nil || !busy {
		t.Fatalf("com a trava presa, outro descritor travou: busy=%v err=%v", busy, err)
	}
	release()
	if busy, err := tryLock(g); err != nil || busy {
		t.Fatalf("depois de release, a trava continuou presa: busy=%v err=%v", busy, err)
	}
}
