package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// Projetos, Arquivos e Chaves SSH (doc 06 §59): a project is a record with a
// name; files and SSH keys are attached to it, any number or none, and its
// folder in this computer is optional.

// newProjView is the Novo projeto modal: what was typed and each refusal
// under its own field.
type newProjView struct {
	Name, Dir       string
	NameErr, DirErr string
}

// newProjErrors are the refusals of Novo projeto.
type newProjErrors struct{ name, dir error }

func (e *newProjErrors) Error() string { return "Confira os campos marcados." }

// fileLine is one file of the Arquivos tab. Rel is set for the ones without a
// project, which can be marked.
type fileLine struct {
	Rel, File, Name, Tag string
	Count                int
	Project, URL         string
	Missing              bool
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// checkNewProject checks the name and the optional folder of a new project;
// it gives the folder, cleaned.
func (s *Server) checkNewProject(name, dir string) (string, error, error) {
	nerr := s.checkProjectName("", name)
	if name == "" {
		nerr = errors.New("escreva o nome do projeto")
	}
	if dir == "" {
		return "", nerr, nil
	}
	d, derr := s.newProjectDir(dir)
	return d, nerr, derr
}

func (s *Server) attachRoutes(mux *http.ServeMux, host, base string) {
	ready := func(ok bool) error {
		if !ok || !s.status().Configured {
			return errNotFound
		}
		return nil
	}
	mux.HandleFunc(base+"/projeto/novo", s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if err := ready(s.NewProject != nil); err != nil {
			return "", err
		}
		name, dir := strings.TrimSpace(r.PostFormValue("nome")), strings.TrimSpace(r.PostFormValue("pasta"))
		if r.PostFormValue("acao") == "escolher" {
			v := url.Values{"escolher": {"novo"}, "nome": {name}}
			http.Redirect(w, r, base+"/projetos?"+v.Encode()+"#seletor", http.StatusSeeOther)
			return "", errAnswered
		}
		d, nerr, derr := s.checkNewProject(name, dir)
		if nerr != nil || derr != nil {
			return "", &newProjErrors{nerr, derr}
		}
		id, err := s.NewProject(name, d)
		if err != nil {
			return "", &newProjErrors{name: err}
		}
		s.redirectTo(w, r, base+"/projetos?"+url.Values{"projeto": {id}}.Encode(), name+" criado. Crie ou anexe os arquivos dele, quando quiser.")
		return "", errAnswered
	}))
	mux.HandleFunc(base+"/projeto/conferir", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if err := ready(s.ConfirmProject != nil); err != nil {
			return "", err
		}
		return s.ConfirmProject(r.PostFormValue("projeto"))
	}))
	mux.HandleFunc(base+"/projeto/chaves", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if err := ready(s.ProjectKeys != nil); err != nil {
			return "", err
		}
		add, drop := r.PostForm["chave"], r.PostFormValue("tirar")
		if len(add) == 0 && drop == "" {
			return "", errors.New("marque pelo menos uma chave")
		}
		return s.ProjectKeys(r.PostFormValue("projeto"), add, drop)
	}))
	mux.HandleFunc(base+"/projeto/desanexar", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if err := ready(s.DetachFile != nil); err != nil {
			return "", err
		}
		files, err := validFiles([]string{r.PostFormValue("desanexar")})
		if err != nil {
			return "", err
		}
		return s.DetachFile(files[0])
	}))
}

// redirectTo goes to a page of the home with a notice.
func (s *Server) redirectTo(w http.ResponseWriter, r *http.Request, target, msg string) {
	if k := s.putFlash(msg); k != "" {
		target += "&aviso=" + url.QueryEscape(k)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// fillAttach sets what §59 adds to the Projetos page: the files of the
// Arquivos tab, Novo projeto and the SSH keys of the project shown.
func (s *Server) fillAttach(d *pageData, r *http.Request) {
	st := s.status()
	d.CanNewProj = s.NewProject != nil && st.Configured
	d.CanKeys = s.ProjectKeys != nil && s.SSH != nil && st.Configured
	d.CanDetach = s.DetachFile != nil && st.Configured
	d.CanCreate = s.canCreate(st)
	if d.CanCreate && r.Method == http.MethodGet && r.URL.Query().Get("criar") != "" {
		q := r.URL.Query()
		if d.NewFile = d.createView(""); d.NewFile != nil && q.Has("ambiente") {
			d.NewFile.FilePlace, d.NewFile.From = placeOf(q), q.Get("nomes") // back from the folder picker
		}
	}
	if q := r.URL.Query(); d.CanNewProj && r.Method == http.MethodGet && q.Get("novo") != "" {
		d.NewProj = &newProjView{Name: q.Get("nome"), Dir: q.Get("pasta")}
	}
	if d.Tab == "arquivos" {
		for _, f := range d.Organize {
			d.Lines = append(d.Lines, fileLine{Rel: f.Rel, File: f.File, Name: f.Name, Tag: f.Tag, Count: f.Count})
		}
		var in []fileLine
		for _, g := range d.Groups {
			for _, rw := range g.Rows {
				name := g.Name
				if g.NoFolder {
					name = rw.Name
				}
				in = append(in, fileLine{File: rw.File, Name: rw.Base, Tag: rw.Tag, Count: rw.Total(), Project: rw.inProject(name), URL: d.OpenURL(g), Missing: rw.Missing})
			}
		}
		sort.SliceStable(in, func(i, j int) bool { return strings.ToLower(in[i].Project) < strings.ToLower(in[j].Project) })
		d.Lines = append(d.Lines, in...)
	}
	if d.HasSafe && d.Proj != nil && d.Proj.Project != nil {
		for _, f := range s.Safe.List() {
			if containsString(d.Proj.Project.Safe, f.ID) {
				d.ProjSafe = append(d.ProjSafe, f)
			} else {
				d.FreeSafe = append(d.FreeSafe, f)
			}
		}
	}
	if d.CanKeys && d.Proj != nil && d.Proj.Project != nil {
		for _, k := range s.SSH.View().Keys {
			if containsString(d.Proj.Project.Keys, k.ID) {
				d.ProjKeys = append(d.ProjKeys, k)
			} else {
				d.FreeKeys = append(d.FreeKeys, k)
			}
		}
	}
}

// reopenNew shows Novo projeto again after a refusal, with what was typed.
func (d *pageData) reopenNew(r *http.Request, err error) {
	var bad *newProjErrors
	if errors.As(err, &bad) {
		d.NewProj = &newProjView{Name: r.PostFormValue("nome"), Dir: r.PostFormValue("pasta"), NameErr: errText(bad.name), DirErr: errText(bad.dir)}
		d.Error = ""
	}
}

// keyProjects writes, on each key of the Chaves SSH tab, its projects.
func (d *pageData) keyProjects(ps []RegProject) {
	if d.SSH == nil {
		return
	}
	for i := range d.SSH.Keys {
		k := &d.SSH.Keys[i]
		for _, p := range ps {
			if containsString(p.Keys, k.ID) {
				k.Projects = append(k.Projects, KeyProject{ID: p.ID, Name: p.Name})
			}
		}
	}
}

// renameLoose renames a file without a project; it gives its new place.
func (s *Server) renameLoose(rel, name string) (string, error) {
	for _, f := range s.Organize() {
		if f.Rel != rel {
			continue
		}
		if _, err := s.RenameFile(f.File, name); err != nil {
			return "", err
		}
		return strings.TrimSuffix(rel, f.Name) + strings.TrimSuffix(name, ".enc") + ".enc", nil
	}
	return "", errors.New("o arquivo não está mais na lista")
}

// Attached is what a project has, for the list.
func (g group) Attached() string {
	files, keys := 0, 0
	for _, rw := range g.Rows {
		if !rw.Missing {
			files++
		}
	}
	if g.Project != nil {
		keys = len(g.Project.Keys)
	}
	var parts []string
	if g.Project != nil {
		if n := len(g.Project.Apps()); n > 0 {
			parts = append(parts, plural(n, "aplicação", "aplicações"))
		}
	}
	if files > 0 {
		parts = append(parts, plural(files, "arquivo", "arquivos"))
	}
	if g.Project != nil && len(g.Project.Safe) > 0 {
		parts = append(parts, plural(len(g.Project.Safe), "arquivo seguro", "arquivos seguros"))
	}
	if keys > 0 {
		parts = append(parts, plural(keys, "chave SSH", "chaves SSH"))
	}
	if len(parts) == 0 {
		return "nada anexado"
	}
	return strings.Join(parts, " · ")
}

// NameCommand is the command that uses the file by the project's name, from
// any folder; "" when the name, the application and the environment are not
// enough.
func (g group) NameCommand(rw row) string {
	if g.Project == nil || g.Project.Slug == "" || rw.Missing || rw.Problem != "" {
		return ""
	}
	same := 0
	for _, o := range g.Rows {
		if !o.Missing && o.Tag == rw.Tag && o.App != rw.App {
			same++
		}
	}
	if rw.App == "" && same > 0 && !rw.Default {
		return ""
	}
	return byName(g.Project.Slug, FilePlace{App: rw.App, Tag: rw.Tag}, rw.Default)
}

func byName(slug string, at FilePlace, isDefault bool) string {
	if at.App != "" {
		slug += "/" + at.App
	}
	switch {
	case at.Tag != "" && at.App != "":
		return fmt.Sprintf("%s run %s:%s -- npm start", instance.Command(), slug, at.Tag)
	case isDefault || at.App != "":
		return fmt.Sprintf("%s run %s -- npm start", instance.Command(), slug)
	case at.Tag != "":
		return fmt.Sprintf("%s run %s:%s -- npm start", instance.Command(), slug, at.Tag)
	}
	return ""
}

func (s *Server) nameCommand(id string, at FilePlace, isDefault bool) string {
	if p := s.regProject(id); p != nil && p.Slug != "" {
		return strings.Replace(byName(p.Slug, at, isDefault), "npm start", "<comando>", 1)
	}
	return ""
}

// inProject names the project of a file with its application: "Loja · api".
func (rw row) inProject(project string) string {
	if rw.App == "" {
		return project
	}
	return project + " · " + rw.App
}

// AnyCommand is Command by the project's name, shown next to the one of the
// folder.
func (g group) AnyCommand() string {
	if g.Project == nil || !g.Project.Here {
		return ""
	}
	first := ""
	for _, rw := range g.Rows {
		if c := g.NameCommand(rw); c != "" && rw.Default {
			return c
		} else if first == "" {
			first = c
		}
	}
	return first
}
