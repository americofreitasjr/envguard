package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Segundo computador e WSL (doc 06 §35, issue #26): the home that waits for
// the access given by the other computer, and "Ligar todas", which links the
// projects of the registry to folders of this computer in one go.

// AccessWaitView is the wait for the access given by the other side, right
// after the setup of "Usar o mesmo cofre do Windows" (doc 06 §35.2).
type AccessWaitView struct {
	// Side is the other side ("Windows"); Where, its name ("DEV-2024 ·
	// Windows").
	Side, Where string
	// Waiting: this computer does not read the vault yet and the git queue
	// syncs every 5 seconds; Expired: the 10 minutes passed without the
	// access, Sincronizar stays; Ready: the access arrived.
	Waiting, Expired, Ready bool
}

// LinkProposal is one line of "Ligar todas" (doc 06 §35.3): project, folder
// and why. Only a proposal by the remote read here comes checked (decision
// 79); Refuse says why the folder cannot be the project's (the refusals of
// the picker), and the line cannot be checked.
type LinkProposal struct {
	ID, Name, Folder, Why string
	Checked               bool
	Refuse                string
}

// LinkPair is one project and the folder of this computer chosen for it.
type LinkPair struct{ ID, Folder string }

// The reasons of a proposal, as the page shows them.
const (
	whyRemote      = "mesmo repositório"
	whyOtherFolder = "mesmo nome da pasta no outro computador"
	whyName        = "mesmo nome do projeto"
)

// readyText is the notice when the access arrives (doc 06 §35.2).
const readyText = "Pronto: este computador já abre o cofre."

// unlinked are the projects of the registry without a folder of this
// computer: the ones "Ligar todas" looks for.
func unlinked(v RegView) []RegProject {
	var out []RegProject
	for _, p := range v.Projects {
		if !p.Here {
			out = append(out, p)
		}
	}
	return out
}

// accessArrived is the moment the access arrives, seen by a page of the
// Cofre (doc 06 §35.2): once, the page goes to Projetos with Ligar todas
// open when there are projects without a folder here; otherwise the Cofre
// says it is ready. Returns the address to go to, or "".
func (s *Server) accessArrived(base string) (to string, notice string) {
	if s.AccessWait == nil {
		return "", ""
	}
	v := s.AccessWait()
	if !v.Ready {
		return "", ""
	}
	s.mu.Lock()
	shown := s.readyShown
	s.readyShown = true
	s.mu.Unlock()
	if shown {
		return "", ""
	}
	if len(unlinked(s.regView())) > 0 && s.FoundFolders != nil && s.LinkAll != nil {
		return base + "/projetos?ligar=todas&aviso=" + url.QueryEscape(s.putFlash(readyText)), ""
	}
	return "", readyText
}

// commonFolders are the usual folders of projects, in the order the
// suggestion tries them (doc 06 §35.3).
var commonFolders = []string{"src", "source", "projetos", "code", "repos"}

// otherHome matches the personal folder at the start of a path of another
// computer: C:\Users\ana\, /home/ana/, /Users/ana/, /mnt/c/Users/ana/.
var otherHome = regexp.MustCompile(`^(?i:[a-z]:[\\/]+users[\\/]+[^\\/]+|/mnt/[a-z]/users/[^/]+|/home/[^/]+|/users/[^/]+)[\\/]+`)

// splitOther splits a path of any computer (Windows or not) in its parts.
func splitOther(p string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		out = append(out, part)
	}
	return out
}

// baseOther is the last part of a path of any computer.
func baseOther(p string) string {
	parts := splitOther(p)
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

// suggestSearch is the folder "Procurar projetos em…" suggests (doc 06
// §35.3, T204): the first that exists among ~/src, ~/source, ~/projetos,
// ~/code and ~/repos; else the parent folder of the project folders of the
// other computer, taken to the personal folder here (C:\Users\ana\source\loja
// → ~/source), when it exists. "" when none does.
func suggestSearch(v RegView) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	isDir := func(p string) bool {
		info, err := os.Stat(p)
		return err == nil && info.IsDir()
	}
	for _, c := range commonFolders {
		if isDir(filepath.Join(home, c)) {
			return "~/" + c
		}
	}
	for _, p := range v.Projects {
		for _, f := range p.Folders {
			if f.Mine {
				continue
			}
			m := otherHome.FindString(f.Path)
			if m == "" {
				continue
			}
			parts := splitOther(f.Path[len(m):])
			if len(parts) < 2 {
				continue
			}
			parent := parts[:len(parts)-1]
			bad := false
			for _, part := range parent {
				if part == "." || part == ".." || strings.HasPrefix(part, ".") {
					bad = true
				}
			}
			if bad {
				continue
			}
			if isDir(filepath.Join(append([]string{home}, parent...)...)) {
				return "~/" + strings.Join(parent, "/")
			}
		}
	}
	return ""
}

// proposals builds the list of "Ligar todas" (doc 06 §35.3, T203) from the
// folders found here (folder → the vault entry of its remote, "" without
// one): first the folders whose remote is the project's (checked), then the
// ones with the name of the project's folder on another computer, then the
// ones with the project's name (both never checked, decision 79: those names
// come from other sections of the registry, which whoever writes to the
// vault's repository can forge, R34). A folder is never in two proposals and
// a project gets one. The refusals of the picker hold for each line.
func (s *Server) proposals(v RegView, found map[string]string) []LinkProposal {
	projects := unlinked(v)
	sort.SliceStable(projects, func(i, j int) bool { return strings.ToLower(projects[i].Name) < strings.ToLower(projects[j].Name) })
	folders := make([]string, 0, len(found))
	for f := range found {
		folders = append(folders, f)
	}
	sort.Strings(folders)
	usedFolder, usedProject := map[string]bool{}, map[string]bool{}
	var out []LinkProposal
	take := func(p RegProject, folder, why string, checked bool) {
		usedFolder[folder], usedProject[p.ID] = true, true
		lp := LinkProposal{ID: p.ID, Name: p.Name, Folder: folder, Why: why, Checked: checked && !p.Unsigned}
		if err := s.linkRefusal(folder); err != nil {
			lp.Refuse, lp.Checked = err.Error(), false
		}
		out = append(out, lp)
	}
	// 1. The remote read here.
	for _, p := range projects {
		for _, f := range folders {
			if usedFolder[f] || usedProject[p.ID] {
				continue
			}
			if e := found[f]; e != "" && strings.EqualFold(e, p.Entry) {
				take(p, f, whyRemote, true)
			}
		}
	}
	// A folder whose remote is another repository is not a candidate by name.
	byName := func(f string, p RegProject) bool {
		e := found[f]
		return e == "" || strings.EqualFold(e, p.Entry)
	}
	// 2. The name of the project's folder on another computer.
	for _, p := range projects {
		for _, f := range folders {
			if usedFolder[f] || usedProject[p.ID] || !byName(f, p) {
				continue
			}
			for _, of := range p.Folders {
				if !of.Mine && strings.EqualFold(baseOther(of.Path), filepath.Base(f)) {
					take(p, f, whyOtherFolder, false)
					break
				}
			}
		}
	}
	// 3. The project's name.
	for _, p := range projects {
		for _, f := range folders {
			if usedFolder[f] || usedProject[p.ID] || !byName(f, p) {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(p.Name), filepath.Base(f)) {
				take(p, f, whyName, false)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// linkRefusal is the picker's refusal of folder as a project folder: the
// root, the personal folder or above, a hidden folder or one reached by a
// link, a folder of another project here, or one with other projects
// inside (doc 06 §24.7, §35.3).
func (s *Server) linkRefusal(folder string) error {
	dir, err := pickerDir(folder)
	if err != nil {
		return err
	}
	if tooWide(dir) {
		return errTooWide
	}
	if err := pickerSafe(dir); err != nil {
		return err
	}
	if _, name := s.folderOwner(dir, ""); name != "" {
		return errors.New("já é uma pasta de " + name)
	}
	if names := s.folderContains(dir, ""); len(names) > 0 {
		return errors.New("tem dentro pastas de " + strings.Join(names, ", "))
	}
	return nil
}

// fillLigar fills the Ligar todas modal of Projetos: with ?ligar=todas, or
// after Procurar, when the registry has projects without a folder here.
// Without a folder searched, the suggested one is searched.
func (s *Server) fillLigar(d *pageData, r *http.Request, extra string, force bool) {
	if s.FoundFolders == nil || s.LinkAll == nil || r == nil {
		return
	}
	// Procurar suggests the folder even with every project linked here.
	d.Suggest = suggestSearch(d.Reg)
	free := unlinked(d.Reg)
	d.Unlinked = len(free)
	if len(free) == 0 {
		return
	}
	open := force || r.URL.Query().Get("ligar") == "todas"
	if !open && extra == "" {
		return
	}
	scan := s.SearchFolders()
	if extra != "" && !containsString(scan, extra) {
		scan = append(scan, extra)
	}
	if len(scan) == 0 && d.Suggest != "" {
		if dir, err := searchFolder(d.Suggest); err == nil {
			s.remember(dir)
			scan = append(scan, dir)
			d.Searched = append(d.Searched, dir)
		}
	}
	d.LigarIn = scan
	d.Proposals = s.proposals(d.Reg, s.FoundFolders(scan))
	// After a plain Procurar, the list opens only when it found something.
	d.LigarOpen = open || len(d.Proposals) > 0
	for _, p := range d.Proposals {
		if p.Checked {
			d.LigarChecked++
		}
	}
}

// linkAll is the POST of "Ligar N projetos" (doc 06 §35.3): each line is
// checked again here (a project of the list, without a folder here, and a
// folder the picker accepts), no folder twice; then one write for all.
func (s *Server) linkAll(r *http.Request) (string, error) {
	if s.LinkAll == nil || !s.status().Configured {
		return "", errNotFound
	}
	v := s.regView()
	free := map[string]bool{}
	for _, p := range unlinked(v) {
		free[p.ID] = true
	}
	var pairs []LinkPair
	seenFolder, seenProject := map[string]bool{}, map[string]bool{}
	for _, raw := range r.PostForm["ligar"] {
		id, folder, ok := strings.Cut(raw, ":")
		if !ok || !free[id] {
			return "", errors.New("um dos projetos marcados não está mais na lista; procure de novo")
		}
		dir, err := pickerDir(folder)
		if err != nil {
			return "", err
		}
		if err := s.linkRefusal(dir); err != nil {
			return "", fmt.Errorf("%s: %v", dir, err)
		}
		key := strings.ToLower(filepath.Clean(dir))
		if seenFolder[key] {
			return "", errors.New(dir + " foi marcada para dois projetos; marque só um")
		}
		if seenProject[id] {
			return "", errors.New("marque uma pasta só para cada projeto")
		}
		seenFolder[key], seenProject[id] = true, true
		pairs = append(pairs, LinkPair{ID: id, Folder: dir})
	}
	if len(pairs) == 0 {
		return "", errors.New("marque pelo menos um projeto")
	}
	return s.LinkAll(pairs)
}
