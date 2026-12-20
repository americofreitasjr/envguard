package vault

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// T198 (base): the steps of the git queue that undo a removal of access whose
// sending failed (doc 06 §34.2): the HEAD kept, what the remote already has,
// the line of commits since then and going back without losing a change not
// committed.
func TestT198UndoSteps(t *testing.T) {
	needGit(t)
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	run(t, "", "init", "-q", "--bare", bare)
	r := &Repo{Dir: filepath.Join(tmp, "cofre"), Remote: bare}
	if r.Head() != "" {
		t.Fatal("HEAD antes do cofre")
	}
	if err := r.Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := r.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	base := r.Head()
	if base == "" || !r.RemoteHas(base) || r.RemoteHas("") {
		t.Fatalf("base %q", base)
	}
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(r.Dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "1")
	if err := r.Commit("a", []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	mine := r.Head()
	if r.RemoteHas(mine) {
		t.Fatal("o remote tem um commit não enviado")
	}
	line, err := r.LineSince(base)
	if err != nil || len(line) != 1 || line[0].SHA != mine || line[0].Merge {
		t.Fatalf("linha: %+v %v", line, err)
	}
	// A change not committed of another file stays when going back.
	write("LEIA-ME.txt", "mudado")
	if err := r.ResetTo(base); err != nil {
		t.Fatal(err)
	}
	if r.Head() != base || fileExists(filepath.Join(r.Dir, "a.txt")) {
		t.Fatal("não voltou")
	}
	if b, _ := os.ReadFile(filepath.Join(r.Dir, "LEIA-ME.txt")); string(b) != "mudado" {
		t.Fatal("perdeu a alteração não commitada")
	}
	if _, err := r.LineSince("nao-existe"); err == nil {
		t.Fatal("linha de um commit que não existe")
	}
	if err := r.ResetTo("nao-existe"); err == nil {
		t.Fatal("voltou a um commit que não existe")
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
