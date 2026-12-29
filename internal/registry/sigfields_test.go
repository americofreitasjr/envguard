package registry

import (
	"errors"
	"reflect"
	"testing"
)

// mutateField changes the field i of the struct v (a pointer) to a value
// different from the current one. It fails the test for a kind it does not
// know, so a new field of a type not covered here has to be thought about.
func mutateField(t *testing.T, v reflect.Value, i int) {
	t.Helper()
	f := v.Elem().Field(i)
	name := v.Elem().Type().Field(i).Name
	switch f.Kind() {
	case reflect.String:
		f.SetString(f.String() + "-alterado")
	case reflect.Map:
		m := reflect.MakeMap(f.Type())
		for _, k := range f.MapKeys() {
			m.SetMapIndex(k, f.MapIndex(k))
		}
		val := reflect.New(f.Type().Elem()).Elem()
		if val.Kind() == reflect.String {
			val.SetString("outro-projeto")
		} else {
			val.Field(0).SetString("outro")
		}
		m.SetMapIndex(reflect.ValueOf("/src/outra"), val)
		f.Set(m)
	case reflect.Bool:
		f.SetBool(!f.Bool())
	case reflect.Slice:
		f.Set(reflect.Append(f, reflect.Zero(f.Type().Elem())))
	default:
		t.Fatalf("campo %s (%s) sem caso neste teste: diga se ele entra na assinatura", name, f.Kind())
	}
}

// Every field of Project and Machine, except the signature itself, is covered
// by the signature: changing any of them outside EnvGuard is noticed.
func TestSignatureCoversEveryField(t *testing.T) {
	me := signer(t, "age1me")
	fresh := func() (*Registry, string) {
		r := New()
		id := NewID()
		r.Projects[id] = &Project{Name: "Loja", Entry: "github.com/ana/loja", Default: "dev.env.enc", Into: NewID()}
		r.Section(me).Name = "notebook"
		r.Section(me).AddFolder("/src/loja", id)
		r.Sign(me, id)
		if !r.ProjectOK(id) {
			t.Fatal("projeto recém-assinado não passou")
		}
		if _, err := r.Mine(me); err != nil {
			t.Fatalf("seção recém-assinada não passou: %v", err)
		}
		return r, id
	}

	pt := reflect.TypeOf(Project{})
	for i := 0; i < pt.NumField(); i++ {
		name := pt.Field(i).Name
		if name == "Sig" {
			continue
		}
		t.Run("Project."+name, func(t *testing.T) {
			r, id := fresh()
			mutateField(t, reflect.ValueOf(r.Projects[id]), i)
			if r.ProjectOK(id) {
				t.Fatalf("mudar Project.%s fora do EnvGuard passou na conferência", name)
			}
		})
	}

	mt := reflect.TypeOf(Machine{})
	for i := 0; i < mt.NumField(); i++ {
		name := mt.Field(i).Name
		if name == "Sig" {
			continue
		}
		t.Run("Machine."+name, func(t *testing.T) {
			r, _ := fresh()
			mutateField(t, reflect.ValueOf(r.Machines[me.Recipient]), i)
			if _, err := r.Mine(me); !errors.Is(err, ErrTampered) {
				t.Fatalf("mudar Machine.%s fora do EnvGuard não foi notado: %v", name, err)
			}
		})
	}
}

// A signature is bound to its project id and to its machine: a signed
// project copied to another id, or a signed section copied to another
// machine's key, is noticed (prova da segunda leva: o id fora da mensagem
// escapava).
func TestSignatureBoundToIDAndMachine(t *testing.T) {
	me := signer(t, "age1me")
	r := New()
	a, b := NewID(), NewID()
	r.Projects[a] = &Project{Name: "Loja", Entry: "github.com/ana/loja"}
	r.Section(me).Name = "notebook"
	r.Sign(me, a)
	if !r.ProjectOK(a) {
		t.Fatal("projeto recém-assinado não passou")
	}
	cp := *r.Projects[a]
	r.Projects[b] = &cp
	if r.ProjectOK(b) {
		t.Fatal("assinatura do projeto A valeu para o projeto B")
	}

	// Same signing key under another age key (a computer whose age key
	// changed): the section of one is not valid for the other.
	other := Signer{Recipient: "age1outro", Key: me.Key}
	sec := *r.Machines[me.Recipient]
	r.Machines[other.Recipient] = &sec
	if _, err := r.Mine(other); !errors.Is(err, ErrTampered) {
		t.Fatalf("seção de outro computador copiada não foi notada: %v", err)
	}
}
