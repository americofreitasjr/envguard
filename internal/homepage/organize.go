package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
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

// linkView feeds the "Ligar a um projeto" modal.
type linkView struct {
	File     OrganizeFile
	Projects []RegProject // registry projects, chosen by name (doc 06 §24)
	Project  string       // chosen project id; "" with a folder for a new one
	Folder   string
	Tag      string
	Conflict *NameConflict
	Folders  []string
}

// tagView feeds the "Trocar tag" modal.
type tagView struct {
	File, Name, Tag, Suggest string
}

func (s *Server) canOrganize(st Status) bool {
	return s.Organize != nil && s.OrganizeLink != nil && st.Configured
}

// organizeLink runs "Ligar" of the modal; a name conflict reopens the modal
// with the choice between another name and joining.
func (s *Server) organizeLink(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if !s.canOrganize(s.status()) {
			return "", errNotFound
		}
		rel := r.PostFormValue("arquivo")
		project, dir := r.PostFormValue("projeto"), expandHome(strings.TrimSpace(r.PostFormValue("pasta")))
		// Nothing comes chosen (a click on Ligar must not pick the first
		// project): the choice is required.
		if project == "" && s.hasProjects() {
			return "", errors.New("escolha o projeto, ou Projeto novo com a pasta dele")
		}
		if project == "nova" && dir == "" {
			return "", errors.New("escreva a pasta do projeto novo")
		}
		if project == "nova" {
			project = ""
		} else if project != "" {
			if !s.knownProject(project) {
				return "", errors.New("esse projeto não existe mais; escolha outro")
			}
			dir = ""
		}
		if project == "" && dir != "" {
			d, err := s.newProjectDir(dir)
			if err != nil {
				return "", err
			}
			dir = d
		}
		tag := r.PostFormValue("tag")
		name, merge := "", false
		switch r.PostFormValue("conflito") {
		case "juntar":
			merge = true
		case "renomear":
			name = strings.TrimSpace(r.PostFormValue("nome"))
		}
		msg, err := s.OrganizeLink(rel, project, dir, name, tag, merge)
		if err != nil {
			return "", err
		}
		return s.withProjectName(msg), nil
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
	all := s.Organize()
	// The search and the filters of the page also apply to "A organizar"
	// (doc 06 §16.1): its files have no warning, so "Com aviso" hides them.
	d.Organize = nil
	for _, f := range all {
		// The page of a project has only its files (doc 06 §53).
		if d.Proj == nil && organizeMatches(f, d.Query, d.Filter) {
			d.Organize = append(d.Organize, f)
		}
	}
	q := r.URL.Query()
	want := q.Get("ligar")
	post := r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/organizar/ligar") && d.Error != ""
	if post {
		want = r.PostFormValue("arquivo")
	}
	if want == "" {
		return
	}
	for _, f := range all {
		if f.Rel != want {
			continue
		}
		v := &linkView{File: f, Tag: f.Tag, Folders: s.folders()}
		if s.Registry != nil {
			v.Projects = s.Registry().Projects
		}
		if post {
			v.Project = r.PostFormValue("projeto")
			v.Folder = strings.TrimSpace(r.PostFormValue("pasta"))
			v.Tag = r.PostFormValue("tag")
			var c *NameConflict
			if errors.As(err, &c) {
				v.Conflict = c
				d.Error = ""
			}
		}
		d.Link = v
		return
	}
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
