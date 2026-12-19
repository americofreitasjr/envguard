package audit

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Append, Verify and ReadAll never print anything to the terminal.
func TestAuditPrintsNothing(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	err1 := Open(path).Append("requested", "r1", map[string]any{"campo": "ENVGUARD_CANARY_auditoria"})
	err2 := Open(path).Append("approved", "r1", nil)
	_, err3 := Verify(path)
	_, err4 := ReadAll(path)
	os.Stdout, os.Stderr = oldOut, oldErr
	w.Close()
	out := <-done
	r.Close()
	for _, err := range []error{err1, err2, err3, err4} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(out) != 0 {
		t.Fatalf("saída no terminal: %q", out)
	}
}
