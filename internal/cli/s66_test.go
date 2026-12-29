package cli

import (
	"slices"
	"strings"
	"testing"
)

// T432 (doc 06 §66): Nova gives the id of the key, to attach it; Projetos
// desta chave sets exactly the projects marked, and only organizes: who opens
// the key does not change.
func TestT432ProjectsOfKey(t *testing.T) {
	l, panel := panelSetup(t)
	app := l.app
	id, msg, err := app.sshActions().Create("trabalho")
	if err != nil || !strings.Contains(msg, "trabalho") {
		t.Fatal(msg, err)
	}
	st, _, err := app.sshStore()
	if err != nil || st.Keys[id] == nil {
		t.Fatalf("a chave criada não é %q: %v", id, err)
	}
	public := st.Keys[id].Public
	in := func() (out []string) {
		for _, p := range app.homeRegistry().Projects {
			if slices.Contains(p.Keys, id) {
				out = append(out, p.ID)
			}
		}
		slices.Sort(out)
		return out
	}
	both := []string{l.loja, panel}
	slices.Sort(both)
	for _, c := range []struct {
		want []string
		says string
	}{{both, "trabalho está em "}, {[]string{panel}, "trabalho está em Painel Web."}, {nil, "trabalho ficou sem projeto."}} {
		msg, err := app.sshProjects(id, c.want)
		if err != nil || !strings.HasPrefix(msg, c.says) || !slices.Equal(in(), c.want) {
			t.Errorf("%v: %q, %v; está em %v", c.want, msg, err, in())
		}
	}
	if _, err := app.sshProjects(id, []string{panel, "ffffffffffffffff"}); err == nil || len(in()) != 0 {
		t.Error("aceitou um projeto fora da lista, ou gravou pela metade")
	}
	if _, err := app.sshProjects("nao-existe", []string{panel}); err == nil {
		t.Error("aceitou uma chave que não existe")
	}
	if st, _, _ := app.sshStore(); len(st.Keys) != 1 || st.Keys[id].Public != public {
		t.Error("organizar mexeu na chave")
	}
}
