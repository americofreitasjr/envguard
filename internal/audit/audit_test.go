package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEvents(t *testing.T, n int) (string, []string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log := Open(path)
	for i := 0; i < n; i++ {
		if err := log.Append("requested", "req", map[string]any{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestAppendVerifyChain(t *testing.T) {
	path, _ := writeEvents(t, 3)
	count, err := Verify(path)
	if err != nil || count != 3 {
		t.Fatalf("Verify = %d, %v; want 3, nil", count, err)
	}
}

// T19
func TestVerifyDetectsFieldTamper(t *testing.T) {
	path, lines := writeEvents(t, 3)
	var ev Event
	if err := json.Unmarshal([]byte(lines[1]), &ev); err != nil {
		t.Fatal(err)
	}
	ev.Fields["i"] = 99
	changed, _ := json.Marshal(ev)
	lines[1] = string(changed)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Verify(path)
	if err == nil || !strings.Contains(err.Error(), "linha 2") {
		t.Fatalf("err = %v, want failure at line 2", err)
	}
}

// T20
func TestVerifyDetectsMissingLine(t *testing.T) {
	path, lines := writeEvents(t, 3)
	if err := os.WriteFile(path, []byte(lines[0]+"\n"+lines[2]+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Verify(path)
	if err == nil || !strings.Contains(err.Error(), "linha 2") {
		t.Fatalf("err = %v, want failure at line 2", err)
	}
}

func TestVerifyEmptyOrMissing(t *testing.T) {
	dir := t.TempDir()
	if count, err := Verify(filepath.Join(dir, "missing.jsonl")); err != nil || count != 0 {
		t.Fatalf("missing: %d, %v", count, err)
	}
	empty := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if count, err := Verify(empty); err != nil || count != 0 {
		t.Fatalf("empty: %d, %v", count, err)
	}
}

// B10 da QA: um campo com struct cujas chaves não estão em ordem alfabética
// (FileRef com "label" depois de "path") não pode quebrar a cadeia.
func TestAppendStructFieldsVerify(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l := Open(path)
	type ref struct {
		Path  string `json:"path"`
		Tag   string `json:"tag,omitempty"`
		Label string `json:"label,omitempty"`
	}
	if err := l.Append("requested", "r1", map[string]any{"files": []ref{{Path: "/c/a/.env.enc", Tag: "qa", Label: "a · .env.enc"}}, "n": 3}); err != nil {
		t.Fatal(err)
	}
	if err := l.Append("released", "r1", nil); err != nil {
		t.Fatal(err)
	}
	if n, err := Verify(path); err != nil || n != 2 {
		t.Fatalf("Verify = %d, %v", n, err)
	}
}
