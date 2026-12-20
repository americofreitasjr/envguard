package homepage

import (
	"testing"
)

// T181 (doc 06 §31.6): the Último uso column says "aberto" for an edit
// approved and closed without saving, "editado" for a save; audits before it
// keep "editor".
func TestLastUseLabels(t *testing.T) {
	for op, want := range map[string]string{"edit-open": "aberto", "edited": "editado", "edit": "editor", "run": "run"} {
		if got := lastOpLabel(op); got != want {
			t.Errorf("%s: %q, quero %q", op, got, want)
		}
	}
}
