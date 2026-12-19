package logpage

import (
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// Plural is the only copy of the plural (home, log and terminal): zero is
// plural in Portuguese.
func TestPluralZeroOneTwo(t *testing.T) {
	for _, c := range []struct {
		n    int
		want string
	}{
		{0, "0 arquivos"},
		{1, "1 arquivo"},
		{2, "2 arquivos"},
	} {
		if got := Plural(c.n, "arquivo", "arquivos"); got != c.want {
			t.Errorf("Plural(%d) = %q, queria %q", c.n, got, c.want)
		}
	}
}

// The detail "merged" does not say "juntado", the word of Juntar projetos:
// a file of A organizar is "somado a um arquivo com o mesmo nome", a sync of
// the vault "alterações dos dois lados combinadas" (reteste).
func TestMergedLabelNotJoin(t *testing.T) {
	s := &Server{Summary: func(audit.Event) string { return "" }}
	for _, c := range []struct {
		ev         audit.Event
		key, value string
	}{
		{audit.Event{Type: "organize", Fields: map[string]any{"merged": false, "from": "a-organizar/x.env.enc"}}, "somado a um arquivo com o mesmo nome", "não"},
		{audit.Event{Type: "vault", Fields: map[string]any{"action": "sync", "merged": true}}, "alterações dos dois lados combinadas", "sim"},
	} {
		got := map[string]string{}
		for _, f := range s.row(c.ev).Fields {
			got[f.Key] = f.Value
			if strings.Contains(f.Key, "juntad") {
				t.Errorf("%s: rótulo %q", c.ev.Type, f.Key)
			}
		}
		if got[c.key] != c.value {
			t.Errorf("%s: campos %v", c.ev.Type, got)
		}
	}
}
