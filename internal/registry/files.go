package registry

import (
	"path/filepath"
	"slices"
	"sort"
)

// Aplicações e pasta por arquivo (doc 06 §61): inside a project, a file may
// say which application it is of, and each computer keeps the folder of each
// file. The files without a folder of their own follow the folder of the
// project, as before.

// FileInfo is what the project says about one of its files. ID is what the
// computers use to point to it: renaming the file changes nothing for them.
type FileInfo struct {
	ID  string `json:"id"`
	App string `json:"aplicacao,omitempty"`
}

// Place is the folder of a file in one computer; Folder is "" when the
// person left it without one in a project that has a folder.
type Place struct {
	Project string `json:"projeto"`
	Folder  string `json:"pasta"`
}

// App is the application of file (its path inside the project), or "".
func (p *Project) App(file string) string { return p.Files[file].App }

// HasApps says whether some file of the project has an application.
func (p *Project) HasApps() bool {
	for _, f := range p.Files {
		if f.App != "" {
			return true
		}
	}
	return false
}

// Apps are the applications of the project, sorted, each once.
func (p *Project) Apps() []string {
	var out []string
	for _, f := range p.Files {
		if f.App != "" && !slices.Contains(out, f.App) {
			out = append(out, f.App)
		}
	}
	sort.Strings(out)
	return out
}

// SetApp gives file an application, "" for none.
func (p *Project) SetApp(file, app string) {
	f, ok := p.Files[file]
	if !ok && app == "" {
		return
	}
	if f.ID == "" {
		f.ID = NewID()
	}
	f.App = app
	p.putFile(file, f)
}

// TakeFile puts a file of a project that joined this one, as it was.
func (p *Project) TakeFile(file string, f FileInfo) {
	if _, has := p.Files[file]; !has {
		p.putFile(file, f)
	}
}

func (p *Project) putFile(file string, f FileInfo) {
	if p.Files == nil {
		p.Files = map[string]FileInfo{}
	}
	p.Files[file] = f
}

// MoveFile follows a file renamed inside the project.
func (p *Project) MoveFile(from, to string) bool {
	f, ok := p.Files[from]
	_, over := p.Files[to]
	p.DropFile(to)
	if ok {
		p.DropFile(from)
		p.putFile(to, f)
	}
	return ok || over
}

// DropFile forgets a file that left the project.
func (p *Project) DropFile(file string) bool {
	_, ok := p.Files[file]
	if delete(p.Files, file); len(p.Files) == 0 {
		p.Files = nil
	}
	return ok
}

// placeOf is the place of file of project id in m.
func (r *Registry) placeOf(m *Machine, id, file string) (Place, bool) {
	p := r.Projects[id]
	if m == nil || p == nil || p.Files[file].ID == "" {
		return Place{}, false
	}
	pl, ok := m.Files[p.Files[file].ID]
	if !ok {
		return Place{}, false
	}
	rid, _ := r.Resolve(pl.Project)
	return pl, rid == id
}

// FileFolder is the folder of its own that file of project id has in m; ok
// is false when it follows the folder of the project.
func (r *Registry) FileFolder(m *Machine, id, file string) (folder string, ok bool) {
	pl, ok := r.placeOf(m, id, file)
	return pl.Folder, ok
}

// SetFileFolder gives file of project id a folder of its own in m ("" for
// none).
func (r *Registry) SetFileFolder(m *Machine, id, file, folder string) {
	p := r.Projects[id]
	f := p.Files[file]
	if f.ID == "" {
		f.ID = NewID()
		p.putFile(file, f)
	}
	if folder != "" {
		folder = filepath.Clean(folder)
	}
	if m.Files == nil {
		m.Files = map[string]Place{}
	}
	m.Files[f.ID] = Place{Project: id, Folder: folder}
}

// FollowProject makes file use the folder of the project again.
func (r *Registry) FollowProject(m *Machine, id, file string) {
	if p := r.Projects[id]; p != nil {
		m.forget(p.Files[file].ID)
	}
}

func (m *Machine) forget(ids ...string) {
	for _, id := range ids {
		delete(m.Files, id)
	}
	if len(m.Files) == 0 {
		m.Files = nil
	}
}

// PlacedAt are the files of project id whose own folder in m is folder.
func (r *Registry) PlacedAt(m *Machine, id, folder string) []string {
	p := r.Projects[id]
	if p == nil {
		return nil
	}
	var out []string
	for file := range p.Files {
		if f, ok := r.FileFolder(m, id, file); ok && SameFolder(f, folder) {
			out = append(out, file)
		}
	}
	sort.Strings(out)
	return out
}

// FileFolders are the folders of m that files of project id have of their
// own, sorted, each once.
func (r *Registry) FileFolders(m *Machine, id string) []string {
	p := r.Projects[id]
	if p == nil {
		return nil
	}
	var out []string
	for file := range p.Files {
		if f, _ := r.FileFolder(m, id, file); f != "" && !slices.ContainsFunc(out, func(o string) bool { return SameFolder(o, f) }) {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// FolderOwner is the project that has exactly folder in m, as its own folder
// or as the one of a file; "" without one.
func (r *Registry) FolderOwner(m *Machine, folder string) string {
	f, id := r.FolderFor(m, folder)
	if SameFolder(f, folder) {
		return id
	}
	return ""
}

// HasFolder says whether folder is one of the project folders of m, and not
// only the folder of some file.
func (m *Machine) HasFolder(folder string) bool {
	for f := range m.Folders {
		if SameFolder(f, folder) {
			return true
		}
	}
	return false
}

// AttachSafe and DetachSafe are Attach and Detach of a secure file (doc 06
// §62), by its id.
func (p *Project) AttachSafe(ids ...string) {
	for _, id := range ids {
		if id != "" && !slices.Contains(p.Safe, id) {
			p.Safe = append(p.Safe, id)
		}
	}
	slices.Sort(p.Safe)
}

func (p *Project) DetachSafe(id string) bool {
	n := len(p.Safe)
	if p.Safe = slices.DeleteFunc(p.Safe, func(k string) bool { return k == id }); len(p.Safe) == 0 {
		p.Safe = nil
	}
	return len(p.Safe) != n
}
