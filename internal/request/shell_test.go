package request

import "testing"

// Item 11 do reteste: the approval page and envguard log write an argument
// the same way, as a shell reads it.
func TestCommandLine(t *testing.T) {
	got := CommandLine([]string{"printf", "%s|", "a b", "c'd", "", "x\ny"})
	want := `printf '%s|' 'a b' 'c'\''d' '' $'x\ny'`
	if got != want {
		t.Fatalf("%s\nquero %s", got, want)
	}
}
