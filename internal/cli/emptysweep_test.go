package cli

import (
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
)

// T436 (doc 06 §67): every action of a project also works while it has no
// file, and no message shows the place in the vault.
func TestT436EmptyProjectActions(t *testing.T) {
	l := inheritSetup(t)
	a := l.app
	captureRun(a)
	mk := func(name string) string {
		t.Helper()
		id, err := a.newProject(name, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	v, other, third := mk("Vazio"), mk("Outro"), mk("Terceiro")
	dir := t.TempDir()
	for _, c := range []struct {
		what string
		do   func() (string, error)
	}{
		{"renomear", func() (string, error) { return a.renameProject(v, "Vazio 2") }},
		{"conferir", func() (string, error) { return a.confirmProject(v) }},
		{"adicionar pasta", func() (string, error) { return a.addProjectFolder(v, dir) }},
		{"tirar pasta", func() (string, error) { return a.removeProjectFolder(dir) }},
		{"herdar", func() (string, error) { return a.setInherit(v, map[string][]string{l.comuns: nil}) }},
		{"tirar a herança", func() (string, error) { return a.setInherit(v, nil) }},
		{"ser herdado", func() (string, error) { return a.setInherit(l.loja, map[string][]string{v: nil}) }},
		{"juntar vazio em vazio", func() (string, error) { return a.joinProjects(v, other) }},
		{"juntar vazio em cheio", func() (string, error) { return a.joinProjects(l.comuns, third) }},
		{"criar ambiente", func() (string, error) {
			_, err := a.createFile(v, homepage.FilePlace{Tag: "dev"}, "", nil)
			return "ok", err
		}},
	} {
		msg, err := c.do()
		if err != nil || msg == "" || strings.Contains(msg, "local/") || strings.Contains(msg, "0 arquivos") {
			t.Errorf("%s: %q %v", c.what, msg, err)
		}
	}
	// An origin still empty does not stop the ones that inherit from it.
	mustRun(t, a, 0, "run", "dev", "--", "node")
	errb := a.Stderr.(interface{ String() string })
	for _, args := range [][]string{{"run", "vazio-2", "--", "node"}, {"run", "vazio-2:dev", "--", "node"}, {"edit", "vazio-2"}} {
		at := len(errb.String())
		mustRun(t, a, 1, args...)
		if s := errb.String()[at:]; !strings.Contains(s, "Vazio 2 ainda não tem variáveis") || strings.Contains(s, "local/") {
			t.Errorf("%v: %q", args, s)
		}
	}
	h := a.homeVault()
	reg, _, _ := a.loadRegistry()
	if msg, err := h.removeEmpty(reg.Projects[v].Entry); err != nil || msg == "" {
		t.Errorf("excluir: %q %v", msg, err)
	}
}
