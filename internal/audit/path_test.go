package audit

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultPath(t *testing.T) {
	override := filepath.Join(t.TempDir(), "outro.jsonl")
	t.Setenv("ENVGUARD_AUDIT", override)
	if p, err := DefaultPath(); err != nil || p != override {
		t.Fatalf("ENVGUARD_AUDIT: %q, %v", p, err)
	}
	t.Setenv("ENVGUARD_AUDIT", "")
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", state)
	p, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p) != "audit.jsonl" {
		t.Fatalf("DefaultPath = %q", p)
	}
	switch runtime.GOOS {
	case "linux", "windows":
		if !strings.HasPrefix(p, state) {
			t.Fatalf("DefaultPath = %q, fora de %q", p, state)
		}
	case "darwin":
		if !strings.Contains(p, filepath.Join("Library", "Logs")) {
			t.Fatalf("DefaultPath = %q", p)
		}
	}
	if runtime.GOOS == "linux" {
		t.Setenv("XDG_STATE_HOME", "")
		p, err := DefaultPath()
		if err != nil || !strings.Contains(p, filepath.Join(".local", "state")) {
			t.Fatalf("sem XDG_STATE_HOME: %q, %v", p, err)
		}
	}
}
