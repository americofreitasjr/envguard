// Package rotate is Trocar todas as chaves (doc 06 §57): the list of every
// variable of the chosen projects, the decision of the person on each one,
// and the page where it happens, in the approval tab, after a valid grant.
// EnvGuard never guesses which variable is a secret: the person decides.
package rotate

import (
	"errors"
	"time"
)

// Choices of the person for one variable. "" is not decided yet.
const (
	Gerar  = "gerar"
	Colar  = "colar"
	Manter = "manter"
)

// Item is one line: a variable with the same name and value in one or more
// files. The values are only in memory and in the plan file, encrypted.
type Item struct {
	Key    string
	Old    string
	New    string `json:",omitempty"`
	Choice string `json:",omitempty"`
	Done   bool   `json:",omitempty"`
	At     string `json:",omitempty"` // when it was marked, "28/12 10:21"
	Files  []string
}

// Plan is what is kept between two openings.
type Plan struct {
	Files []string
	Items []*Item
}

// Var is one variable of a file, as it is now.
type Var struct{ File, Key, Value string }

type place struct{ file, key string }

// Counts are the numbers of the plan.
type Counts struct{ Total, Done, Changed, Kept int }

func (p *Plan) Counts() Counts {
	c := Counts{Total: len(p.Items)}
	for _, it := range p.Items {
		switch {
		case !it.Done:
			continue
		case it.Choice == Manter:
			c.Kept++
		default:
			c.Changed++
		}
		c.Done++
	}
	return c
}

// Update puts in the plan what the files have now. A line keeps the decision
// while its places have its value, old or new: a stop in the middle of a
// change is seen here, by the values, and nothing decided is lost. A
// variable changed outside becomes a line of its own, not decided.
//
// It returns the lines whose change stopped in the middle: some files have
// the new value and others the old one.
func (p *Plan) Update(vars []Var) (half []*Item) {
	now := map[place]string{}
	for _, v := range vars {
		now[place{v.File, v.Key}] = v.Value
	}
	taken := map[place]bool{}
	lost := map[place]*Item{}
	var items []*Item
	for _, it := range p.Items {
		var files []string
		changed := 0
		for _, f := range it.Files {
			pl := place{f, it.Key}
			v, ok := now[pl]
			switch {
			case !ok || taken[pl]:
				continue
			case it.New != "" && it.Choice != Manter && v == it.New:
				changed++
			case v != it.Old:
				lost[pl] = it
				continue
			}
			taken[pl] = true
			files = append(files, f)
		}
		if len(files) == 0 {
			continue
		}
		it.Files = files
		if it.Choice != Manter {
			it.Done = changed == len(files)
			if changed > 0 && !it.Done {
				half = append(half, it)
			}
		}
		items = append(items, it)
	}
	fresh := map[[2]string]*Item{}
	for _, v := range vars {
		pl := place{v.File, v.Key}
		if taken[pl] {
			continue
		}
		taken[pl] = true
		k := [2]string{v.Key, v.Value}
		it := fresh[k]
		if it == nil {
			it = &Item{Key: v.Key, Old: v.Value}
			if was := lost[pl]; was != nil && was.New != "" && was.New != v.Value {
				it.New, it.Choice = was.New, was.Choice // still not lost
			}
			fresh[k] = it
			items = append(items, it)
		}
		it.Files = append(it.Files, v.File)
	}
	p.Items = items
	return half
}

var (
	errDone    = errors.New("esta chave já foi marcada. Use Voltar à antiga ou Mudar antes")
	errChoose  = errors.New("escolha Gerar, Colar ou Não trocar antes de marcar")
	errPaste   = errors.New("cole a chave nova e clique em Guardar antes de marcar")
	errEmpty   = errors.New("cole a chave nova")
	errSame    = errors.New("a chave colada é igual à antiga")
	errMissing = errors.New("ainda faltam chaves para marcar")
)

// choose records the decision; Gerar makes the new value.
func (it *Item) choose(c string) error {
	if it.Done {
		return errDone
	}
	switch c {
	case Gerar:
		v, err := Generate(it.Old)
		if err != nil {
			return err
		}
		it.New = v
	case Colar, Manter:
		it.New = ""
	default:
		return errors.New("escolha inválida")
	}
	it.Choice = c
	return nil
}

func (it *Item) ready() error {
	switch {
	case it.Done:
		return errDone
	case it.Choice == "":
		return errChoose
	case it.Choice != Manter && it.New == "":
		return errPaste
	}
	return nil
}

func stamp() string { return time.Now().Format("02/01 15:04") }
