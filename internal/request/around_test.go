package request

import (
	"os/exec"
	"testing"
)

// SetAround runs every git call of the package through the function given
// (the home's git queue, doc 06 §25.8) and puts the previous one back.
func TestSetAroundRunsGitThrough(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	runs := 0
	restore := SetAround(func(run func()) { runs++; run() })
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if gitString(dir, "rev-parse", "--show-toplevel") == "" || runs != 1 {
		t.Fatalf("passou %d vez(es) pela função", runs)
	}
	restore()
	gitString(dir, "rev-parse", "--show-toplevel")
	if runs != 1 || Around != nil {
		t.Fatal("a função anterior não voltou")
	}
}
