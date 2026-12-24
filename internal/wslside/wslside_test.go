package wslside

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16le(s string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

// T264 (doc 06 §44): the distributions of Docker and the like stay out, and
// a name that could be an option never becomes an argument.
func TestT264List(t *testing.T) {
	for name, out := range map[string][]byte{
		"utf-16": utf16le("Ubuntu-24.04\r\ndocker-desktop\r\ndocker-desktop-data\r\nrancher-desktop\r\npodman-machine-default\r\n--exec\r\nDebian\r\n"),
		"utf-8":  []byte("Ubuntu-24.04\ndocker-desktop\n-u\nDebian\n"),
	} {
		got, err := List(context.Background(), func(context.Context, []byte, ...string) ([]byte, error) { return out, nil })
		if err != nil || !slices.Equal(got, []string{"Ubuntu-24.04", "Debian"}) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

// The scripts are valid shell and an address never leaves its quotes.
func TestScripts(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sem sh")
	}
	for _, s := range []string{CheckScript("envguard-rc", "https://x/'; echo ESCAPOU; '"), InstallScript("install-rc.sh", "v0.5.0-rc.19")} {
		cmd := exec.Command(sh, "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s\n%s", err, out, s)
		}
	}
	out, _ := exec.Command(sh, "-c", "printf %s "+Quote("a'; echo ESCAPOU; 'b $HOME")).Output()
	if string(out) != "a'; echo ESCAPOU; 'b $HOME" {
		t.Fatalf("aspas: %q", out)
	}
	if got := Answers([]byte("bem-vindo\n" + Mark + "git=ok\r\nENVGUARDgit=erro\n")); !slices.Equal(got, []string{"git=ok"}) {
		t.Fatalf("respostas: %q", got)
	}
}
