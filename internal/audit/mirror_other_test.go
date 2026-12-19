//go:build !windows

package audit

import (
	"path/filepath"
	"testing"
)

// Outside Windows the copy to the OS log does nothing and the chain is the
// same with it on.
func TestMirrorOutsideWindows(t *testing.T) {
	if EventLogSupported {
		t.Fatal("EventLogSupported fora do Windows")
	}
	if err := InstallEventSource(); err == nil {
		t.Fatal("InstallEventSource fora do Windows deveria falhar")
	}
	MirrorEnabled = true
	defer func() { MirrorEnabled = false }()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l := Open(path)
	for i := 0; i < 3; i++ {
		if err := l.Append("requested", "r", map[string]any{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	verifyOK(t, path, 3)
}
