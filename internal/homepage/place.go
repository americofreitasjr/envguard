package homepage

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
)

// Aplicações dentro do projeto (doc 06 §61): the application, the environment
// and the folder are of the file. The folder is the one of this computer.

// FilePlace is what Aplicação, ambiente e pasta says about a file of a
// project (doc 06 §61).
type FilePlace struct{ App, Tag, Folder string }

// PlaceErrors is a refused FilePlace, with the reason under each field.
type PlaceErrors struct{ App, Tag, Folder string }

func (e *PlaceErrors) Error() string {
	for _, s := range []string{e.App, e.Tag, e.Folder} {
		if s != "" {
			return s
		}
	}
	return "Confira os campos marcados."
}

// RegFile is a file of a project with an application or a folder of its own.
type RegFile struct {
	File   string // absolute path in the vault
	App    string
	Folder string // its own folder here, with Own; it may be ""
	Own    bool
}

// placeView is the modal of one file.
type placeView struct {
	FilePlace
	File    string
	Title   string // api · dev
	Project *RegProject
	Bad     PlaceErrors
}

// Apps are the applications of the project, sorted, each once.
func (p RegProject) Apps() []string {
	var out []string
	for _, f := range p.Files {
		if f.App != "" && !slices.Contains(out, f.App) {
			out = append(out, f.App)
		}
	}
	slices.Sort(out)
	return out
}

// file is what the registry says about one file of the project.
func (p RegProject) file(path string) RegFile {
	for _, f := range p.Files {
		if f.File == path {
			return f
		}
	}
	return RegFile{File: path}
}

// Wide says whether the project itself has a folder here, for the files
// without one of their own.
func (p RegProject) Wide() bool {
	return slices.ContainsFunc(p.Folders, func(f RegFolder) bool { return f.Mine && !f.Own })
}

// AppNames are the applications in a line: "api, site".
func (p RegProject) AppNames() string { return strings.Join(p.Apps(), ", ") }

// Shared are the folders of the project, without the ones of single files.
func (p RegProject) Shared() []RegFolder {
	return slices.DeleteFunc(slices.Clone(p.Folders), func(f RegFolder) bool { return f.Own })
}

// withPlace fills what the registry says about the file of a row.
func (rw *row) withPlace(p RegProject) {
	f := p.file(rw.File)
	if rw.App = f.App; f.Own {
		rw.Own, rw.Dir, rw.PlainEnv = true, f.Folder, false
		if f.Folder != "" {
			rw.Root = f.Folder
		}
		rw.Warn = rw.Warnings()
	}
}

// appTag names a file inside its project: "api · dev".
func appTag(app, tag string) string {
	if tag == "" {
		tag = "sem ambiente"
	}
	if app == "" {
		return tag
	}
	return app + " · " + tag
}

// Label is the name of the file of a row inside its project.
func (rw row) Label() string { return appTag(rw.App, rw.Tag) }

// HasApps says whether some file of the project has an application.
func (g group) HasApps() bool {
	return slices.ContainsFunc(g.Rows, func(rw row) bool { return rw.App != "" && !rw.Missing })
}

// ownFolders says whether some file has a folder of its own here.
func (g group) ownFolders() bool {
	return slices.ContainsFunc(g.Rows, func(rw row) bool { return rw.Own && rw.Dir != "" && !rw.Missing })
}

// ShowDirs: each file shows its folder, as they are not all in the one of the
// project.
func (g group) ShowDirs() bool {
	return g.Project != nil && (g.HasApps() || slices.ContainsFunc(g.Rows, func(rw row) bool { return rw.Own }))
}

// Where says from which folder the command of the page is used.
func (g group) Where() string {
	c := g.Command()
	switch {
	case g.Project != nil && (!g.Project.Here || c != "" && c == g.AnyCommand()):
		return "De qualquer pasta."
	case g.ownFolders() && g.HasApps():
		return "Na pasta de cada aplicação."
	case g.ownFolders():
		return "Na pasta do arquivo."
	}
	return "Na pasta do projeto."
}

// Sub is the line under the name of the project: its folder, or what it has.
func (g group) Sub() string {
	if !g.HasApps() {
		if g.ownFolders() && !g.Project.Wide() {
			return ""
		}
		return g.Dir
	}
	n := 0
	for _, rw := range g.Rows {
		if !rw.Missing {
			n++
		}
	}
	return plural(len(g.Project.Apps()), "aplicação", "aplicações") + " · " + plural(n, "arquivo de variáveis", "arquivos de variáveis")
}

// groupApps puts the files of each application together, the ones without an
// application first, and marks where each one starts.
func (g *group) groupApps() {
	if !g.HasApps() {
		return
	}
	slices.SortStableFunc(g.Rows, func(a, b row) int { return strings.Compare(a.App, b.App) })
	for i := range g.Rows {
		if i > 0 && g.Rows[i-1].App == g.Rows[i].App {
			continue
		}
		if g.Rows[i].Head = g.Rows[i].App; g.Rows[i].Head == "" {
			g.Rows[i].Head = "Sem aplicação"
		}
	}
}

// suggestApps are the applications offered in the fields: the ones of the
// project shown or, in Variáveis, of every project.
func (d *pageData) suggestApps() []string {
	if d.Proj != nil && d.Proj.Project != nil {
		return d.Proj.Project.Apps()
	}
	var out []string
	for _, p := range d.Reg.Projects {
		for _, app := range p.Apps() {
			if !slices.Contains(out, app) {
				out = append(out, app)
			}
		}
	}
	slices.Sort(out)
	return out
}

// placeOf reads the three fields of a form or of the way back of the picker.
func placeOf(v url.Values) FilePlace {
	return FilePlace{App: strings.TrimSpace(v.Get("aplicacao")), Tag: strings.TrimSpace(v.Get("ambiente")), Folder: strings.TrimSpace(v.Get("pasta-arquivo"))}
}

// placeRow is the modal for a file of the project shown, nil when it is not
// there or is not in the vault.
func (d *pageData) placeRow(file string) *placeView {
	if d.Proj == nil || d.Proj.Project == nil {
		return nil
	}
	for _, rw := range d.Proj.Rows {
		if rw.File == file && rw.Entry != "" && !rw.Missing {
			return &placeView{FilePlace: FilePlace{App: rw.App, Tag: rw.Tag, Folder: rw.Dir}, File: file, Title: rw.Label(), Project: d.Proj.Project}
		}
	}
	return nil
}

func (d *pageData) fillPlace(s *Server, r *http.Request) {
	d.CanPlace = s.SetPlace != nil && s.status().Configured
	d.Apps = d.suggestApps()
	q := r.URL.Query()
	if f := q.Get("lugar"); f != "" && d.CanPlace && r.Method == http.MethodGet {
		if d.Place = d.placeRow(f); d.Place != nil && q.Has("ambiente") {
			d.Place.FilePlace = placeOf(q) // back from the folder picker
		}
	}
}

// reopenPlace shows the modal again after a refusal, with what was typed.
func (d *pageData) reopenPlace(r *http.Request, err error) {
	if !strings.HasSuffix(r.URL.Path, "/lugar") {
		return
	}
	if d.Place = d.placeRow(r.PostFormValue("arquivo")); d.Place == nil {
		return
	}
	d.Place.FilePlace = placeOf(r.PostForm)
	var bad *PlaceErrors
	if errors.As(err, &bad) {
		d.Place.Bad, d.Error = *bad, ""
	}
}

func (s *Server) setPlace(host, base string) http.HandlerFunc {
	return s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.SetPlace == nil || !s.status().Configured {
			return "", errNotFound
		}
		files, err := validFiles([]string{r.PostFormValue("arquivo")})
		if err != nil {
			return "", err
		}
		at := placeOf(r.PostForm)
		if r.PostFormValue("acao") == "escolher" {
			s.pickFor(w, r, base, "arquivo", at, url.Values{"lugar": {files[0]}})
			return "", errAnswered
		}
		msg, err := s.SetPlace(files[0], at)
		if err == nil {
			openApp(r, at.App)
		}
		return msg, err
	})
}

// pickFor opens the folder picker from Criar arquivo or from Aplicação,
// ambiente e pasta, keeping what was typed for the way back.
func (s *Server) pickFor(w http.ResponseWriter, r *http.Request, base, kind string, at FilePlace, keep url.Values) {
	keep.Set("escolher", kind)
	keep.Set("projeto", projectKey(r.URL.Query()))
	keep.Set("aplicacao", at.App)
	keep.Set("ambiente", at.Tag)
	if at.Folder != "" {
		keep.Set("em", at.Folder)
		keep.Set("pasta-arquivo", at.Folder)
	}
	http.Redirect(w, r, base+"/projetos?"+keep.Encode()+"#seletor", http.StatusSeeOther)
}

// pickedFields go along in the picker, back to the form it was opened from.
var pickedFields = []string{"aplicacao", "ambiente", "nomes", "lugar"}

// fillFile sets the picker of the folder of a file: what goes along, the way
// back and why this folder cannot be chosen.
func (pv *pickerView) fillFile(s *Server, q url.Values) {
	keep := url.Values{}
	for _, k := range pickedFields {
		if q.Has(k) {
			keep.Set(k, q.Get(k))
		}
	}
	pv.Keep = template.URL("&" + keep.Encode())
	keep.Set("projeto", pv.Project)
	pv.Hash = "lugar"
	if pv.For == "criar" {
		keep.Set("criar", "1")
		pv.Hash = "criar"
	}
	pv.Back = template.URL(keep.Encode())
	pv.Fields = map[string]string{}
	for k := range keep {
		pv.Fields[k] = keep.Get(k)
	}
	if pv.Typed = q.Get("pasta-arquivo"); pv.Typed != "" {
		pv.Keep += template.URL("&" + url.Values{"pasta-arquivo": {pv.Typed}}.Encode())
	}
	if id, name := s.folderOwner(pv.Dir, pv.Project); id != "" {
		pv.Refuse = "Esta pasta já é de " + name + ". Escolha outra."
	} else if tooWide(pv.Dir) {
		pv.Refuse = sentenceOf(errTooWide.Error())
	} else if names := s.folderContains(pv.Dir, pv.Project); len(names) > 0 {
		pv.Refuse = sentenceOf(errContains(pv.Dir, names).Error())
	}
}

// pairs are the application and environment of each file of a project, with
// the name of the file; except leaves one out.
func (s *Server) pairs(id string) map[FilePlace]string {
	out := map[FilePlace]string{}
	if id == "" {
		return out
	}
	list, _, _ := s.index(s.status(), "")
	ps := s.regView().Projects
	for _, p := range list {
		if p.Missing || p.Tag == "" || projectOf(ps, toRow(p)) != id {
			continue
		}
		for _, rp := range ps {
			if rp.ID == id {
				out[FilePlace{App: rp.file(p.File).App, Tag: p.Tag}] = filepath.Base(p.Rel)
			}
		}
	}
	return out
}

// takenBy is the refusal of a repeated application and environment.
func takenBy(at FilePlace, project, file string) string {
	if at.App == "" {
		return "o ambiente " + at.Tag + " já é de " + file + " neste projeto; escolha outro"
	}
	return project + " já tem " + appTag(at.App, at.Tag) + "; escolha outra aplicação ou outro ambiente"
}
