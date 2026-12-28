package homepage

import (
	"errors"
	"net/http"
	"sort"
	"strings"
)

// Herdar variáveis de… (doc 06 §54): one line per project, marked or not,
// with the environments the two projects have already checked. Only names.

// InheritEnv is one environment two projects have.
type InheritEnv struct {
	Name string
	On   bool
}

// InheritOption is one project to inherit from.
type InheritOption struct {
	ID, Name string
	On       bool
	Envs     []InheritEnv
}

// InheritView is the modal of one project.
type InheritView struct {
	Options []InheritOption
	// Heirs inherit from this project: it cannot inherit from another.
	Heirs []string
	// Gone are origins that left the vault: saving takes them out.
	Gone []string

	ID, Name string // filled by the page
}

// InheritedVar is one inherited variable of an environment, by name.
type InheritedVar struct{ Name, From string }

// SortTags puts environments in the order of the pages.
func SortTags(tags []string) {
	sort.SliceStable(tags, func(i, j int) bool { return tagLess(tags[i], tags[j]) })
}

// ListAnd writes "a", "a e b" or "a, b e c".
func ListAnd(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " e " + s[len(s)-1]
}

func (s *Server) canInherit(st Status) bool {
	return s.SetInherit != nil && s.InheritView != nil && st.Configured
}

// inheritModal is the modal of project id; nil when there is none. sent, from
// a refused form, keeps what was checked.
func (s *Server) inheritModal(id string, sent map[string][]string) *InheritView {
	p := s.regProject(id)
	if p == nil || !s.canInherit(s.status()) {
		return nil
	}
	v := s.InheritView(id)
	v.ID, v.Name = p.ID, p.Name
	if sent != nil {
		for i := range v.Options {
			o := &v.Options[i]
			var envs []string
			if envs, o.On = sent[o.ID]; !o.On {
				continue
			}
			for j := range o.Envs {
				o.Envs[j].On = containsString(envs, o.Envs[j].Name)
			}
		}
	}
	return &v
}

// inheritChoice reads the form: the projects marked (origem) and, of each
// one, the environments checked (amb, "<id> <ambiente>").
func inheritChoice(r *http.Request) map[string][]string {
	choice := map[string][]string{}
	for _, id := range r.PostForm["origem"] {
		choice[id] = []string{}
	}
	for _, v := range r.PostForm["amb"] {
		id, env, ok := strings.Cut(v, " ")
		if _, marked := choice[id]; ok && marked {
			choice[id] = append(choice[id], env)
		}
	}
	return choice
}

func (s *Server) setInherit(host, base string) http.HandlerFunc {
	return s.regAction(host, base, "herdar", func(r *http.Request) (string, error) {
		if !s.canInherit(s.status()) {
			return "", errNotFound
		}
		id := r.PostFormValue("projeto")
		if s.regProject(id) == nil {
			return "", errors.New("projeto fora da lista")
		}
		return s.SetInherit(id, inheritChoice(r))
	})
}

// fillInherited adds to the rows of the inheriting projects the names they
// inherit, or why the inheritance does not work.
func (s *Server) fillInherited(groups []group) {
	if s.Inherited == nil {
		return
	}
	for i := range groups {
		if p := groups[i].Project; p == nil || !p.Inherits {
			continue
		}
		rows := groups[i].Rows
		for j := range rows {
			if !rows[j].Missing && rows[j].Problem == "" {
				rows[j].Inherited, rows[j].InheritProblem = s.Inherited(rows[j].File)
			}
		}
	}
}

// Total counts the variables a command receives with this file.
func (r row) Total() int { return len(r.Vars) + len(r.Inherited) }
