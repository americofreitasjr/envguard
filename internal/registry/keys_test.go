package registry

import (
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Loja": "loja", "Painel Web": "painel-web", "  Ação & Reação ": "acao-reacao", "site.com.br": "site.com.br",
		"API_v2": "api_v2", "!!!": "", "Maçã": "maca", "a:b": "a-b", "..": "",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, quero %q", in, got, want)
		}
	}
}

// T373 (registry): the keys are signed with the project, and the file only
// rises to version 3 while a project has some.
func TestT373KeysSignedAndVersioned(t *testing.T) {
	r, me := New(), signer(t, "age1a")
	r.Section(me)
	id := NewID()
	p := &Project{Name: "Loja", Entry: "local/loja"}
	r.Projects[id] = p
	r.Sign(me, id)
	old, _ := r.Marshal()
	if !strings.Contains(string(old), `"versao": 1`) || strings.Contains(string(old), "chaves") {
		t.Fatalf("sem chaves, o formato mudou:\n%s", old)
	}
	p.Attach("k2", "k1", "k2", "")
	if len(p.Keys) != 2 || p.Keys[0] != "k1" {
		t.Fatalf("chaves = %v", p.Keys)
	}
	if r.ProjectOK(id) {
		t.Error("a assinatura não cobre as chaves")
	}
	r.Sign(me, id)
	data, _ := r.Marshal()
	got, err := Parse(data)
	if err != nil || !strings.Contains(string(data), `"versao": 3`) || !got.ProjectOK(id) || len(got.Projects[id].Keys) != 2 {
		t.Fatalf("%v\n%s", err, data)
	}
	p.Detach("k1")
	p.Detach("k2")
	r.Sign(me, id)
	if data, _ = r.Marshal(); !strings.Contains(string(data), `"versao": 1`) {
		t.Errorf("sem chaves, a versão não volta:\n%s", data)
	}
}

// T370 (registry): a project is found by its name as the terminal takes it;
// one joined into another is not, and two that read the same both come back.
func TestBySlug(t *testing.T) {
	r := New()
	r.Projects["a"] = &Project{Name: "Painel Web", Entry: "local/a"}
	r.Projects["b"] = &Project{Name: "Loja", Entry: "local/b"}
	r.Projects["c"] = &Project{Name: "Loja", Entry: "local/c", Into: "b"}
	r.Projects["d"] = &Project{Name: "!!!", Entry: "local/d"}
	for ref, want := range map[string]string{"painel-web": "a", "PAINEL WEB": "a", "loja": "b", "nada": "", "": "", "!!!": ""} {
		if got := strings.Join(r.BySlug(ref), ","); got != want {
			t.Errorf("BySlug(%q) = %q, quero %q", ref, got, want)
		}
	}
	r.Projects["e"] = &Project{Name: "Páinel_Web", Entry: "local/e"}
	r.Projects["f"] = &Project{Name: "painel web", Entry: "local/f"}
	if got := r.BySlug("painel-web"); len(got) != 2 {
		t.Errorf("dois nomes iguais no terminal: %v", got)
	}
}
