package homepage

import (
	_ "embed"
	"net/http"
	"strings"
)

//go:embed rotate.html
var rotateHTML string

// Trocar todas as chaves (doc 06 §57): the home only chooses the projects;
// the list, with the values, is on the page of the approval.

const rotatePage = "/trocar"

// RotationView is the state of the list: names no variable.
type RotationView struct {
	Open        bool
	Broken      bool // this computer does not open it
	Total, Done int
	Ended       string // the day the last one was concluded, for a week
	Result      string
}

// rotateItem is a project; Files are its files, one per line.
type rotateItem struct {
	Name, Files string
	Envs        []string
}

func (s *Server) fillRotate(d *pageData, st Status) {
	d.Page, d.Title = "trocar", "Trocar todas as chaves"
	if !d.CanRotate {
		return
	}
	v := s.Rotation()
	d.Rotation = &v
	if v.Open {
		return
	}
	list, _, _ := s.index(st, "")
	var rows []row
	for _, p := range list {
		if !p.Missing {
			rows = append(rows, toRow(p))
		}
	}
	listed := map[string]bool{}
	for _, g := range s.buildGroups(rows) {
		// Without a folder here, the group joins projects: one line for each.
		at := map[string]int{}
		for _, rw := range g.Rows {
			if !exportable(rw) || listed[rw.File] {
				continue
			}
			listed[rw.File] = true
			name := g.Name
			if g.NoFolder {
				name = rw.Name
			}
			i, ok := at[name]
			if !ok {
				i = len(d.RotateList)
				at[name] = i
				d.RotateList = append(d.RotateList, rotateItem{Name: name})
			}
			it := &d.RotateList[i]
			it.Files = strings.TrimPrefix(it.Files+"\n"+rw.File, "\n")
			env := rw.Tag
			if env == "" {
				env = strings.TrimSuffix(rw.Base, ".enc")
			}
			it.Envs = append(it.Envs, env)
		}
	}
	if s.canOrganize(st) {
		var it rotateItem
		for _, o := range s.organized() {
			if !listed[o.File] {
				it.Files = strings.TrimPrefix(it.Files+"\n"+o.File, "\n")
				it.Envs = append(it.Envs, strings.TrimSuffix(o.Name, ".enc"))
			}
		}
		if it.Files != "" {
			it.Name = "Arquivos sem projeto"
			d.RotateList = append(d.RotateList, it)
		}
	}
}

func (s *Server) rotateRoutes(mux *http.ServeMux, host, base string) {
	mux.HandleFunc(base+rotatePage+"/abrir", s.actionW(host, base, rotatePage, func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.Rotate == nil {
			return "", errNotFound
		}
		var files []string
		if r.PostFormValue("continuar") != "1" {
			var err error
			if files, err = validFiles(strings.Split(strings.ReplaceAll(strings.Join(r.PostForm["p"], "\n"), "\r\n", "\n"), "\n")); err != nil {
				return "", err
			}
		}
		return s.lend(r.Context(), w, base, rotatePage, "A aprovação do roteiro abriu numa nova janela.", opKind{what: "trocar todas as chaves", cont: true, kind: "trocar"}, func(win *Window) (string, error) { return s.Rotate(win, files) })
	}))
	mux.HandleFunc(base+rotatePage+"/descartar", s.action(host, base, rotatePage, func(*http.Request) (string, error) {
		if s.RotateDrop == nil {
			return "", errNotFound
		}
		return s.RotateDrop()
	}))
}
