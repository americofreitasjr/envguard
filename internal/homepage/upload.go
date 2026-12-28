package homepage

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/americofreitasjr/envguard/internal/envfile"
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
	// NameErr is the refusal of "Guardar como", shown under that field.
	NameErr string
	// Project is the registry project chosen by name (doc 06 §24); empty
	// with Dir, a folder of this machine, or with neither: A organizar.
	Project string
	New     bool // "Projeto novo, numa pasta…" was chosen
	// Default marks the file as the folder's default (doc 06 §22.2).
	Default bool
	sum     [32]byte
	size    int64
	// From is the first folder of the exported zip it came in (doc 06
	// §33.4), shown on Conferir as a suggestion of project.
	From string
	// Template marks a model file name (.env.example…); SaveAs is the name
	// it is kept as in the project, "" for the name sent (doc 06 §36.2).
	Template bool
	SaveAs   string
}

type pendingUpload struct {
	id    string
	files []*upFile
	// originals: the hash and the size of each file stored, to find the
	// original in Downloads (doc 06 §31.5); they leave with the upload.
	originals []original
	deadline  time.Time
	timer     *time.Timer
	done      []string // after Guardar: one line per file, shown once
	ok, left  int
	examples  []string
}

// uploadView feeds the "Conferir" and "Feito" screens.
type uploadView struct {
	ID       string
	Rows     []upFile
	Valid    int
	Folders  []string
	Projects []RegProject // registry projects, chosen by name (doc 06 §24)
	Registry bool         // the default is the project's, not the folder's
	Done     []string
	OK, Left int
	// Examples are the commands for the files linked, with their real tag
	// (doc 06 §30.7): never a tag the project does not have.
	Examples []string
	// Originals are the sent files still in Downloads with the same
	// content (doc 06 §31.5); Stored is how many files were stored.
	Originals []originalView
	Stored    int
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
	for i := range p.originals {
		p.originals[i] = original{}
	}
	p.originals = nil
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
	if f.Template = envfile.IsTemplate(f.Name); f.Template {
		f.SaveAs = ".env"
	}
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

var errUploadGone = errors.New("esta tela expirou depois de 10 minutos ou já foi concluída. Os arquivos enviados estão no cofre, em arquivos sem projeto")

// receive reads the files of the "Enviar arquivos" form.
func (s *Server) receive(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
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
		r.Body = http.MaxBytesReader(w, r.Body, maxExportAge+128<<10)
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
		project := "" // Adicionar arquivo… (doc 06 §31.2)
		// The passphrase of an exported file (doc 06 §33.4): after the
		// anti-CSRF field and the project, before any file; wiped at the end.
		var pass []byte
		defer func() { wipe(pass) }()
		var exported []original // the exported files sent, to find them in Downloads
		sawFile := false
		fail := func(msg string) {
			for _, f := range files {
				wipe(f.data)
			}
			d := s.build(r, base, "/projetos", time.Time{})
			d.Error, d.UploadOpen = msg, true
			d.UploadTo = s.regProject(project)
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
			if part.FormName() == "projeto" && part.FileName() == "" {
				// The project of the card, right after the anti-CSRF field:
				// it must be one of the registry.
				v, _ := io.ReadAll(io.LimitReader(part, 64))
				if project = strings.TrimSpace(string(v)); project != "" && !s.knownProject(project) {
					project = ""
					fail("esse projeto não existe mais; escolha outro")
					return
				}
				continue
			}
			if part.FormName() == "senha" && part.FileName() == "" {
				if sawFile {
					fail("a senha precisa vir antes dos arquivos; envie de novo")
					return
				}
				wipe(pass)
				pass, _ = io.ReadAll(io.LimitReader(part, maxPassphrase))
				pass = bytes.TrimRight(pass, "\r\n")
				continue
			}
			if part.FormName() != "arquivo" || part.FileName() == "" {
				_, _ = io.Copy(io.Discard, io.LimitReader(part, maxUploadSize))
				continue
			}
			sawFile = true
			if len(files) == maxUploadFiles {
				fail(fmt.Sprintf("no máximo %d arquivos por envio", maxUploadFiles))
				return
			}
			// An exported file has a limit of its own (R36); a .env, 256 KB.
			data, err := io.ReadAll(io.LimitReader(part, maxExportAge+1))
			name := cleanName(part.FileName())
			tooBig := len(data) > maxUploadSize && !(isAgeFile(data) && len(data) <= maxExportAge)
			if err != nil || tooBig {
				wipe(data)
				if err != nil {
					fail(fmt.Sprintf("o envio de %s foi interrompido", name))
				} else if isAgeFile(data) {
					fail(fmt.Sprintf("%s passa do limite de uma cópia baixada: %d arquivos de até %d KB", name, maxUploadFiles, maxUploadSize>>10))
				} else {
					fail(fmt.Sprintf("%s tem mais de %d KB; um .env costuma ter poucos KB", name, maxUploadSize>>10))
				}
				return
			}
			if isZipFile(data) {
				wipe(data)
				fail(errPlainZip.Error())
				return
			}
			if isAgeFile(data) {
				// Decrypted only in memory; the exported file itself is
				// what may be left in Downloads.
				inside, err := openExport(data, pass, part.FileName(), maxUploadFiles-len(files))
				exported = append(exported, original{name: name, size: int64(len(data)), sum: sha256.Sum256(data)})
				wipe(data)
				if err != nil {
					fail(err.Error())
					return
				}
				for _, e := range inside {
					f := newUpFile(e.name, e.data)
					f.From = e.project
					files = append(files, f)
				}
				continue
			}
			// Only the hash and the size stay, to find the original later
			// (doc 06 §31.5); the bytes are wiped below.
			f := newUpFile(part.FileName(), data)
			f.sum, f.size = sha256.Sum256(data), int64(len(data))
			files = append(files, f)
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
			f.Project = project
			if f.Project == "" && f.From != "" {
				// The first folder of the export, when it is a project of
				// the registry, comes chosen (doc 06 §33.4).
				f.Project = s.projectNamed(f.From)
			}
		}
		id := s.hold(files)
		s.mu.Lock()
		if p := s.uploads[id]; p != nil {
			for _, f := range files {
				if f.Err == "" && f.size > 0 {
					p.originals = append(p.originals, original{name: f.Name, size: f.size, sum: f.sum})
				}
				f.sum = [32]byte{}
			}
			p.originals = append(p.originals, exported...)
		}
		s.mu.Unlock()
		http.Redirect(w, r, base+"/projetos?envio="+id+withProject(r)+"#enviar-destino", http.StatusSeeOther)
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
		return "Os arquivos ficaram no cofre, cifrados e sem projeto. Escolha o projeto de cada um quando quiser.", nil
	}
	bad := false
	for i, f := range p.files {
		if f.Err != "" {
			continue
		}
		f.DirErr, f.NameErr = "", ""
		f.Dir, f.Project = expandHome(strings.TrimSpace(r.PostFormValue(fmt.Sprintf("pasta-%d", i)))), ""
		// With projects in the registry, the project is chosen by name; a
		// folder is typed only for a new project ("nova").
		// A form made before the registry had projects has only the folder.
		key := fmt.Sprintf("projeto-%d", i)
		pick, asked := r.PostFormValue(key), len(r.PostForm[key]) > 0
		f.New = asked && pick == "nova"
		if f.New && f.Dir == "" {
			f.DirErr, bad = "escreva a pasta do projeto novo", true
			continue
		}
		if asked && pick != "nova" && s.hasProjects() {
			f.Dir = ""
			if pick != "" {
				if !s.knownProject(pick) {
					f.DirErr, bad = "esse projeto não existe mais; escolha outro", true
					continue
				}
				f.Project = pick
			}
		}
		// A folder that does not exist is refused here, on its line, and not
		// after Guardar, when the file would fall into A organizar.
		if f.Dir != "" {
			d, err := s.newProjectDir(f.Dir)
			if err != nil {
				f.DirErr, bad = err.Error(), true
				continue
			}
			f.Dir = d
		}
		tag, err := envfile.NormalizeTag(r.PostFormValue(fmt.Sprintf("tag-%d", i)))
		f.Tag = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("tag-%d", i)))
		if err != nil {
			f.DirErr, bad = err.Error(), true
			continue
		}
		f.Tag = tag
		f.Default = s.SetDefault != nil && r.PostFormValue(fmt.Sprintf("padrao-%d", i)) == "1"
		if f.Template {
			f.SaveAs = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("nome-%d", i)))
			if err := checkSaveAs(f.SaveAs); err != nil {
				f.NameErr, bad = err.Error(), true
				continue
			}
		}
	}
	marked := map[string]string{}
	for _, f := range p.files {
		if f.Err != "" || !f.Default {
			continue
		}
		dir := f.Dir
		if f.Project != "" {
			if dir = s.projectFolderHere(f.Project); dir == "" {
				f.DirErr, bad = "para ser o ambiente padrão, o projeto precisa de uma pasta neste computador", true
				continue
			}
		}
		if dir == "" {
			f.DirErr, bad = "para ser o ambiente padrão, escolha o projeto", true
			continue
		}
		// The default is the project's (doc 06 §24.5; achado 103): one per
		// project; without the registry, one per folder.
		key, unit := filepath.Clean(dir), "pasta"
		if s.Registry != nil {
			unit = "projeto"
			if f.Project != "" {
				key = "id:" + f.Project
			}
		}
		if other, ok := marked[key]; ok {
			f.DirErr, bad = "só um ambiente padrão por "+unit+" (já marcado: "+other+")", true
			continue
		}
		marked[key] = f.Name
	}
	if bad {
		s.put(p)
		return "", errors.New("confira as linhas marcadas antes de guardar")
	}
	for _, f := range p.files {
		if f.Err != "" {
			continue
		}
		if f.Dir != "" || f.Project != "" {
			// In the project the file keeps the name it was sent with: the
			// -2 of A organizar only avoids a clash there (doc 06 §15.1).
			name, final := "", path.Base(f.Rel)
			if orig := f.Name + ".enc"; orig != final {
				name, final = orig, orig
			}
			if f.SaveAs != "" {
				name = strings.TrimSuffix(f.SaveAs, ".enc") + ".enc"
				final = name
			}
			_, err := s.OrganizeLink(f.Rel, f.Project, f.Dir, name, f.Tag, false)
			if err == nil {
				p.done = append(p.done, fmt.Sprintf("✓ %s guardado em %s", final, s.projectLabel(f.Project, f.Dir)))
				p.ok++
				dir := f.Dir
				if f.Project != "" {
					dir = s.projectFolderHere(f.Project)
				}
				run := "envguard run -f " + ShellArg(final) + " -- <comando>"
				if f.Tag != "" {
					run = "envguard run " + f.Tag + " -- <comando>"
				}
				if f.Default {
					what := "da pasta"
					if s.Registry != nil {
						what = "do projeto"
					}
					if _, err := s.SetDefault(dir, final); err != nil {
						p.done = append(p.done, fmt.Sprintf("  %s não virou o ambiente padrão: %v", final, err))
					} else {
						p.done = append(p.done, fmt.Sprintf("  %s é o ambiente padrão %s", final, what))
						run = "envguard run -- <comando>"
					}
				}
				if dir != "" {
					run = "cd " + ShellDir(dir) + " && " + run
				}
				if !containsString(p.examples, run) {
					p.examples = append(p.examples, run)
				}
				continue
			}
			var c *NameConflict
			if errors.As(err, &c) {
				err = fmt.Errorf("%s; resolva em Escolher o projeto", c.Error())
			}
			p.done = append(p.done, fmt.Sprintf("• %s ficou sem projeto: %v", f.Name, err))
		} else {
			p.done = append(p.done, fmt.Sprintf("• %s ficou sem projeto", f.Name))
		}
		p.left++
		if _, err := s.OrganizeTag(f.Rel, f.Tag); err != nil {
			p.done = append(p.done, fmt.Sprintf("  o ambiente de %s não mudou: %v", f.Name, err))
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
		v.Done, v.OK, v.Left, v.Examples = p.done, p.ok, p.left, p.examples
		for _, o := range p.originals {
			if !o.gone {
				v.Stored++
			}
		}
		look := append([]original(nil), p.originals...)
		s.mu.Unlock()
		// The originals still in Downloads (doc 06 §31.5): read again only
		// in memory, outside the lock. Without any, the upload goes now;
		// with some, it waits for Apagar until its 10 minutes end.
		v.Originals = s.findOriginals(look)
		for i := range look {
			look[i] = original{}
		}
		s.mu.Lock()
		if s.uploads[id] == p && len(v.Originals) == 0 {
			s.dropLocked(id)
		}
		s.mu.Unlock()
		return v
	}
	for _, f := range p.files {
		v.Rows = append(v.Rows, upFile{Name: f.Name, Count: f.Count, Err: f.Err, Rel: f.Rel, Tag: f.Tag, Dir: f.Dir, DirErr: f.DirErr, NameErr: f.NameErr, Project: f.Project, New: f.New, Default: f.Default, From: f.From, Template: f.Template, SaveAs: f.SaveAs})
		if f.Err == "" {
			v.Valid++
		}
	}
	s.mu.Unlock()
	v.Folders = s.folders()
	if s.Registry != nil {
		v.Projects, v.Registry = s.Registry().Projects, true
	}
	return v
}

// projectLabel names the project a file went to: by its name in the
// registry (the project chosen, or the one that has the folder here), else
// the folder.
func (s *Server) projectLabel(id, dir string) string {
	for _, p := range s.regView().Projects {
		if id != "" && p.ID == id {
			return p.Name
		}
		if id == "" && dir != "" {
			for _, f := range p.Folders {
				if f.Mine && samePathLoose(f.Path, dir) {
					return p.Name
				}
			}
		}
	}
	if dir != "" {
		return dir
	}
	return id
}

// hasProjects says whether the registry has projects to choose by name.
func (s *Server) hasProjects() bool {
	return s.Registry != nil && len(s.Registry().Projects) > 0
}

// projectFolderHere is the first folder of project id on this machine, or "".
func (s *Server) projectFolderHere(id string) string {
	if s.Registry == nil {
		return ""
	}
	for _, p := range s.Registry().Projects {
		if p.ID != id {
			continue
		}
		for _, f := range p.Folders {
			if f.Mine {
				return f.Path
			}
		}
	}
	return ""
}

// uploadLine says whether line i of upload id waits in Conferir with a valid
// file, and its name.
func (s *Server) uploadLine(id string, i int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.uploads[id]
	if p == nil || p.done != nil || i < 0 || i >= len(p.files) || p.files[i].Err != "" {
		return "", false
	}
	return p.files[i].Name, true
}

// keepLines keeps what was typed on the lines of Conferir, without checking
// it: Guardar checks it (doc 06 §31.4, "Escolher a pasta…").
func (s *Server) keepLines(p *pendingUpload, r *http.Request) {
	for i, f := range p.files {
		if f.Err != "" {
			continue
		}
		key := fmt.Sprintf("projeto-%d", i)
		pick, asked := r.PostFormValue(key), len(r.PostForm[key]) > 0
		f.Dir = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("pasta-%d", i)))
		f.Tag = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("tag-%d", i)))
		f.Default = r.PostFormValue(fmt.Sprintf("padrao-%d", i)) == "1"
		if f.Template {
			f.SaveAs = strings.TrimSpace(r.PostFormValue(fmt.Sprintf("nome-%d", i)))
		}
		f.New = asked && pick == "nova"
		f.Project = ""
		if asked && pick != "nova" && pick != "" && s.knownProject(pick) {
			f.Project = pick
		}
		f.DirErr = ""
	}
}

// destinationsW is the Conferir form: Guardar and Deixar (destinations), or
// "Escolher a pasta…" of a line (doc 06 §31.4), which keeps what was typed
// on the lines and opens the folder picker.
func (s *Server) destinationsW(w http.ResponseWriter, r *http.Request) (string, error) {
	acao := r.PostFormValue("acao")
	if !strings.HasPrefix(acao, "escolher-") {
		return s.destinations(r)
	}
	if !s.canUpload(s.status()) {
		return "", errNotFound
	}
	id := r.URL.Query().Get("envio")
	p := s.claim(id)
	if p == nil {
		return "", errUploadGone
	}
	line, err := strconv.Atoi(strings.TrimPrefix(acao, "escolher-"))
	if p.done != nil || err != nil || line < 0 || line >= len(p.files) || p.files[line].Err != "" {
		s.put(p)
		return "", errors.New("escolha a pasta numa linha da lista")
	}
	s.keepLines(p, r)
	p.files[line].New, p.files[line].Project = true, ""
	s.put(p)
	http.Redirect(w, r, strings.TrimSuffix(r.URL.Path, "/enviar/destino")+"/projetos?escolher=envio&envio="+id+"&linha="+strconv.Itoa(line)+withProject(r)+"#seletor", http.StatusSeeOther)
	return "", errAnswered
}

// uploadFolder is "Escolher esta pasta" of the picker opened from Conferir
// (doc 06 §31.4): with the refusals of the picker, the folder becomes the
// one of the new project of the line, and Conferir comes back.
func (s *Server) uploadFolder(r *http.Request) (string, error) {
	if !s.canUpload(s.status()) {
		return "", errNotFound
	}
	p := s.claim(r.URL.Query().Get("envio"))
	if p == nil {
		return "", errUploadGone
	}
	defer s.put(p)
	line, err := strconv.Atoi(r.PostFormValue("linha"))
	if p.done != nil || err != nil || line < 0 || line >= len(p.files) || p.files[line].Err != "" {
		return "", errors.New("escolha a pasta numa linha da lista")
	}
	dir, err := s.newProjectDir(r.PostFormValue("pasta"))
	if err != nil {
		return "", err
	}
	f := p.files[line]
	f.Dir, f.New, f.Project, f.DirErr = dir, true, "", ""
	return "", nil
}

// checkSaveAs refuses a "Guardar como" name that is not a plain file name
// (doc 06 §36.2). Empty keeps the name sent.
func checkSaveAs(name string) error {
	n := strings.TrimSuffix(name, ".enc")
	if name == "" {
		return nil
	}
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, `/\`) || len(n) > 116 {
		return fmt.Errorf("nome inválido: %s; use só o nome do arquivo, sem / nem \\", name)
	}
	if envfile.IsTemplate(n) {
		return fmt.Errorf("%s é nome de arquivo modelo; escolha outro, como .env, ou deixe vazio para manter", n)
	}
	return nil
}
