package homepage

import (
	"net/http"
	"path/filepath"
	"strings"
)

// Exportar… (doc 01 §10.8, doc 06 §33.1): the modal lists every file that
// can be exported. "Exportar…" at the top marks them all; the one on a row
// (?exportar=<arquivo>) or on a project's card (?exportar_projeto=<projeto
// ou pasta>) opens it with only that file, or that project's files, marked.
// Marking is only a convenience: the files are checked again on POST, and
// what goes out is what the approval page shows.

type exportItem struct {
	File, Name, Tag string
	Default, Marked bool
	// Head and HeadPath open a project in the list: set on its first file.
	Head, HeadPath string
}

// exportKey is what ?exportar_projeto= names: the registry project's id, or
// the folder of a group that is not in the registry.
func (g group) exportKey() string {
	if g.Project != nil {
		return g.Project.ID
	}
	return g.Dir
}

// AnyExportable: the group has a file the Exportar modal lists; only then
// its card shows "Exportar…".
func (g group) AnyExportable() bool {
	for _, rw := range g.Rows {
		if exportable(rw) {
			return true
		}
	}
	return false
}

func exportable(rw row) bool {
	return !rw.Missing && rw.Problem == "" && len(rw.PlainValues) == 0
}

// fillExport sets the list of the Exportar modal.
func (s *Server) fillExport(d *pageData, r *http.Request) {
	if !d.CanExport {
		return
	}
	q := r.URL.Query()
	one := filepath.Clean(strings.TrimSpace(q.Get("exportar")))
	proj := strings.TrimSpace(q.Get("exportar_projeto"))
	if one == "." {
		one = ""
	}
	listed := map[string]bool{}
	d.ExportList = nil
	for _, g := range d.Groups {
		head := true
		in := proj != "" && g.exportKey() == proj
		for _, rw := range g.Rows {
			f := filepath.Clean(rw.File)
			if !exportable(rw) || listed[f] {
				continue
			}
			listed[f] = true
			it := exportItem{File: rw.File, Name: rw.Base, Tag: rw.Tag, Default: rw.Default}
			if rw.Dir == "" {
				it.Name = rw.Name + " · " + rw.Base
			}
			it.Marked = in || (one != "" && f == one)
			if head {
				it.Head, it.HeadPath, head = g.Name, g.Dir, false
			}
			d.ExportList = append(d.ExportList, it)
		}
	}
	head := true
	for _, o := range d.Organize {
		f := filepath.Clean(o.File)
		if listed[f] {
			continue
		}
		listed[f] = true
		it := exportItem{File: o.File, Name: strings.TrimSuffix(o.Name, ".enc"), Tag: o.Tag, Marked: one != "" && f == one}
		if head {
			it.Head, head = "Arquivos sem projeto", false
		}
		d.ExportList = append(d.ExportList, it)
	}
	marked := 0
	for _, it := range d.ExportList {
		if it.Marked {
			marked++
		}
	}
	if marked == 0 && (one != "" || proj != "") {
		// A link to a file or project that is not listed (gone meanwhile):
		// nothing marked, never everything (doc 06 §33.1).
		d.ExportOpen = true
		return
	}
	if marked == 0 {
		// The top's Exportar…: everything marked, as before.
		for i := range d.ExportList {
			d.ExportList[i].Marked = true
		}
		return
	}
	d.ExportOpen = true
}
