package audit

import (
	"os"
	"path/filepath"
	"testing"
)

// One holder at a time, and no file left behind.
func TestTryLockFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.troca")
	release, ok, err := TryLockFile(path)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if _, ok, err := TryLockFile(path); ok || err != nil {
		t.Fatalf("a segunda trava: %v %v", ok, err)
	}
	release()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("o arquivo ficou: %v", err)
	}
	release, ok, err = TryLockFile(path)
	if err != nil || !ok {
		t.Fatalf("depois de solta: %v %v", ok, err)
	}
	release()
	if _, ok, err := TryLockFile(filepath.Join(path, "sem-pasta", "x")); ok || err == nil {
		t.Fatal("sem a pasta, é erro")
	}
}
