package homepage

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/safefiles"
)

// Segredos → Arquivos seguros (doc 06 §62): files of any type, only by name,
// size and date. The content never shows on a page: it is only downloaded, on
// the page that follows the approval.

const safePage = "/seguros"

// SafeFile is one secure file.
type SafeFile struct {
	ID, Name, Size, Sent string
	NoAccess             bool // this computer does not open it
	Projects             []KeyProject
}

// Line is what goes under the name: "4,2 KB · enviado em 28/12".
func (f SafeFile) Line() string {
	if f.Sent == "" {
		return f.Size
	}
	return f.Size + " · enviado em " + f.Sent
}

// SafeActions are what the page asks of the program. Those with a Window ask
// an approval.
type SafeActions struct {
	List func() []SafeFile
	// Store encrypts data and keeps it; it gives the id and the name kept.
	Store       func(name string, data []byte) (id, kept string, err error)
	Rename      func(id, name string) (string, error)
	SetProjects func(id string, projects []string) (string, error)
	// Attach puts files in projects, after they were sent.
	Attach func(ids, projects []string) error
	// ProjectFiles attaches files to a project, or takes one out (drop).
	ProjectFiles func(project string, add []string, drop string) (string, error)
	// Download gives the name when the file was downloaded.
	Download func(w *Window, id string) (name, msg string, err error)
	// Replace wipes data.
	Replace func(w *Window, id string, data []byte) (string, error)
	Delete  func(w *Window, id string) (string, error)
}

// safeModal is the open modal of the page.
type safeModal struct {
	Kind  string // "enviar", "substituir", "renomear", "projetos", "excluir"
	File  SafeFile
	Name  string
	Error string
	On    []string // the projects marked
}

func (m *safeModal) Marked(id string) bool { return containsString(m.On, id) }

// safeSent is the end of an upload.
type safeSent struct {
	ID        string
	OK        int
	Lines     []string
	Originals []originalView
	Stored    int
}

func (s *Server) safeOn() bool { return s.Safe != nil && s.status().Configured }

func (s *Server) safeRoutes(mux *http.ServeMux, host, base string) {
	if s.Safe == nil {
		return
	}
	x := s.Safe
	val := func(r *http.Request, k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	post := func(path string, fn func(w http.ResponseWriter, r *http.Request) (string, error)) {
		mux.HandleFunc(base+safePage+path, s.tabAction(host, base, safePage, func(w http.ResponseWriter, r *http.Request) (string, error) {
			if !s.safeOn() {
				return "", errNotFound
			}
			return fn(w, r)
		}))
	}
	mux.HandleFunc(base+safePage+"/enviar", s.safeReceive(host, base))
	mux.HandleFunc(base+safePage+"/substituir", s.safeReplace(host, base))
	post("/apagar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		msg, err := s.removeOriginal(r)
		if err != nil {
			return "", err
		}
		s.redirectTo(w, r, withQuery(base+s.tabBack(r, safePage), "enviado", r.URL.Query().Get("envio")), msg)
		return "", errAnswered
	})
	post("/renomear", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		return x.Rename(val(r, "id"), val(r, "nome"))
	})
	post("/projetos", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		return x.SetProjects(val(r, "id"), r.PostForm["projeto"])
	})
	post("/excluir", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id := val(r, "id")
		return s.lend(r.Context(), w, base, s.tabBack(r, safePage), "A aprovação para excluir abriu numa nova janela.", opKind{what: "excluir o arquivo seguro"}, func(win *Window) (string, error) { return x.Delete(win, id) })
	})
	post("/baixar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id := val(r, "id")
		return s.lend(r.Context(), w, base, s.tabBack(r, safePage), "A aprovação para baixar abriu numa nova janela.", opKind{what: "baixar o arquivo seguro", cont: true, kind: "exportar"}, func(win *Window) (string, error) {
			name, msg, err := x.Download(win, id)
			if name != "" && err == nil {
				s.mu.Lock()
				s.safeGot, msg = name, ""
				s.mu.Unlock()
			}
			return msg, err
		})
	})
	mux.HandleFunc(base+"/projeto/seguros", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if !s.safeOn() {
			return "", errNotFound
		}
		add, drop := r.PostForm["seguro"], r.PostFormValue("tirar")
		if len(add) == 0 && drop == "" {
			return "", errors.New("marque pelo menos um arquivo")
		}
		return x.ProjectFiles(r.PostFormValue("projeto"), add, drop)
	}))
}

// safeForm starts a form with files: like receive, the content is read part by
// part, only into memory, and nothing before the anti-CSRF field. It answers
// by itself when it gives nil.
func (s *Server) safeForm(host string, files int, w http.ResponseWriter, r *http.Request) *multipart.Reader {
	if !s.safeOn() {
		setHeaders(w)
		w.WriteHeader(http.StatusNotFound)
		return nil
	}
	return s.fileForm(host, int64(files)*(safefiles.MaxSize+1<<10)+128<<10, w, r)
}

// fileForm is safeForm for any page: at most size bytes in all.
func (s *Server) fileForm(host string, size int64, w http.ResponseWriter, r *http.Request) *multipart.Reader {
	setHeaders(w)
	bad := func(code int) *multipart.Reader { w.WriteHeader(code); return nil }
	switch {
	case r.Method != http.MethodPost:
		return bad(http.StatusMethodNotAllowed)
	case r.Host != host:
		return bad(http.StatusForbidden)
	}
	r.Body = http.MaxBytesReader(w, r.Body, size)
	mr, err := r.MultipartReader()
	if err != nil {
		return bad(http.StatusBadRequest)
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "csrf" {
		return bad(http.StatusForbidden)
	}
	got, _ := io.ReadAll(io.LimitReader(part, 256))
	if len(got) != len(s.csrf) || subtle.ConstantTimeCompare(got, []byte(s.csrf)) != 1 {
		return bad(http.StatusForbidden)
	}
	return mr
}

// readSafe reads one file; the caller wipes it.
func readSafe(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, safefiles.MaxSize+1))
	if err != nil {
		wipe(data)
		return nil, errors.New("o envio foi interrompido")
	}
	if len(data) > safefiles.MaxSize {
		wipe(data)
		return nil, safefiles.ErrTooBig
	}
	return data, nil
}

// safeShow answers with the page and a modal open.
func (s *Server) safeShow(w http.ResponseWriter, r *http.Request, base string, m *safeModal) {
	d := s.build(r, base, s.tabPage(r, safePage), time.Time{})
	d.SafeOpen = m
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if m.Error != "" {
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = pageTmpl.Execute(w, d)
}

// safeReceive is Enviar arquivo seguro: each file is encrypted as it arrives.
// One refused does not stop the others.
func (s *Server) safeReceive(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mr := s.safeForm(host, maxUploadFiles, w, r)
		if mr == nil {
			return
		}
		var ids, projects, lines []string
		if p := s.inTab(r, partSafe); p != nil { // sent from its page: it stays there
			projects = []string{p.ID}
		}
		var originals []original
		cut := ""
		for n := 0; cut == ""; {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				cut = "O envio foi interrompido."
				break
			}
			if part.FormName() == "projeto" {
				b, _ := io.ReadAll(io.LimitReader(part, 64))
				if !containsString(projects, string(b)) {
					projects = append(projects, string(b))
				}
				continue
			}
			if part.FormName() != "arquivo" || part.FileName() == "" {
				continue
			}
			if n++; n > maxUploadFiles {
				cut = fmt.Sprintf("No máximo %d arquivos por envio: os outros ficaram de fora.", maxUploadFiles)
				break
			}
			name := cleanName(part.FileName())
			data, err := readSafe(part)
			if err == nil {
				var id, kept string
				if id, kept, err = s.Safe.Store(name, data); err == nil {
					ids = append(ids, id)
					originals = append(originals, original{name: name, size: int64(len(data)), sum: sha256.Sum256(data)})
					line := "✓ " + kept
					if kept != name {
						line += ", porque já havia " + name
					}
					lines = append(lines, line)
				}
				wipe(data)
			}
			if err != nil {
				lines = append(lines, "✕ "+name+" não foi guardado: "+strings.TrimSuffix(err.Error(), "."))
			}
		}
		if len(ids) == 0 {
			msg := cut
			if len(lines) > 0 {
				msg = strings.TrimPrefix(strings.Join(lines, "; "), "✕ ") + "."
			}
			if msg == "" {
				msg = "Escolha pelo menos um arquivo."
			}
			s.safeShow(w, r, base, &safeModal{Kind: "enviar", On: projects, Error: msg})
			return
		}
		if cut != "" {
			lines = append(lines, cut)
		}
		if len(projects) > 0 {
			if err := s.Safe.Attach(ids, projects); err != nil {
				lines = append(lines, "Ficaram sem projeto: "+err.Error())
			}
		}
		id := s.hold(nil)
		s.mu.Lock()
		if p := s.uploads[id]; p != nil {
			p.done, p.ok, p.originals = lines, len(ids), originals
		}
		s.mu.Unlock()
		http.Redirect(w, r, withQuery(base+s.tabBack(r, safePage), "enviado", id), http.StatusSeeOther)
	}
}

// safeReplace is Substituir: the new content is encrypted before the approval.
func (s *Server) safeReplace(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mr := s.safeForm(host, 1, w, r)
		if mr == nil {
			return
		}
		id := ""
		var data []byte
		var err error
		for data == nil && err == nil {
			var part *multipart.Part
			if part, err = mr.NextPart(); err != nil {
				err = errors.New("escolha o arquivo novo")
				break
			}
			switch {
			case part.FormName() == "id":
				b, _ := io.ReadAll(io.LimitReader(part, 64))
				id = string(b)
			case part.FormName() == "arquivo" && part.FileName() != "":
				if data, err = readSafe(part); err == nil && len(data) == 0 {
					err = errors.New("o arquivo escolhido está vazio")
				}
			}
		}
		msg := ""
		if err == nil {
			msg, err = s.lend(r.Context(), w, base, s.tabBack(r, safePage), "A aprovação para substituir abriu numa nova janela.", opKind{what: "substituir o arquivo seguro"}, func(win *Window) (string, error) { return s.Safe.Replace(win, id, data) })
			switch {
			case errors.Is(err, errAnswered):
				return
			case err == nil:
				s.redirectAfter(w, r, base, s.tabPage(r, safePage), msg)
				return
			}
		}
		m := &safeModal{Kind: "substituir", Error: sentenceOf(err.Error())}
		for _, f := range s.safeList() {
			if f.ID == id {
				m.File = f
			}
		}
		if m.File.ID == "" {
			d := s.build(r, base, s.tabPage(r, safePage), time.Time{})
			d.Error = m.Error
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_ = pageTmpl.Execute(w, d)
			return
		}
		s.safeShow(w, r, base, m)
	}
}

// safeFiles are the files, each with its projects.
func (s *Server) safeFiles() []SafeFile {
	list := s.safeList()
	ps := s.regView().Projects
	for i := range list {
		for _, p := range ps {
			if containsString(p.Safe, list[i].ID) {
				list[i].Projects = append(list[i].Projects, KeyProject{ID: p.ID, Name: p.Name})
			}
		}
	}
	return list
}

// fillSafe is Segredos → Arquivos seguros.
func (s *Server) fillSafe(d *pageData, r *http.Request) {
	d.Page, d.Title = "seguros", "Arquivos seguros"
	if !d.HasSafe {
		return
	}
	d.Reg = s.regView()
	d.fillTab(r)
	s.showSafe(d, r)
	files, missing := s.countFiles(d.Status)
	s.fillSecrets(d, files, missing)
}

// showSafe sets the list and, by the address, the open modal, in Segredos and
// in the page of a project.
func (s *Server) showSafe(d *pageData, r *http.Request) {
	all := s.safeFiles()
	for _, f := range all {
		if len(f.Projects) == 0 {
			d.Loose++
		}
		if d.shows(f.Projects, f.Name) {
			d.SafeFiles = append(d.SafeFiles, f)
		}
	}
	if r == nil || r.Method != http.MethodGet {
		return
	}
	q := r.URL.Query()
	if id := q.Get("enviado"); id != "" {
		if p := s.claim(id); p != nil {
			if p.done != nil {
				d.SafeSent = &safeSent{ID: id, OK: p.ok, Lines: p.done, Originals: s.findOriginals(p.originals)}
				for _, o := range p.originals {
					if !o.gone {
						d.SafeSent.Stored++
					}
				}
			}
			s.put(p)
		}
	}
	if q.Has("enviar") {
		d.SafeOpen = &safeModal{Kind: "enviar", On: q["projeto"]}
	}
	for _, kind := range []string{"substituir", "renomear", "projetos", "excluir"} {
		if id := q.Get(kind); id != "" {
			d.openSafe(all, kind, id)
		}
	}
}

func (d *pageData) openSafe(all []SafeFile, kind, id string) {
	for _, f := range all {
		if f.ID != id {
			continue
		}
		d.SafeOpen = &safeModal{Kind: kind, File: f, Name: f.Name}
		for _, p := range f.Projects {
			d.SafeOpen.On = append(d.SafeOpen.On, p.ID)
		}
	}
}

// safeRefill opens again the modal of an action that was refused.
func (s *Server) safeRefill(d *pageData, r *http.Request) {
	kind, ok := strings.CutPrefix(r.URL.Path, d.Base+safePage+"/")
	if !ok || kind != "renomear" && kind != "projetos" {
		return
	}
	if d.openSafe(s.safeFiles(), kind, r.PostFormValue("id")); d.SafeOpen != nil {
		d.SafeOpen.Error, d.Error = sentenceOf(d.Error), ""
		if kind == "renomear" {
			d.SafeOpen.Name = r.PostFormValue("nome")
		} else {
			d.SafeOpen.On = r.PostForm["projeto"]
		}
	}
}
