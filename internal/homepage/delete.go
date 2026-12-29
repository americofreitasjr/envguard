package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
)

// Excluir arquivos protegidos (doc 06 §16, R29): the page lists files from the
// index and "Arquivos sem projeto" only; nothing comes checked; more than one file needs
// "excluir N" typed; the CLI then asks for a full authentication.

type deleteItem struct {
	File, Project, Name, Tag string
	Where, Warn              string
	Heirs                    []string // environments that inherit from it (doc 06 §54)
	Checked                  bool
	// Organize: a file of A organizar, which has no project (achado 5 das
	// telas da v0.5.0-rc.11).
	Organize bool
	// Head and HeadPath open a folder of the list (doc 06 §22.1): set on the
	// first file of each folder.
	Head, HeadPath string
}

func (s *Server) canDelete(st Status) bool {
	return s.Delete != nil && s.DeleteInfo != nil && st.Configured
}

func (s *Server) deleteItemFor(file, project, name, tag string) deleteItem {
	it := deleteItem{File: file, Project: project, Name: name, Tag: tag}
	it.Where, it.Warn = s.DeleteInfo(file)
	return it
}

// deletable lists every file that may be deleted: the whole index (not only the
// rows the filters show) and "Arquivos sem projeto".
func (s *Server) deletable(st Status) map[string]bool {
	ok := map[string]bool{}
	list, _, _ := s.index(st, "")
	for _, p := range list {
		if !p.Missing && p.Problem == "" {
			ok[filepath.Clean(p.File)] = true
		}
	}
	if s.Organize != nil {
		for _, f := range s.Organize() {
			ok[filepath.Clean(f.File)] = true
		}
	}
	return ok
}

func (s *Server) deleteAction(w http.ResponseWriter, r *http.Request, base string) (string, error) {
	st := s.status()
	if !s.canDelete(st) {
		return "", errNotFound
	}
	files := r.PostForm["f"]
	if len(files) == 0 {
		return "", errors.New("marque pelo menos um arquivo")
	}
	ok := s.deletable(st)
	seen := map[string]bool{}
	var list []string
	for _, f := range files {
		f = filepath.Clean(strings.TrimSpace(f))
		if !ok[f] {
			return "", fmt.Errorf("arquivo fora da lista: %s", f)
		}
		if !seen[f] {
			seen[f] = true
			list = append(list, f)
		}
	}
	if len(list) > 1 {
		want := fmt.Sprintf("excluir %d", len(list))
		if strings.ToLower(strings.Join(strings.Fields(r.PostFormValue("confirmar")), " ")) != want {
			return "", fmt.Errorf("para confirmar, digite: %s", want)
		}
	}
	// The approval comes in the home's window and goes back to Projetos
	// with the result (doc 06 §29.2); the notice of the open operation
	// names it (§29.3).
	what, name := "o arquivo sai", "excluir 1 arquivo"
	if len(list) > 1 {
		what, name = fmt.Sprintf("os %d arquivos saem", len(list)), fmt.Sprintf("excluir %d arquivos", len(list))
	}
	later := "A aprovação abriu numa nova janela. Depois de aprovar, " + what + ". Para reimportar, use Segredos → Variáveis → Enviar arquivos."
	return s.lend(r.Context(), w, base, projectsPage(r), later, opKind{what: name}, func(win *Window) (string, error) {
		return s.Delete(win, list)
	})
}

// fillDelete sets the Excluir modals of the Projetos page. err is the error of
// a failed POST, which reopens the modal with what was checked.
func (s *Server) fillDelete(d *pageData, r *http.Request, err error) {
	if !s.canDelete(d.Status) {
		return
	}
	d.CanDelete = true
	checked := map[string]bool{}
	post := err != nil && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/excluir")
	if post {
		for _, f := range r.PostForm["f"] {
			checked[filepath.Clean(f)] = true
		}
	}
	d.DeleteList = nil
	listed := map[string]bool{}
	for _, g := range d.Groups {
		head := true
		for _, rw := range g.Rows {
			if rw.Missing || rw.Problem != "" || listed[filepath.Clean(rw.File)] {
				continue
			}
			listed[filepath.Clean(rw.File)] = true
			// The project by its name (doc 06 §24), not the folder's.
			project := rw.Name
			if g.Project != nil {
				project = g.Name
			}
			it := s.deleteItemFor(rw.File, project, rw.Base, rw.Tag)
			it.Checked = checked[filepath.Clean(rw.File)]
			if head {
				it.Head, it.HeadPath, head = g.Name, g.Dir, false
			}
			d.DeleteList = append(d.DeleteList, it)
		}
	}
	head := true
	for _, f := range d.Organize {
		it := s.deleteItemFor(f.File, "Arquivos sem projeto", f.Name, f.Tag)
		it.Organize = true
		it.Checked = checked[filepath.Clean(f.File)]
		if head {
			it.Head, head = "Arquivos sem projeto", false
		}
		d.DeleteList = append(d.DeleteList, it)
	}
	for i := range d.DeleteList {
		if s.Heirs != nil {
			d.DeleteList[i].Heirs = s.Heirs(d.DeleteList[i].File)
		}
	}
	for _, it := range d.DeleteList {
		if it.Checked {
			d.DeleteChecked++
		}
	}
	one := r.URL.Query().Get("excluir")
	if post && r.PostFormValue("um") == "1" {
		one = r.PostFormValue("f")
	} else if post {
		d.DeleteOpen = true
		return
	}
	if one == "" {
		return
	}
	for _, it := range d.DeleteList {
		if filepath.Clean(it.File) == filepath.Clean(one) {
			it.Checked = true
			d.DeleteOne = &it
			return
		}
	}
}
