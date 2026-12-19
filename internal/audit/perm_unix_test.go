//go:build !windows

package audit

import (
	"os"
	"path/filepath"
	"testing"
)

// The audit lives in a folder only the person reads (0700), in a file only
// the person reads and writes (0600); the lock file too.
func TestAppendCreatesPrivateFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nova", "envguard")
	path := filepath.Join(dir, "audit.jsonl")
	if err := Open(path).Append("requested", "r", nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		want os.FileMode
	}{
		{filepath.Dir(dir), 0o700},
		{dir, 0o700},
		{path, 0o600},
		{path + ".lock", 0o600},
	} {
		st, err := os.Stat(c.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != c.want {
			t.Errorf("%s: permissão %o, quero %o", c.path, got, c.want)
		}
	}
}
