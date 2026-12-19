package request

import (
	"strings"
	"testing"
)

// Item 11 do reteste: the approval page and envguard log write an argument
// the same way, as a shell reads it.
func TestCommandLine(t *testing.T) {
	got := CommandLine([]string{"printf", "%s|", "a b", "c'd", "", "x\ny"})
	want := `printf '%s|' 'a b' 'c'\''d' '' $'x\ny'`
	if got != want {
		t.Fatalf("%s\nquero %s", got, want)
	}
}

// TestShellWord: one argument is always one word for the shell, on one line.
func TestShellWord(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "''"},
		{"simples", "simples"},
		{"a_b@c%d+e=f:g,h./i-j", "a_b@c%d+e=f:g,h./i-j"},
		{"ação", "ação"}, // letters of any script stay plain
		{"日本", "日本"},
		{"a b", "'a b'"},
		{"$HOME", "'$HOME'"},
		{"a;rm", "'a;rm'"},
		{"`x`", "'`x`'"},
		{"c'd", `'c'\''d'`},
		{"''", `''\'''\'''`},
		{"*", "'*'"},
		{"a\\b", `'a\b'`},
		{"x\ny", `$'x\ny'`},
		{"x\ty", `$'x\ty'`},
		{"x\ry", `$'x\ry'`},
		{"a\\b\n", `$'a\\b\n'`},
		{"it's\n", `$'it\'s\n'`},
		{"\x00", `$'\x00'`},
		{"\x1b[31m", `$'\x1B[31m'`},
		{"\x7f", `$'\x7F'`},
		{"\u0085", `$'\u0085'`},
		{"a\u2028b", `$'a\u2028b'`},
		{"a\u2029b", `$'a\u2029b'`},
		{"\u00a0", "'\u00a0'"}, // no-break space: quoted, not a control
	}
	for _, c := range cases {
		got := ShellWord(c.in)
		if got != c.want {
			t.Errorf("ShellWord(%q) = %s, quero %s", c.in, got, c.want)
		}
		if strings.ContainsAny(got, "\n\r") || strings.ContainsRune(got, 0x2028) || strings.ContainsRune(got, 0x2029) {
			t.Errorf("ShellWord(%q) quebra a linha: %q", c.in, got)
		}
	}
}

func TestCommandLineEmpty(t *testing.T) {
	if got := CommandLine(nil); got != "" {
		t.Fatalf("CommandLine(nil) = %q", got)
	}
	if got := CommandLine([]string{""}); got != "''" {
		t.Fatalf("CommandLine(['']) = %q", got)
	}
}

// TestCommandLineKeepsArgumentCount: no argument looks like two and two do
// not look like one (the deterministic loop goes over awkward characters).
func TestCommandLineKeepsArgumentCount(t *testing.T) {
	alphabet := []string{"a", " ", "'", "\"", "\n", "\t", "$", "\\", "ç", "\x01", "=", ";", "\u2028"}
	for n := 0; n < 500; n++ {
		var argv []string
		k := n
		for i := 0; i < 1+n%4; i++ {
			var b strings.Builder
			for j := 0; j < 1+(k%5); j++ {
				b.WriteString(alphabet[(k+j*7)%len(alphabet)])
			}
			k = k*31 + 17
			argv = append(argv, b.String())
		}
		line := CommandLine(argv)
		if strings.ContainsAny(line, "\n\r") {
			t.Fatalf("%q: linha quebrada %q", argv, line)
		}
		for _, a := range argv {
			w := ShellWord(a)
			if strings.Contains(w, " ") && !(strings.HasPrefix(w, "'") || strings.HasPrefix(w, "$'")) {
				t.Fatalf("%q: espaço fora de aspas em %q", a, w)
			}
		}
	}
}
