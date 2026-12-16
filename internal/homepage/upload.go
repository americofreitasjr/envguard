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
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/logpage"
	"github.com/americofreitasjr/envguard/internal/projects"
)

// Enviar arquivos (doc 06 §14, R27). The files are read from the request as a
// stream, part by part, never through ParseMultipartForm (which spills big
// parts to temporary files). They stay in memory under a random id until they
// are protected, cancelled, 10 minutes pass or the home closes; then the bytes
// are overwritten. Pages show counts and names of files, never variables.

const (
	maxUploadFiles = 20
	maxUploadSize  = 256 << 10
	maxPending     = 4
)

// uploadTTL is how long a sent file waits in memory for "Proteger".
var uploadTTL = 10 * time.Minute

type upFile struct {
	Name   string
	data   []byte
	names  []string // variable names, to say what joins an existing file
	Count  int
	Err    string // not a valid .env: left out
	Dir    string
	Enc    string
	Status string
	DirErr string
}

type pendingUpload struct {
	id       string
	files    []*upFile
	deadline time.Time
	timer    *time.Timer
	done     []string // after Proteger: one line per file, shown once
}

// uploadView feeds the "Para onde vai cada um" and "Feito" screens.
type uploadView struct {
	ID      string
	Rows    []upFile
	Valid   int
	Folders []string
	Done    []string
	OK      int
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func (p *pendingUpload) wipe() {
	for _, f := range p.files {
		wipe(f.data)
		f.data, f.names = nil, nil
	}
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// defaultEnc is the protected name for a sent file: .env.production keeps its
// name, anything else (notas.txt) becomes .env.enc.
// dev.env becomes .env.dev.enc, so that two files of one project do not meet.
func defaultEnc(name string) string {
	if projects.IsEncName(name + ".enc") {
		return name + ".enc"
	}
	if pre, ok := strings.CutSuffix(name, ".env"); ok && pre != "" && !strings.ContainsAny(pre, " /\\") {
		if enc := ".env." + pre + ".enc"; projects.IsEncName(enc) {
			return enc
		}
	}
	return ".env.enc"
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
	f := &upFile{Name: cleanName(name), data: data, Enc: defaultEnc(cleanName(name))}
	plain, err := envfile.ParsePlain(data)
	if err != nil {
		f.Err = "não é um .env válido (" + err.Error() + ")"
	} else {
		for _, l := range plain.Vars() {
			if l.IsVar {
				f.names = append(f.names, l.Key)
			}
		}
		if f.Count = len(f.names); f.Count == 0 {
			f.Err = "nenhuma variável"
		}
	}
	if f.Err != "" {
		wipe(f.data)
		f.data, f.names = nil, nil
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

var errUploadGone = errors.New("este envio não existe mais: expirou depois de 10 minutos, foi cancelado ou já foi protegido. Envie os arquivos de novo")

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
		id := s.hold(files)
		http.Redirect(w, r, base+"/projetos?envio="+id+"#enviar-destino", http.StatusSeeOther)
	}
}

func (s *Server) canUpload(st Status) bool {
	return s.UploadCheck != nil && s.UploadProtect != nil && st.Configured
}

// destinations runs "Conferir", "Proteger" and "Cancelar" of screen 2.
func (s *Server) destinations(r *http.Request) (string, error) {
	if !s.canUpload(s.status()) {
		return "", errNotFound
	}
	id := r.URL.Query().Get("envio")
	p := s.claim(id)
	if p == nil {
		return "", errUploadGone
	}
	if p.done != nil {
		s.put(p)
		return "", nil
	}
	if r.PostFormValue("acao") == "cancelar" {
		p.wipe()
		return "Envio cancelado. Nada foi guardado.", nil
	}
	known := map[string]bool{}
	for _, f := range s.folders() {
		known[f] = true
	}
	missing := false
	for i, f := range p.files {
		if f.Err != "" {
			continue
		}
		f.Dir = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("pasta-%d", i)))
		if enc := strings.TrimSpace(r.PostFormValue(fmt.Sprintf("nome-%d", i))); enc != "" {
			f.Enc = enc
		}
		f.Status, f.DirErr = "", ""
		if f.Dir == "" {
			missing = true
			continue
		}
		dir, status, err := s.UploadCheck(f.Dir, f.Enc, f.names)
		if dir != "" {
			f.Dir = dir
		}
		if err != nil {
			f.DirErr, missing = err.Error(), true
			continue
		}
		if status == "novo" && !known[dir] {
			status = "projeto novo"
		}
		f.Status = status
	}
	// Two files of one upload never go to the same protected file: the second
	// would replace the values of the first (dev.env and prd.env, for example).
	taken := map[string]string{}
	for _, f := range p.files {
		if f.Err != "" || f.Status == "" {
			continue
		}
		key := filepath.Join(f.Dir, f.Enc)
		if other, ok := taken[key]; ok {
			f.Status, f.DirErr, missing = "", fmt.Sprintf("%s já vai para %s nesta pasta; troque o nome protegido", other, f.Enc), true
			continue
		}
		taken[key] = f.Name
	}
	if r.PostFormValue("acao") != "proteger" {
		s.put(p)
		return "", nil
	}
	if missing {
		s.put(p)
		return "", errors.New("confira a pasta e o nome protegido de cada arquivo antes de proteger")
	}
	for _, f := range p.files {
		if f.Err != "" {
			continue
		}
		_, err := s.UploadProtect(f.Dir, f.Enc, f.data)
		wipe(f.data)
		f.data = nil
		if err != nil {
			p.done = append(p.done, fmt.Sprintf("✗ %s: %s", f.Name, err))
			continue
		}
		p.done = append(p.done, fmt.Sprintf("✓ %s → %s em %s", f.Name, f.Enc, f.Dir))
	}
	p.wipe()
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
		v.Done = p.done
		for _, l := range p.done {
			if strings.HasPrefix(l, "✓") {
				v.OK++
			}
		}
		s.dropLocked(id)
		s.mu.Unlock()
		return v
	}
	for _, f := range p.files {
		v.Rows = append(v.Rows, upFile{Name: f.Name, Count: f.Count, Err: f.Err, Dir: f.Dir, Enc: f.Enc, Status: f.Status, DirErr: f.DirErr})
		if f.Err == "" {
			v.Valid++
		}
	}
	s.mu.Unlock()
	v.Folders = s.folders()
	return v
}
