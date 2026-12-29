package homepage

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Criar arquivo (doc 06 §60): the editor of a new file is served by the home
// itself, because nothing is released: the page starts empty, or with names
// that Projetos already shows. Editing the file later goes through the
// approval, as any other.

// ErrNoEnv: Proteger uma pasta found nothing to protect. The modal then
// offers to start from nothing.
var ErrNoEnv = errors.New("não há .env nem .env.example nesta pasta. Para começar do zero, crie o projeto no EnvGuard e, nele, use Novo, na aba Variáveis")

// NewFile is a file that Criar arquivo made; only names.
type NewFile struct {
	Rel     string // its place among the files without a project, or ""
	Name    string
	App     string
	Tag     string
	Project string
	Blank   []string // variables saved without a value
}

// said is the notice after the file was made.
func (f NewFile) said() string {
	msg := f.Name + " criado, já cifrado no cofre."
	if f.Project != "" {
		msg = "Arquivo criado em " + f.Project + ", já cifrado no cofre."
		if f.Tag != "" {
			msg = appTag(f.App, f.Tag) + " criado em " + f.Project + ", já cifrado no cofre."
		}
	}
	if len(f.Blank) > 0 {
		msg += " Ainda sem valor: " + strings.Join(f.Blank, ", ") + "."
	}
	return msg
}

// namesFrom is an environment whose names a new file can start with.
type namesFrom struct {
	File, Label string
	Count       int
}

// newFileView is the Criar arquivo modal.
type newFileView struct {
	Project *RegProject // nil: without a project
	FilePlace
	Bad  PlaceErrors
	From string
	Envs []namesFrom
}

// maxDrafts is how many new files can be open at once; the oldest closes.
const maxDrafts = 5

type draft struct {
	id     string
	stop   context.CancelFunc
	routes map[string]http.HandlerFunc
	home   string // where the page goes back to
	made   *NewFile
}

func (s *Server) canCreate(st Status) bool { return s.CreateFile != nil && st.Configured }

// createView fills the modal from what the project already has.
func (d *pageData) createView(tag string) *newFileView {
	v := &newFileView{FilePlace: FilePlace{Tag: tag}}
	used := map[string]bool{}
	if d.Proj != nil {
		if d.Proj.Project == nil {
			return nil
		}
		v.Project = d.Proj.Project
		for _, rw := range d.Proj.Rows {
			if rw.Missing || rw.Problem != "" {
				continue
			}
			used[rw.Tag] = true
			if n := rw.Total(); n > 0 {
				e := namesFrom{File: rw.File, Label: rw.Label(), Count: n}
				if rw.Tag == "" && rw.App == "" {
					e.Label = rw.Base
				}
				v.Envs = append(v.Envs, e)
				if rw.Default || v.From == "" {
					v.From = rw.File
				}
			}
		}
	}
	if tag == "" {
		for _, t := range []string{"dev", "hml", "prd"} {
			if !used[t] {
				v.Tag = t
				break
			}
		}
	}
	return v
}

// reopenCreate shows the modal again after a refusal, with what was typed.
func (d *pageData) reopenCreate(r *http.Request, err error) {
	if !strings.HasSuffix(r.URL.Path, "/criar") {
		return
	}
	v := d.createView("")
	if v == nil {
		return
	}
	v.FilePlace, v.From = placeOf(r.PostForm), r.PostFormValue("nomes")
	var bad *PlaceErrors
	if errors.As(err, &bad) {
		v.Bad, d.Error = *bad, ""
	}
	d.NewFile = v
}

// startDraft opens the editor of a new file and gives its address.
func (s *Server) startDraft(base, project string, in FilePlace, from string) (string, error) {
	id := newID()
	if id == "" {
		return "", errors.New("não foi possível abrir o editor; tente de novo")
	}
	d := &draft{id: id, routes: map[string]http.HandlerFunc{}}
	back := url.Values{"aba": {"arquivos"}}
	if project != "" {
		back = url.Values{"projeto": {project}, "aberta": {appKey(in.App)}}
	}
	d.home = base + "/projetos?" + back.Encode()
	ses, err := s.CreateFile(project, in, from, func(f NewFile) {
		s.mu.Lock()
		d.made = &f
		s.mu.Unlock()
	})
	if err != nil {
		return "", err
	}
	at := base + "/criando/" + id
	ses.Back = base + "/criado/" + id
	// The home does not close by itself while the person writes.
	ses.Deadline = func(t time.Time) {
		if e := s.expiresAt(); !e.IsZero() && e.Before(t.Add(time.Minute)) {
			s.SetExpires(t.Add(time.Minute))
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	d.stop = stop
	_, done, err := ses.Continue(ctx, nil, func(p string, h http.HandlerFunc) { d.routes[p] = h }, at)
	if err != nil {
		stop()
		return "", err
	}
	go func() { <-done; stop() }()
	s.mu.Lock()
	s.drafts = append(s.drafts, d)
	if len(s.drafts) > maxDrafts {
		s.drafts[0].stop()
		s.drafts = s.drafts[1:]
	}
	s.mu.Unlock()
	return at, nil
}

func (s *Server) draftOf(id string) *draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.drafts {
		if d.id == id {
			return d
		}
	}
	return nil
}

func (s *Server) createRoutes(mux *http.ServeMux, host, base string) {
	mux.HandleFunc(base+"/criar", s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if !s.canCreate(s.status()) {
			return "", errNotFound
		}
		project, from := r.PostFormValue("projeto-id"), r.PostFormValue("nomes")
		if project != "" && !s.knownProject(project) {
			return "", errors.New("esse projeto não existe mais")
		}
		if from != "" && !s.fileOfProject(project, from) {
			return "", errors.New("esse ambiente não é mais do projeto; escolha outro ou comece em branco")
		}
		in := placeOf(r.PostForm)
		if project == "" {
			in.App, in.Folder = "", ""
		} else if r.PostFormValue("acao") == "escolher" {
			s.pickFor(w, r, base, "criar", in, url.Values{"nomes": {from}})
			return "", errAnswered
		}
		at, err := s.startDraft(base, project, in, from)
		if err != nil {
			return "", err
		}
		http.Redirect(w, r, at, http.StatusSeeOther)
		return "", errAnswered
	}))
	mux.HandleFunc(base+"/criando/", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		id, rest, more := strings.Cut(strings.TrimPrefix(r.URL.Path, base+"/criando/"), "/")
		if more {
			rest = "/" + rest
		}
		if d := s.draftOf(id); d != nil {
			if h := d.routes[rest]; h != nil {
				h(w, r)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		http.Redirect(w, r, base+"/projetos", http.StatusSeeOther)
	})
	// The editor comes back here, whatever happened to the file.
	mux.HandleFunc(base+"/criado/", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		d := s.draftOf(strings.TrimPrefix(r.URL.Path, base+"/criado/"))
		if d == nil {
			http.Redirect(w, r, base+"/projetos", http.StatusSeeOther)
			return
		}
		s.mu.Lock()
		made := d.made
		d.made = nil
		s.mu.Unlock()
		if made == nil {
			http.Redirect(w, r, d.home, http.StatusSeeOther)
			return
		}
		target := d.home
		if k := s.putFlash(made.said()); k != "" {
			target += "&aviso=" + url.QueryEscape(k)
		}
		if made.Rel != "" && s.canOrganize(s.status()) {
			target += "&ligar=" + url.QueryEscape(made.Rel) + "#anexar"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	})
}

// fileOfProject says whether file is a protected file of the project.
func (s *Server) fileOfProject(project, file string) bool {
	if project == "" {
		return false
	}
	list, _, _ := s.index(s.status(), "")
	ps := s.regView().Projects
	for _, p := range list {
		if !p.Missing && p.File == file && projectOf(ps, toRow(p)) == project {
			return true
		}
	}
	return false
}

// startHere is where a folder without a .env starts from nothing: the project
// that has the folder or, without one, Novo projeto with it filled.
func (d *pageData) startHere(dir string) string {
	for _, p := range d.Reg.Projects {
		for _, f := range p.Folders {
			if f.Mine && !f.Own && f.Path == dir {
				return d.Base + "/projetos?" + url.Values{"projeto": {p.ID}, "criar": {"1"}}.Encode() + "#criar"
			}
		}
	}
	return d.Base + "/projetos?" + url.Values{"novo": {"1"}, "pasta": {dir}}.Encode() + "#novo-projeto"
}
