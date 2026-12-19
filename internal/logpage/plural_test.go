package logpage

import "testing"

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
