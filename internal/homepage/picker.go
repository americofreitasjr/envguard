package homepage

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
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
	For         string // proteger, cofre or projeto
	Project     string // project id, with For == projeto
	ProjectName string
	Dir         string
	Crumbs      []crumb
	Shortcuts   []crumb
	Up          string
	Dirs        []pickerEntry
	More        int // folders left out by the cap
	Error       string
}

// pickerDir checks a folder chosen in the picker: absolute and a folder.
func pickerDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || !filepath.IsAbs(p) {
		return "", errors.New("escolha uma pasta")
	}
	p = filepath.Clean(p)
	if info, err := os.Stat(p); err != nil || !info.IsDir() {
		return "", errors.New("a pasta não existe: " + p)
	}
	return p, nil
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
	pv := &pickerView{For: q.Get("escolher")}
	switch pv.For {
	case "proteger", "cofre":
	case "projeto":
		p := s.regProject(q.Get("projeto"))
		if p == nil {
			return nil
		}
		pv.Project, pv.ProjectName = p.ID, p.Name
	default:
		return nil
	}
	pv.Shortcuts = pickerShortcuts()
	dir := strings.TrimSpace(q.Get("em"))
	if dir == "" && len(pv.Shortcuts) > 0 {
		dir = pv.Shortcuts[0].Path
	}
	d, err := pickerDir(dir)
	if err != nil {
		pv.Error = err.Error()
		if len(pv.Shortcuts) == 0 {
			return pv
		}
		d = pv.Shortcuts[0].Path
	}
	pv.Dir = d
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
