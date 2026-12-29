package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// OrganizeFile is a file waiting in "A organizar" (doc 06 §15.3): names and
// counts only.
type OrganizeFile struct {
	Rel   string // path inside the vault, a-organizar/<name>
	File  string // absolute path
	Name  string
	Tag   string
	Count int
}

// NameConflict is returned by OrganizeLink when the project already has a file
// with that name: the modal then offers another name or joining.
type NameConflict struct {
	Name            string
	Suggest         string
	Added, Replaced int
}

func (c *NameConflict) Error() string {
	return fmt.Sprintf("o projeto já tem %s", c.Name)
}

// linkFile is one file of the Anexar a um projeto modal.
type linkFile struct {
	OrganizeFile
	On             bool
	App            string
	AppErr, TagErr string
}

// linkView feeds the Anexar a um projeto modal (doc 06 §59): one project for
// all the files, existing or new. Fixed is the project whose page opened it:
// then the files are chosen in the modal.
type linkView struct {
	Files    []linkFile
	Fixed    *RegProject
	Projects []RegProject // registry projects, chosen by name (doc 06 §24)
	Project  string       // chosen project id, or "nova"
	Name     string       // name of a new project
	Folder   string       // its folder in this computer, optional
	Conflict *NameConflict
	// Each refusal under its own field.
	ProjErr, NameErr, DirErr string
}

// File is the file of the modal when there is only one, for its title.
func (v linkView) File() *linkFile {
	if v.Fixed == nil && len(v.Files) == 1 {
		return &v.Files[0]
	}
	return nil
}

// linkErrors are the refusals of the modal, each for its field.
type linkErrors struct {
	Project, Name, Folder string
	Apps, Tags            map[string]string // by file
}

func (e *linkErrors) Error() string { return "Confira os campos marcados." }

// tagView feeds the "Trocar tag" modal.
type tagView struct {
	File, Name, Tag, Suggest string
}

func (s *Server) canOrganize(st Status) bool {
	return s.Organize != nil && s.OrganizeLink != nil && st.Configured
}

// linkApp is the application typed for a file of the modal.
func linkApp(r *http.Request, rel string) string {
	if v := r.PostForm["app:"+rel]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// linkTag is the environment typed for a file of the modal.
func linkTag(r *http.Request, rel string) string {
	if v, ok := r.PostForm["tag:"+rel]; ok && len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return strings.TrimSpace(r.PostFormValue("tag"))
}

// organizeLink attaches the files of the modal to one project. Everything is
// checked first, so that a refusal leaves all of them as they were; a name
// already in the project, with a single file, reopens the modal with the
// choice between another name and joining.
func (s *Server) organizeLink(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if !s.canOrganize(s.status()) {
			return "", errNotFound
		}
		var rels []string
		for _, rel := range r.PostForm["arquivo"] {
			if !containsString(rels, rel) {
				rels = append(rels, rel)
			}
		}
		if len(rels) == 0 {
			return "", errors.New("marque pelo menos um arquivo")
		}
		bad := &linkErrors{Apps: map[string]string{}, Tags: map[string]string{}}
		project, name, dir := r.PostFormValue("projeto"), "", ""
		switch {
		case project == "":
			// Nothing comes chosen: a click must not pick the first project.
			bad.Project = "escolha o projeto, ou Projeto novo com o nome dele"
		case project == "nova":
			name, dir = strings.TrimSpace(r.PostFormValue("projeto-nome")), strings.TrimSpace(r.PostFormValue("pasta"))
			var nerr, derr error
			dir, nerr, derr = s.checkNewProject(name, dir)
			if nerr != nil {
				bad.Name = nerr.Error()
			}
			if derr != nil {
				bad.Folder = derr.Error()
			}
		case !s.knownProject(project):
			bad.Project = "esse projeto não existe mais; escolha outro"
		}
		taken := map[FilePlace]string{}
		if project != "nova" {
			taken = s.pairs(project)
		}
		places := map[string]FilePlace{}
		single := len(rels) == 1
		for _, rel := range rels {
			env, err := envfile.NormalizeTag(linkTag(r, rel))
			if err != nil {
				bad.Tags[rel] = err.Error()
			}
			app, aerr := envfile.NormalizeTag(linkApp(r, rel))
			if aerr != nil {
				bad.Apps[rel] = "use até 32 letras sem acento, números, - ou _"
			}
			if err != nil || aerr != nil {
				continue
			}
			at := FilePlace{App: app, Tag: env}
			places[rel] = at
			// Joining to the file of the same name keeps its environment.
			if other := taken[at]; env != "" && other != "" && !(single && app == "" && other == path.Base(rel)) {
				bad.Tags[rel] = takenBy(at, s.projectLabel(project, ""), other)
				continue
			}
			taken[at] = path.Base(rel)
		}
		if bad.Project+bad.Name+bad.Folder != "" || len(bad.Tags)+len(bad.Apps) > 0 {
			return "", bad
		}
		if project == "nova" {
			id, err := s.NewProject(name, dir)
			if err != nil {
				return "", err
			}
			// The project exists from here on: if a file does not go in, the
			// modal comes back with it chosen.
			project = id
			r.PostForm.Set("projeto", id)
		}
		if single {
			as, merge := "", false
			switch r.PostFormValue("conflito") {
			case "juntar":
				merge = true
			case "renomear":
				as = strings.TrimSpace(r.PostFormValue("nome"))
			}
			msg, err := s.OrganizeLink(rels[0], project, "", as, places[rels[0]], merge)
			if err != nil {
				return "", err
			}
			openApp(r, places[rels[0]].App)
			return s.withProjectName(msg), nil
		}
		ok, left := 0, []string{}
		for _, rel := range rels {
			_, err := s.OrganizeLink(rel, project, "", "", places[rel], false)
			var c *NameConflict
			if errors.As(err, &c) {
				// Another environment with the same file name: it goes in
				// with a number, as the environment is what tells them apart.
				_, err = s.OrganizeLink(rel, project, "", c.Suggest, places[rel], false)
			}
			if err != nil {
				left = append(left, path.Base(rel)+": "+err.Error())
				continue
			}
			ok++
		}
		if ok == 0 {
			return "", errors.New(strings.Join(left, "; "))
		}
		msg := plural(ok, "arquivo anexado", "arquivos anexados") + " a " + s.projectLabel(project, "") + "."
		if len(left) > 0 {
			msg += " Sem projeto ainda: " + strings.Join(left, "; ") + "."
		}
		return msg, nil
	})
}

// withProjectName shows the project by its name where a message ends with
// its place in the vault (local/<nome>, github.com/…): the user knows the
// project by the name (doc 06 §24).
func (s *Server) withProjectName(msg string) string {
	msg = strings.TrimSpace(msg)
	for _, p := range s.regView().Projects {
		if p.Entry != "" && p.Name != "" && strings.HasSuffix(msg, " "+p.Entry) {
			return strings.TrimSuffix(msg, p.Entry) + p.Name
		}
	}
	return msg
}

// renameView is the "Renomear" modal of a file (doc 06 §36.1): Typed is
// the new name, without .enc.
type renameView struct {
	File, Name, Typed string
}

func (s *Server) renameFile(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.RenameFile == nil || !s.status().Configured {
			return "", errNotFound
		}
		msg, err := s.RenameFile(r.PostFormValue("arquivo"), r.PostFormValue("nome"))
		if err != nil {
			return "", err
		}
		if msg == "" {
			msg = "O nome continua o mesmo."
		}
		return msg, nil
	})
}

func (s *Server) setTag(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.SetTag == nil || !s.status().Configured {
			return "", errNotFound
		}
		msg, err := s.SetTag(r.PostFormValue("arquivo"), r.PostFormValue("tag"))
		if err != nil {
			return "", err
		}
		if msg == "" {
			msg = "O ambiente continua o mesmo."
		}
		return msg, nil
	})
}

// fillOrganize sets the "A organizar" block and its modals on the Projetos page.
// After a failed POST the modal reopens with what was typed and the error.
// It also reopens the modal of a failed project action (fillRegistryModals).
func (s *Server) fillOrganize(d *pageData, r *http.Request, err error) {
	s.fillRegistryModals(d, r)
	st := s.status()
	if !s.canOrganize(st) {
		return
	}
	all := s.organized()
	// The search of the page also applies here (doc 06 §16.1). The page of a
	// project has only its files (§53).
	d.Organize = nil
	for _, f := range all {
		if d.Proj == nil && organizeMatches(f, d.Query, d.Filter) {
			d.Organize = append(d.Organize, f)
		}
	}
	q := r.URL.Query()
	want := q["ligar"]
	fixed := q.Get("anexar") == "arquivos" && d.Proj != nil && d.Proj.Project != nil
	post := r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/organizar/ligar") && d.Error != ""
	if post {
		want, fixed = r.PostForm["arquivo"], r.PostFormValue("fixo") == "1"
	}
	if len(want) == 0 && !fixed {
		return
	}
	v := &linkView{Projects: s.regView().Projects}
	if fixed {
		id := d.ProjKey
		if post {
			id = r.PostFormValue("projeto")
		}
		if v.Fixed = s.regProject(id); v.Fixed == nil {
			return
		}
	}
	var bad *linkErrors
	errors.As(err, &bad)
	for _, f := range all {
		on := containsString(want, f.Rel)
		if !on && !fixed {
			continue
		}
		lf := linkFile{OrganizeFile: f, On: on}
		if post {
			lf.Tag, lf.App = linkTag(r, f.Rel), linkApp(r, f.Rel)
			if bad != nil {
				lf.TagErr, lf.AppErr = bad.Tags[f.Rel], bad.Apps[f.Rel]
			}
		}
		v.Files = append(v.Files, lf)
	}
	if len(v.Files) == 0 && !fixed {
		return
	}
	if post {
		v.Project = r.PostFormValue("projeto")
		v.Name = strings.TrimSpace(r.PostFormValue("projeto-nome"))
		v.Folder = strings.TrimSpace(r.PostFormValue("pasta"))
		if bad != nil {
			v.ProjErr, v.NameErr, v.DirErr = bad.Project, bad.Name, bad.Folder
		}
		var c *NameConflict
		if errors.As(err, &c) {
			v.Conflict = c
			d.Error = ""
		}
	}
	d.Link = v
}

// organizeMatches applies the search and the filter of the page to a file of
// "A organizar": the name or the tag contains the search.
func organizeMatches(f OrganizeFile, query, filter string) bool {
	if filter == "aviso" {
		return false
	}
	q := strings.ToLower(strings.TrimSpace(query))
	return q == "" || strings.Contains(strings.ToLower(f.Name), q) || strings.Contains(strings.ToLower(f.Tag), q)
}

// knownProject says whether id is a project of the registry shown here.
func (s *Server) knownProject(id string) bool {
	if s.Registry == nil {
		return false
	}
	for _, p := range s.Registry().Projects {
		if p.ID == id {
			return true
		}
	}
	return false
}
