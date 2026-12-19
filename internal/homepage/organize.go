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
		project, dir := r.PostFormValue("projeto"), strings.TrimSpace(r.PostFormValue("pasta"))
		if project == "nova" {
			project = ""
		} else if project != "" {
			if !s.knownProject(project) {
				return "", errors.New("esse projeto não existe mais; escolha outro")
			}
			dir = ""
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
			msg = "A tag continua a mesma."
		}
		return msg, nil
	})
}

// fillOrganize sets the "A organizar" block and its modals on the Projetos page.
// After a failed POST the modal reopens with what was typed and the error.
func (s *Server) fillOrganize(d *pageData, r *http.Request, err error) {
	st := s.status()
	if !s.canOrganize(st) {
		return
	}
	d.Organize = s.Organize()
	q := r.URL.Query()
	want := q.Get("ligar")
	post := r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/organizar/ligar") && d.Error != ""
	if post {
		want = r.PostFormValue("arquivo")
	}
	if want == "" {
		return
	}
	for _, f := range d.Organize {
		if f.Rel != want {
			continue
		}
		v := &linkView{File: f, Tag: f.Tag, Folders: s.folders()}
		if s.Registry != nil {
			v.Projects = s.Registry().Projects
		}
		if len(v.Projects) > 0 {
			v.Project = v.Projects[0].ID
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
