package request_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/request"
)

// TestAuditFieldsKeepChain: what AuditFields gives goes to the audit log as
// is, and the chain must stay valid for every shape of request. Regression of
// B10 da QA: FileRef gained "label" after "path" (keys out of alphabetical
// order) and broke the chain; only the manual test caught it.
func TestAuditFieldsKeepChain(t *testing.T) {
	audit.MirrorEnabled = false
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l := audit.Open(path)
	reqs := []*request.Request{
		{Op: "config", Created: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Op: "run", File: "/home/ana/p/.env.enc", Argv: []string{"envguard", "run", "--", "x\ny"}, ChangedVars: []string{"~A"}},
		{Op: "export", Files: []request.FileRef{{Path: "/c/a/.env.enc", SHA256: "aa"}}},
		{Op: "export", Files: []request.FileRef{
			{Path: "/c/a/.env.enc", SHA256: "aa", Tag: "qa", Label: "a · .env.enc"},
			{Path: "/c/b/.env.enc", SHA256: "bb", Label: "Projeto Canário · .env.enc"},
		}},
		{Op: "edit", Vault: "p/.env.enc", Twin: "/home/ana/p/.env.enc", ByDefault: true, DefaultWas: ".env.qa.enc", Project: "Projeto Ω"},
	}
	for i, r := range reqs {
		r.ID = "req" + string(rune('0'+i))
		if err := l.Append("requested", r.ID, r.AuditFields()); err != nil {
			t.Fatal(err)
		}
		if err := l.Append("released", r.ID, map[string]any{"request_hash": r.Hash()}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := audit.Verify(path)
	if err != nil || n != 2*len(reqs) {
		t.Fatalf("Verify = %d, %v; quero %d, nil", n, err, 2*len(reqs))
	}
	events, err := audit.ReadAll(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range reqs {
		if got := events[2*i].Fields["request_hash"]; got != r.Hash() {
			t.Errorf("evento %d: request_hash = %v, quero %s", 2*i, got, r.Hash())
		}
	}
	// The label the page shows is in the log.
	files, _ := events[6].Fields["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("files = %v", events[6].Fields["files"])
	}
	if f0, _ := files[0].(map[string]any); f0["label"] != "a · .env.enc" {
		t.Fatalf("label no log: %v", files[0])
	}
}
