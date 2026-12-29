package homepage

import (
	"errors"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/americofreitasjr/envguard/internal/keyplace"
)

// Seletor de pastas (doc 06 §24.7, issue #16, R35): a modal that lists the
// folders of a folder, starting at the home folder. No script: each click is
// a link to the same page with ?em=<pasta>. Only folder names are listed (no
// files, no hidden folders, no links); nothing is read from the files.

// maxPickerDirs caps how many folders one listing shows.
const maxPickerDirs = 300

type crumb struct {
	Name, Path string
}

type pickerEntry struct {
	Name, Path string
	Git        bool
	Project    string // name of the project this folder belongs to
}

type pickerView struct {
	At          string // the page it is on: projetos or configuracao
	For         string // proteger, cofre, projeto, novo, arquivo, criar, chave or mudar-chave
	Project     string // project id, with For == projeto
	ProjectName string
	Dir         string
	// Wide: Dir is the root, the home folder or above it; it cannot be a
	// project folder (everything below would fall into the project).
	Wide bool
	// Contains: other projects with a folder below Dir; it cannot be this
	// project's folder either.
	Contains string
	// Owner and OwnerID: Dir is already a folder of another project here;
	// choosing it takes it from that project, after a confirmation.
	Owner, OwnerID string
	Crumbs         []crumb
	Shortcuts      []crumb
	Up             string
	Dirs           []pickerEntry
	More           int // folders left out by the cap
	Error          string
	// NewName is the name typed in Novo projeto, with For == novo.
	NewName string
	// Refuse: Dir cannot be the folder of a new project (the refusals of
	// the picker: the root, the home folder, a folder with other projects).
	Refuse string
	// Keep goes along with For == arquivo or criar (doc 06 §61): what was
	// typed in the form; Back and Hash, the page of the form.
	Keep, Back template.URL
	Hash       string
	Typed      string            // the folder already in the form
	Fields     map[string]string // Back, for the pasted path
}

// pickerDir checks a folder chosen in the picker: absolute (or starting with
// ~, the home folder) and a folder.
func pickerDir(p string) (string, error) {
	p = expandHome(strings.TrimSpace(p))
	if p == "" || !filepath.IsAbs(p) {
		return "", errors.New("escreva o caminho completo da pasta, por exemplo ~/projetos/site")
	}
	p = filepath.Clean(p)
	info, err := os.Stat(p)
	if err != nil {
		return "", errors.New("a pasta não existe: " + p)
	}
	if !info.IsDir() {
		// A file pasted as the folder (achado novo 8): say what it is.
		return "", errors.New(p + " não é uma pasta")
	}
	return p, nil
}

// expandHome turns a leading ~ into the home folder: the fields suggest
// ~/source.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(h, p[1:])
}

// pickerSafe refuses a folder reached through a link or a hidden folder
// (R35): the listing never shows them, and the address must not open them
// either. The top-level folders of the system (/tmp, /var on macOS) and the
// path down to the home folder are not checked: they may be links set by the
// system.
func pickerSafe(d string) error {
	above := map[string]bool{}
	for _, sc := range pickerShortcuts() {
		for a := filepath.Clean(sc.Path); ; a = filepath.Dir(a) {
			above[a] = true
			if filepath.Dir(a) == a {
				break
			}
		}
	}
	for c := filepath.Clean(d); !above[c]; c = filepath.Dir(c) {
		parent := filepath.Dir(c)
		if parent == c || filepath.Dir(parent) == parent {
			return nil
		}
		if strings.HasPrefix(filepath.Base(c), ".") {
			return errors.New("pastas ocultas não aparecem no seletor")
		}
		if info, err := os.Lstat(c); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("o seletor não segue atalhos (links); escolha a pasta de verdade")
		}
	}
	return nil
}

// tooWide says whether a folder is the root, the home folder or a folder
// above it (or above another shortcut, such as /mnt/c/Users): as a project
// folder, every folder below would fall into that project.
func tooWide(d string) bool {
	d = filepath.Clean(d)
	if filepath.Dir(d) == d {
		return true
	}
	for _, sc := range pickerShortcuts() {
		for a := filepath.Clean(sc.Path); ; a = filepath.Dir(a) {
			if samePathLoose(a, d) || (runtime.GOOS == "windows" && strings.EqualFold(a, d)) {
				return true
			}
			if filepath.Dir(a) == a {
				break
			}
		}
	}
	return false
}

// errTooWide is the answer to a folder that is too wide for a project.
var errTooWide = errors.New("escolha a pasta de um projeto: a pasta pessoal, a raiz e as pastas acima delas abrangem todos os projetos")

// folderOwner is the project (id and name) that already has dir as a folder
// of this machine, other than except; "" if none.
func (s *Server) folderOwner(dir, except string) (id, name string) {
	for _, p := range s.regView().Projects {
		if p.ID == except {
			continue
		}
		for _, f := range p.Folders {
			if f.Mine && samePathLoose(f.Path, dir) {
				return p.ID, p.Name
			}
		}
	}
	return "", ""
}

// inside says whether dir is below parent (not parent itself).
func inside(dir, parent string) bool {
	dir, parent = filepath.Clean(dir), filepath.Clean(parent)
	if samePathLoose(dir, parent) {
		return false
	}
	rel, err := filepath.Rel(parent, dir)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// folderContains lists the projects, other than except, with a folder of
// this machine below dir: as a project folder, dir would take theirs too
// for every folder between them (achado novo 2).
func (s *Server) folderContains(dir, except string) []string {
	var out []string
	for _, p := range s.regView().Projects {
		if p.ID == except {
			continue
		}
		for _, f := range p.Folders {
			if f.Mine && inside(f.Path, dir) {
				out = append(out, p.Name)
				break
			}
		}
	}
	return out
}

// folderAbove is the project (id, name and folder) with a folder of this
// machine that contains dir; "" if none. With several, the closest one,
// as envguard run finds it.
func (s *Server) folderAbove(dir string) (id, name, folder string) {
	for _, p := range s.regView().Projects {
		for _, f := range p.Folders {
			if f.Mine && inside(dir, f.Path) && len(f.Path) > len(folder) {
				id, name, folder = p.ID, p.Name, f.Path
			}
		}
	}
	return id, name, folder
}

// errContains is the answer to a folder with folders of other projects inside.
func errContains(dir string, names []string) error {
	return errors.New(dir + " tem dentro pastas de " + strings.Join(names, ", ") + ". Escolha a pasta do projeto, e não a pasta onde ficam os projetos")
}

// newProjectDir checks the folder of "Projeto novo, numa pasta…" (Ligar and
// Conferir; achados 23 e novos 0 e 1): the same rules as Adicionar pasta.
// It exists and is not the root, the home folder or above them; it is not a
// folder of a project already (then the file goes to that project, chosen
// in the list), nor inside one, nor above one.
func (s *Server) newProjectDir(typed string) (string, error) {
	dir, err := pickerDir(typed)
	if err != nil {
		return "", err
	}
	if tooWide(dir) {
		return "", errTooWide
	}
	if _, name := s.folderOwner(dir, ""); name != "" {
		return "", errors.New(dir + " já é uma pasta de " + name + ". Escolha outra, ou deixe o projeto sem pasta")
	}
	if _, name, folder := s.folderAbove(dir); name != "" {
		return "", errors.New(dir + " fica dentro de " + folder + ", que é de " + name + ". Escolha outra, ou deixe o projeto sem pasta")
	}
	if names := s.folderContains(dir, ""); len(names) > 0 {
		return "", errContains(dir, names)
	}
	return dir, nil
}

// pickerShortcuts: the home folder; in the WSL, the folders of the Windows;
// on Windows, the drives.
func pickerShortcuts() []crumb {
	var out []crumb
	if h, err := os.UserHomeDir(); err == nil {
		out = append(out, crumb{"Pasta pessoal", h})
	}
	switch runtime.GOOS {
	case "windows":
		for c := 'C'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if info, err := os.Stat(d); err == nil && info.IsDir() {
				out = append(out, crumb{string(c) + ":", d})
			}
		}
	case "linux":
		if info, err := os.Stat("/mnt/c/Users"); err == nil && info.IsDir() {
			out = append(out, crumb{"Windows (C:)", "/mnt/c/Users"})
		}
	}
	return out
}

func crumbsOf(dir string) []crumb {
	var out []crumb
	for d := dir; ; {
		name := filepath.Base(d)
		if parent := filepath.Dir(d); parent == d {
			name = d
			out = append(out, crumb{strings.TrimRight(name, `\/`) + string(filepath.Separator), d})
			break
		} else {
			out = append(out, crumb{name, d})
			d = parent
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// buildPicker fills the picker from the query (escolher, projeto, em).
func (s *Server) buildPicker(q url.Values) *pickerView {
	pv := &pickerView{For: q.Get("escolher"), At: "projetos"}
	switch pv.For {
	case "proteger", "cofre":
	case "chave", "mudar-chave": // the recovery key (doc 06 §56)
		pv.At = "configuracao"
	case "projeto":
		p := s.regProject(q.Get("projeto"))
		if p == nil {
			return nil
		}
		pv.Project, pv.ProjectName = p.ID, p.Name
	case "arquivo", "criar": // the folder of a file (doc 06 §61)
		p := s.regProject(q.Get("projeto"))
		if p == nil {
			return nil
		}
		pv.Project, pv.ProjectName = p.ID, p.Name
	case "novo": // the folder of Novo projeto (doc 06 §59)
		pv.NewName = q.Get("nome")
	default:
		return nil
	}
	pv.Shortcuts = pickerShortcuts()
	if pv.At == "configuracao" && s.RecoveryPlaces != nil {
		for _, p := range s.RecoveryPlaces() {
			if p.Kind != keyplace.Local {
				pv.Shortcuts = append(pv.Shortcuts, crumb{p.Name, p.Path})
			}
		}
	}
	dir := strings.TrimSpace(q.Get("em"))
	if dir == "" && len(pv.Shortcuts) > 0 {
		dir = pv.Shortcuts[0].Path
	}
	d, err := pickerDir(dir)
	if err == nil {
		err = pickerSafe(d)
	}
	if err != nil {
		pv.Error = err.Error()
		if len(pv.Shortcuts) == 0 {
			return pv
		}
		d = pv.Shortcuts[0].Path
	}
	pv.Dir = d
	if pv.For == "projeto" {
		pv.Wide = tooWide(d)
		pv.OwnerID, pv.Owner = s.folderOwner(d, pv.Project)
		pv.Contains = strings.Join(s.folderContains(d, pv.Project), ", ")
	}
	if pv.For == "arquivo" || pv.For == "criar" {
		pv.fillFile(s, q)
	}
	if pv.For == "novo" {
		if _, err := s.newProjectDir(d); err != nil {
			pv.Refuse = sentenceOf(err.Error())
		}
	}
	pv.Crumbs = crumbsOf(d)
	if parent := filepath.Dir(d); parent != d {
		pv.Up = parent
	}
	owner := map[string]string{}
	for _, p := range s.regView().Projects {
		for _, f := range p.Folders {
			if f.Mine {
				owner[filepath.Clean(f.Path)] = p.Name
			}
		}
	}
	entries, err := os.ReadDir(d)
	if err != nil {
		pv.Error = "não foi possível listar esta pasta"
		return pv
	}
	for _, e := range entries {
		// IsDir is false for links: they are never followed (R35).
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "$RECYCLE.BIN" || e.Name() == "System Volume Information" {
			continue
		}
		if len(pv.Dirs) >= maxPickerDirs {
			pv.More++
			continue
		}
		p := filepath.Join(d, e.Name())
		pe := pickerEntry{Name: e.Name(), Path: p, Project: owner[p]}
		if info, err := os.Lstat(filepath.Join(p, ".git")); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			pe.Git = true
		}
		pv.Dirs = append(pv.Dirs, pe)
	}
	sort.Slice(pv.Dirs, func(i, j int) bool { return strings.ToLower(pv.Dirs[i].Name) < strings.ToLower(pv.Dirs[j].Name) })
	return pv
}

// sentenceOf starts msg with a capital letter and ends it with a period.
func sentenceOf(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(r)) + msg[n:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}
