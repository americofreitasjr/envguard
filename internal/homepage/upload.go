package homepage

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/logpage"
)

// Enviar arquivos (doc 06 §14, §15.2, R27). The files are read from the
// request as a stream, part by part, never through ParseMultipartForm (which
// spills big parts to temporary files), and encrypted into "A organizar" in
// the same request; then the bytes are overwritten. What waits for the next
// screen is only names, counts and tags. Pages never show variables.

const (
	maxUploadFiles = 20
	maxUploadSize  = 256 << 10
	maxPending     = 4
)

// uploadTTL is how long the "Conferir" screen of an upload stays available.
var uploadTTL = 10 * time.Minute

type upFile struct {
	Name   string
	data   []byte
	Count  int
	Err    string // not a valid .env, or not stored: left out
	Rel    string // where it was stored, a-organizar/<name>.enc
	Tag    string
	Dir    string
	DirErr string
	// Default marks the file as the folder's default (doc 06 §22.2).
	Default bool
}

type pendingUpload struct {
	id       string
	files    []*upFile
	deadline time.Time
	timer    *time.Timer
	done     []string // after Guardar: one line per file, shown once
	ok, left int
}

// uploadView feeds the "Conferir" and "Feito" screens.
type uploadView struct {
	ID       string
	Rows     []upFile
	Valid    int
	Folders  []string
	Done     []string
	OK, Left int
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func (p *pendingUpload) wipe() {
	for _, f := range p.files {
		wipe(f.data)
		f.data = nil
	}
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	if len(name) > 120 {
		name = name[:120]
	}
	return name
}

func newUpFile(name string, data []byte) *upFile {
	f := &upFile{Name: cleanName(name), data: data}
	plain, err := envfile.ParsePlain(data)
	if err != nil {
		f.Err = "não é um .env válido (" + err.Error() + ")"
	} else if f.Count = len(plain.Vars()); f.Count == 0 {
		f.Err = "nenhuma variável"
	}
	if f.Err != "" {
		wipe(f.data)
		f.data = nil
	}
	return f
}

// hold keeps a new upload in memory and returns its id.
func (s *Server) hold(files []*upFile) string {
	p := &pendingUpload{id: newID(), files: files, deadline: time.Now().Add(uploadTTL)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uploads == nil {
		s.uploads = map[string]*pendingUpload{}
	}
	for len(s.uploads) >= maxPending { // the oldest goes first
		var old *pendingUpload
		for _, q := range s.uploads {
			if old == nil || q.deadline.Before(old.deadline) {
				old = q
			}
		}
		s.dropLocked(old.id)
	}
	s.putLocked(p)
	return p.id
}

func (s *Server) putLocked(p *pendingUpload) {
	left := time.Until(p.deadline)
	if left <= 0 {
		p.wipe()
		return
	}
	s.uploads[p.id] = p
	id := p.id
	p.timer = time.AfterFunc(left, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if q := s.uploads[id]; q == p {
			s.dropLocked(id)
		}
	})
}

func (s *Server) dropLocked(id string) {
	if p := s.uploads[id]; p != nil {
		if p.timer != nil {
			p.timer.Stop()
		}
		p.wipe()
		delete(s.uploads, id)
	}
}

// claim takes an upload out of the map, so that no timer touches it while the
// request works on it. put gives it back with what is left of its 10 minutes.
func (s *Server) claim(id string) *pendingUpload {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.uploads[id]
	if p == nil {
		return nil
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	delete(s.uploads, id)
	return p
}

func (s *Server) put(p *pendingUpload) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uploads == nil {
		s.uploads = map[string]*pendingUpload{}
	}
	s.putLocked(p)
}

// dropAll discards every upload (the home is closing).
func (s *Server) dropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.uploads {
		s.dropLocked(id)
	}
}

var errUploadGone = errors.New("esta tela expirou depois de 10 minutos ou já foi concluída. Os arquivos enviados estão em A organizar")

// receive reads the files of the "Enviar arquivos" form.
func (s *Server) receive(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		logpage.SetHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !s.canUpload(s.status()) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadFiles*maxUploadSize+64<<10)
		mr, err := r.MultipartReader()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// The anti-CSRF field comes first in the form: no file is read without it.
		part, err := mr.NextPart()
		if err != nil || part.FormName() != "csrf" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		got, _ := io.ReadAll(io.LimitReader(part, 256))
		if len(got) != len(s.csrf) || subtle.ConstantTimeCompare(got, []byte(s.csrf)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var files []*upFile
		fail := func(msg string) {
			for _, f := range files {
				wipe(f.data)
			}
			d := s.build(r, base, "/projetos", time.Time{})
			d.Error, d.UploadOpen = msg, true
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_ = pageTmpl.Execute(w, d)
		}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				fail(fmt.Sprintf("o envio passou do limite ou foi interrompido: até %d arquivos de até %d KB", maxUploadFiles, maxUploadSize>>10))
				return
			}
			if part.FormName() != "arquivo" || part.FileName() == "" {
				_, _ = io.Copy(io.Discard, io.LimitReader(part, maxUploadSize))
				continue
			}
			if len(files) == maxUploadFiles {
				fail(fmt.Sprintf("no máximo %d arquivos por envio", maxUploadFiles))
				return
			}
			data, err := io.ReadAll(io.LimitReader(part, maxUploadSize+1))
			if err != nil || len(data) > maxUploadSize {
				wipe(data)
				name := cleanName(part.FileName())
				if err != nil {
					fail(fmt.Sprintf("o envio de %s foi interrompido", name))
				} else {
					fail(fmt.Sprintf("%s tem mais de %d KB; um .env costuma ter poucos KB", name, maxUploadSize>>10))
				}
				return
			}
			files = append(files, newUpFile(part.FileName(), data))
		}
		if len(files) == 0 {
			fail("escolha pelo menos um arquivo")
			return
		}
		// Doc 06 §15.2: encrypted at once into "A organizar"; the plaintext
		// does not outlive this request.
		for _, f := range files {
			if f.Err != "" {
				continue
			}
			rel, tag, err := s.UploadStore(f.Name, f.data)
			wipe(f.data)
			f.data = nil
			if err != nil {
				f.Err = "não foi guardado: " + err.Error()
				continue
			}
			f.Rel, f.Tag = rel, tag
		}
		id := s.hold(files)
		http.Redirect(w, r, base+"/projetos?envio="+id+"#enviar-destino", http.StatusSeeOther)
	}
}

func (s *Server) canUpload(st Status) bool {
	return s.UploadStore != nil && s.canOrganize(st) && s.OrganizeTag != nil
}

// destinations runs "Guardar" of the Conferir screen (doc 06 §15.2): each file
// gets its tag and, when a folder is given, goes to that project. A file whose
// project already has its name or tag stays in "A organizar", where the choice
// is made with care (§15.3). "Deixar em A organizar" changes nothing.
func (s *Server) destinations(r *http.Request) (string, error) {
	if !s.canUpload(s.status()) {
		return "", errNotFound
	}
	p := s.claim(r.URL.Query().Get("envio"))
	if p == nil {
		return "", errUploadGone
	}
	if p.done != nil {
		s.put(p)
		return "", nil
	}
	if r.PostFormValue("acao") == "deixar" {
		return "Os arquivos ficaram em A organizar, cifrados. Ligue cada um ao projeto quando quiser.", nil
	}
	bad := false
	for i, f := range p.files {
		if f.Err != "" {
			continue
		}
		f.DirErr = ""
		f.Dir = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("pasta-%d", i)))
		tag, err := envfile.NormalizeTag(r.PostFormValue(fmt.Sprintf("tag-%d", i)))
		f.Tag = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("tag-%d", i)))
		if err != nil {
			f.DirErr, bad = err.Error(), true
			continue
		}
		f.Tag = tag
		f.Default = s.SetDefault != nil && r.PostFormValue(fmt.Sprintf("padrao-%d", i)) == "1"
	}
	marked := map[string]string{}
	for _, f := range p.files {
		if f.Err != "" || !f.Default {
			continue
		}
		if f.Dir == "" {
			f.DirErr, bad = "para ser o padrão, escolha o projeto", true
			continue
		}
		if other, ok := marked[filepath.Clean(f.Dir)]; ok {
			f.DirErr, bad = "só um padrão por pasta (já marcado: "+other+")", true
			continue
		}
		marked[filepath.Clean(f.Dir)] = f.Name
	}
	if bad {
		s.put(p)
		return "", errors.New("confira as tags antes de guardar")
	}
	for _, f := range p.files {
		if f.Err != "" {
			continue
		}
		if f.Dir != "" {
			msg, err := s.OrganizeLink(f.Rel, "", f.Dir, "", f.Tag, false)
			if err == nil {
				p.done = append(p.done, "✓ "+msg)
				p.ok++
				if f.Default {
					if _, err := s.SetDefault(f.Dir, path.Base(f.Rel)); err != nil {
						p.done = append(p.done, fmt.Sprintf("  %s não virou o padrão: %v", f.Name, err))
					} else {
						p.done = append(p.done, fmt.Sprintf("  %s é o padrão da pasta", path.Base(f.Rel)))
					}
				}
				continue
			}
			var c *NameConflict
			if errors.As(err, &c) {
				err = fmt.Errorf("%s; escolha em Ligar a um projeto", c.Error())
			}
			p.done = append(p.done, fmt.Sprintf("• %s ficou em A organizar: %v", f.Name, err))
		} else {
			p.done = append(p.done, fmt.Sprintf("• %s ficou em A organizar", f.Name))
		}
		p.left++
		if _, err := s.OrganizeTag(f.Rel, f.Tag); err != nil {
			p.done = append(p.done, fmt.Sprintf("  a tag de %s não mudou: %v", f.Name, err))
		}
	}
	if p.done == nil {
		p.done = []string{}
	}
	s.put(p)
	return "", nil
}

// folders are the project folders that exist here, offered as destinations.
func (s *Server) folders() []string {
	list, _, _ := s.index(s.status(), "")
	seen := map[string]bool{}
	var out []string
	for _, p := range list {
		if p.Root == "" || seen[p.Root] {
			continue
		}
		if info, err := os.Stat(p.Root); err == nil && info.IsDir() {
			seen[p.Root] = true
			out = append(out, p.Root)
		}
	}
	return out
}

// uploadPage is the view of an upload for the Projetos page. The "Feito" screen
// is shown once: after it the upload is gone and its id is refused.
func (s *Server) uploadPage(id string) *uploadView {
	if id == "" {
		return nil
	}
	s.mu.Lock()
	p := s.uploads[id]
	if p == nil {
		s.mu.Unlock()
		return nil
	}
	v := &uploadView{ID: id}
	if p.done != nil {
		v.Done, v.OK, v.Left = p.done, p.ok, p.left
		s.dropLocked(id)
		s.mu.Unlock()
		return v
	}
	for _, f := range p.files {
		v.Rows = append(v.Rows, upFile{Name: f.Name, Count: f.Count, Err: f.Err, Rel: f.Rel, Tag: f.Tag, Dir: f.Dir, DirErr: f.DirErr})
		if f.Err == "" {
			v.Valid++
		}
	}
	s.mu.Unlock()
	v.Folders = s.folders()
	return v
}
