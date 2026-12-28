package registry

import (
	"slices"
	"strings"
	"unicode"
)

// Projeto pelo nome (doc 06 §59): the name as the terminal takes it, and the
// SSH keys attached to a project.

// folds are the accented letters of Portuguese and its neighbours, without
// the accent.
var folds = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n")

// Slug is a project's name as the terminal takes it: lower case, without
// accents, and with - in the place of anything else ("Painel Web" is
// painel-web). "" when nothing is left.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range folds.Replace(strings.ToLower(name)) {
		if r == '.' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	return strings.Trim(b.String(), ".")
}

// BySlug are the ids of the projects whose name the terminal takes as ref:
// more than one when two names differ only in accents or spaces.
func (r *Registry) BySlug(ref string) []string {
	want := Slug(ref)
	if want == "" {
		return nil
	}
	var out []string
	for _, id := range r.IDs() {
		if p := r.Projects[id]; p.Into == "" && Slug(p.Name) == want {
			out = append(out, id)
		}
	}
	return out
}

// Attach adds SSH keys to the project, each once.
func (p *Project) Attach(keys ...string) {
	for _, k := range keys {
		if k != "" && !slices.Contains(p.Keys, k) {
			p.Keys = append(p.Keys, k)
		}
	}
	slices.Sort(p.Keys)
}

// Detach takes an SSH key out of the project.
func (p *Project) Detach(key string) {
	if p.Keys = slices.DeleteFunc(p.Keys, func(k string) bool { return k == key }); len(p.Keys) == 0 {
		p.Keys = nil
	}
}
