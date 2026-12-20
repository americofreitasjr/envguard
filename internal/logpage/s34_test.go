package logpage

import "testing"

// T198: the audit names the event of a removal of access undone because the
// sending failed (doc 06 §34.2).
func TestRevertedLabel(t *testing.T) {
	if typeLabels["reverted"] != "desfeito" {
		t.Fatalf("rótulo de reverted: %q", typeLabels["reverted"])
	}
}
