package registry

import (
	"strings"
	"testing"
)

// T316: the inheritance is signed whole, and only a registry that has one is
// written in the version the older installations refuse.
func TestT316InheritSignedAndVersioned(t *testing.T) {
	me := signer(t, "age1me")
	r := New()
	loja, comuns := NewID(), NewID()
	r.Projects[loja] = &Project{Name: "loja-api", Entry: "local/loja"}
	r.Projects[comuns] = &Project{Name: "comuns", Entry: "local/comuns"}
	r.Sign(me, loja, comuns)
	data, err := r.Marshal()
	if err != nil || !strings.Contains(string(data), `"versao": 1`) || strings.Contains(string(data), "herda") {
		t.Fatalf("sem herança, o arquivo muda: %v\n%s", err, data)
	}
	r.Projects[loja].Inherit = []Inherit{{From: comuns, Name: "comuns", Envs: []string{"dev"}, Except: []string{"prd"}}}
	if r.ProjectOK(loja) {
		t.Fatal("a herança não entra na assinatura")
	}
	r.Sign(me, loja)
	if data, err = r.Marshal(); err != nil || !strings.Contains(string(data), `"versao": 2`) {
		t.Fatalf("com herança, a versão não sobe: %v\n%s", err, data)
	}
	got, err := Parse(data)
	if err != nil || !got.ProjectOK(loja) {
		t.Fatalf("não voltou como foi gravado: %v", err)
	}
	h := got.Projects[loja].Inherit[0]
	if !h.Had("dev") || h.Had("prd") || !h.Skips("prd") || h.Skips("hml") {
		t.Fatalf("herança lida: %+v", h)
	}
	for name, change := range map[string]func(*Inherit){
		"origem":    func(h *Inherit) { h.From = loja },
		"nome":      func(h *Inherit) { h.Name = "outro" },
		"ambientes": func(h *Inherit) { h.Envs = nil },
		"exceto":    func(h *Inherit) { h.Except = nil },
	} {
		c, _ := Parse(data)
		change(&c.Projects[loja].Inherit[0])
		if c.ProjectOK(loja) {
			t.Errorf("mudar %s por fora não é notado", name)
		}
	}
	// Tirada a herança, volta à versão que todas leem.
	got.Projects[loja].Inherit = nil
	got.Sign(me, loja)
	if data, _ = got.Marshal(); !strings.Contains(string(data), `"versao": 1`) {
		t.Errorf("sem herança, a versão não volta:\n%s", data)
	}
	if _, err := Parse([]byte(`{"versao": 3}`)); err == nil {
		t.Error("versão desconhecida aceita")
	}
}

func TestHeirsOfFollowsJoins(t *testing.T) {
	r := New()
	a, b, old, heir := NewID(), NewID(), NewID(), NewID()
	r.Projects[a] = &Project{Name: "comuns", Entry: "local/a"}
	r.Projects[old] = &Project{Name: "antigo", Entry: "local/a", Into: a}
	r.Projects[heir] = &Project{Name: "loja", Entry: "local/l", Inherit: []Inherit{{From: old}}}
	r.Projects[b] = &Project{Name: "outro", Entry: "local/b"}
	if got := r.HeirsOf(a); len(got) != 1 || got[0] != heir {
		t.Fatalf("herdeiros: %v", got)
	}
	if got := r.HeirsOf(b); len(got) != 0 {
		t.Fatalf("herdeiros de quem ninguém herda: %v", got)
	}
}
