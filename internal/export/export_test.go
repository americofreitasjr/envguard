package export

import (
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// T53: the downloaded file is never named ".env"; zip entries stay inside the zip.
func TestNames(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC) }
	kv := []envfile.KV{{Key: "A", Value: "1"}}
	for zipPath, want := range map[string]string{
		"api/.env":         "api.env.txt",
		"api/.env.staging": "api.env.staging.txt",
		".env":             "projeto.env.txt",
	} {
		s := &Session{Single: true, Now: now, Items: []Item{{ZipPath: zipPath, Values: kv}}}
		_, name, err := s.plain()
		if err != nil || name != want {
			t.Errorf("%s -> %q %v, esperado %q", zipPath, name, err, want)
		}
	}
	s := &Session{Now: now, Items: []Item{{ZipPath: "a/.env", Values: kv}}}
	if _, name, _ := s.plain(); name != "envguard-export-20261215-0930.zip" {
		t.Errorf("zip name = %q", name)
	}

	used := map[string]bool{}
	for in, want := range map[string]string{"../../etc/.env": "arquivo.env", "/abs/.env": "abs/.env"} {
		if got := uniqueName(in, used); got != want {
			t.Errorf("uniqueName(%q) = %q, esperado %q", in, got, want)
		}
	}
	if a, b := uniqueName("api/.env", used), uniqueName("api/.env", used); a == b || !strings.HasSuffix(b, "/.env") {
		t.Errorf("duplicate names: %q %q", a, b)
	}
}
