package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Projetos agrupados e ambiente padrão (doc 06 §22): the page groups the files
// by the folder of this computer where envguard run finds them; a folder may
// mark which file run and edit use without a tag.

// FolderDefault is the default file of a folder (doc 06 §22.2).
type FolderDefault struct {
	Marked string // name marked in padroes.json, "" if none
	Stale  bool   // Marked no longer exists in the folder: ignored
	File   string // name of the file run uses without a tag, "" if none
}

// group is one folder of the Projetos page, or the final group of vault files
// without a folder here.
type group struct {
	Dir      string // "" for "Sem pasta neste computador"
	Name     string
	Tags     []string // summary: dev, hml, stg, prd, others, "sem tag"
	Rows     []row
	Open     bool   // set by the page: during a search or a filter, or one project (doc 06 §31.1)
	Stale    string // marked default that no longer exists
	NoFolder bool
	// Project is the project of the registry this group shows (doc 06 §24.6);
	// nil for a folder that is not in the registry.
	Project *RegProject
	// Plain: the plain .env files left in the project's folders here
	// (doc 06 §31.7); nil when none.
	Plain *forgotten
	// Hidden: during a search or a filter, a card with nothing to show.
	Hidden bool
}

// tagRank orders tags: the known environments first, then the others in
// alphabetical order, then files without a tag.
func tagRank(tag string) (int, string) {
	switch tag {
	case "dev":
		return 0, ""
	case "hml":
		return 1, ""
	case "stg":
		return 2, ""
	case "prd":
		return 3, ""
	case "":
		return 5, ""
	}
	return 4, tag
}

func tagLess(a, b string) bool {
	ra, sa := tagRank(a)
	rb, sb := tagRank(b)
	if ra != rb {
		return ra < rb
	}
	return sa < sb
}

// groupName is the name shown for a folder: the project, plus the subfolder
// when the folder is inside it.
func groupName(rw row) string {
	if rw.Dir == "" || rw.Entry != "" || samePathLoose(rw.Dir, rw.Root) {
		return rw.Name
	}
	rel := filepath.ToSlash(relPath(rw.Root, rw.Dir))
	if rel == "" || rel == "." || strings.HasPrefix(rel, "..") {
		return filepath.Base(rw.Dir)
	}
	return rw.Name + "/" + rel
}

func relPath(root, dir string) string {
	r, err := filepath.Rel(root, dir)
	if err != nil {
		return ""
	}
	return r
}

func samePathLoose(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// buildGroups groups rows by folder. Folders come sorted by name and path; the
// files of each one by tag; vault files without a folder here go last.
func (s *Server) buildGroups(rows []row) []group {
	byDir := map[string]*group{}
	var order []string
	var none *group
	// Projects of the registry first (doc 06 §24.6): every one, even without
	// files listed, so its folders show.
	reg := s.regView()
	byProject := map[string]*group{}
	var projOrder []string
	for i := range reg.Projects {
		p := &reg.Projects[i]
		g := &group{Name: p.Name, Project: p}
		for _, f := range p.Folders {
			if f.Mine {
				g.Dir = f.Path
				break
			}
		}
		byProject[p.ID] = g
		projOrder = append(projOrder, p.ID)
	}
	seenFile := map[string]bool{}
	for _, rw := range rows {
		if id := projectOf(reg.Projects, rw); id != "" {
			if seenFile[rw.File] {
				continue
			}
			seenFile[rw.File] = true
			byProject[id].Rows = append(byProject[id].Rows, rw)
			continue
		}
		if rw.Dir == "" {
			if none == nil {
				none = &group{NoFolder: true, Name: "Sem pasta neste computador"}
			}
			none.Rows = append(none.Rows, rw)
			continue
		}
		key := filepath.Clean(rw.Dir)
		g := byDir[key]
		if g == nil {
			g = &group{Dir: rw.Dir, Name: groupName(rw)}
			byDir[key] = g
			order = append(order, key)
		}
		g.Rows = append(g.Rows, rw)
	}
	for _, f := range s.forgottenEnvs() {
		if g := byProject[f.ID]; g != nil {
			f := f
			g.Plain = &f
		}
	}
	var out []group
	for _, id := range projOrder {
		g := byProject[id]
		s.markDefault(g)
		out = append(out, *g)
	}
	nProjects := len(out)
	for _, k := range order {
		g := byDir[k]
		s.markDefault(g)
		out = append(out, *g)
	}
	rest := out[nProjects:]
	sort.SliceStable(rest, func(i, j int) bool {
		out := rest
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Dir < out[j].Dir
	})
	if none != nil {
		out = append(out, *none)
	}
	for i := range out {
		g := &out[i]
		sort.SliceStable(g.Rows, func(a, b int) bool {
			if g.Rows[a].Tag != g.Rows[b].Tag {
				return tagLess(g.Rows[a].Tag, g.Rows[b].Tag)
			}
			return g.Rows[a].Base < g.Rows[b].Base
		})
		seen := map[string]bool{}
		untagged := false
		for _, rw := range g.Rows {
			if rw.Missing {
				continue
			}
			if rw.Tag == "" {
				untagged = true
			} else if !seen[rw.Tag] {
				seen[rw.Tag] = true
				g.Tags = append(g.Tags, rw.Tag)
			}
		}
		sort.SliceStable(g.Tags, func(a, b int) bool { return tagLess(g.Tags[a], g.Tags[b]) })
		if untagged {
			g.Tags = append(g.Tags, "sem tag")
		}
	}
	return out
}

// projectOf is the id of the registry project a row belongs to: its vault
// entry, or a folder of this machine that contains its folder.
func projectOf(ps []RegProject, rw row) string {
	best, bestLen := "", 0
	for _, p := range ps {
		if rw.Entry != "" && (rw.Entry == p.Entry || strings.HasPrefix(rw.Entry, p.Entry+"/")) {
			return p.ID
		}
		if rw.Entry != "" || rw.Dir == "" {
			continue
		}
		for _, f := range p.Folders {
			if !f.Mine {
				continue
			}
			fp := filepath.Clean(f.Path)
			d := filepath.Clean(rw.Dir)
			if (d == fp || strings.HasPrefix(d, fp+string(filepath.Separator))) && len(fp) > bestLen {
				best, bestLen = p.ID, len(fp)
			}
		}
	}
	return best
}

// markDefault sets the "padrão" badge on the file run uses without a tag in
// the folder, and the warning of a default whose file is gone.
func (s *Server) markDefault(g *group) {
	var fd FolderDefault
	switch {
	case g.Project != nil:
		// The project's default, the same in every folder (doc 06 §24.5).
		fd.Marked, fd.File = g.Project.Default, g.Project.Default
		if fd.File == "" {
			fd.File = ".env.enc"
		} else {
			found := false
			for _, rw := range g.Rows {
				found = found || (!rw.Missing && rw.Base == fd.File)
			}
			fd.Stale = !found && len(g.Rows) > 0
		}
	case s.FolderDefault != nil:
		fd = s.FolderDefault(g.Dir)
	default:
		fd.File = ".env.enc"
	}
	if fd.Stale {
		g.Stale = fd.Marked
	}
	for i := range g.Rows {
		rw := &g.Rows[i]
		rw.Default = !rw.Missing && fd.File != "" && rw.Base == fd.File
		rw.CanDefault = !rw.Missing && rw.Problem == "" && !rw.Default
	}
}

// organizeEntry is the vault entry of a project without remote whose folder
// can be chosen ("local/<nome>"), or "".
func organizeEntry(entry string) string {
	if !strings.HasPrefix(entry, "local/") {
		return ""
	}
	parts := strings.SplitN(entry, "/", 3)
	if len(parts) < 2 || parts[1] == "" {
		return ""
	}
	return path.Join(parts[0], parts[1])
}

// setDefault runs "Usar como padrão" (doc 06 §22.4): no approval; the pair
// folder and file must be one of the index.
func (s *Server) setDefault(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		st := s.status()
		if s.SetDefault == nil || !st.Configured {
			return "", errNotFound
		}
		// The browser sends the line break of the button value as CRLF.
		dir, file, ok := strings.Cut(strings.ReplaceAll(r.PostFormValue("padrao"), "\r\n", "\n"), "\n")
		if !ok || dir == "" || file == "" {
			return "", errors.New("escolha o arquivo na lista")
		}
		list, _, _ := s.index(st, strings.TrimSpace(r.PostFormValue("pasta_busca")))
		found := false
		for _, p := range list {
			if !p.Missing && p.Problem == "" && p.Dir != "" &&
				filepath.Clean(p.Dir) == filepath.Clean(dir) && filepath.Clean(p.File) == filepath.Clean(file) {
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("arquivo fora da lista: %s", filepath.Base(file))
		}
		return s.SetDefault(dir, filepath.Base(file))
	})
}

// showGroups decides which cards the Projetos page shows and which come open
// (doc 06 §31.1, decision 69): closed by default; open during a search or a
// filter, or when there is one project only. During a search or a filter, a
// card without lines is hidden, unless the search finds its name (given in
// Renomear) or "Com aviso" finds a .env left in its folder (§31.7).
func showGroups(gs []group, query, filter string) int {
	q := strings.ToLower(query)
	searching := query != "" || filter != ""
	visible := 0
	for i := range gs {
		g := &gs[i]
		if searching && len(g.Rows) == 0 {
			named := q != "" && g.Project != nil && strings.Contains(strings.ToLower(g.Project.Name), q)
			show := named && filter == ""
			if g.Plain != nil && filter == "aviso" && (q == "" || named) {
				show = true
			}
			g.Hidden = !show
		}
		if !g.Hidden {
			visible++
		}
	}
	for i := range gs {
		gs[i].Open = searching || visible == 1
	}
	return visible
}

// regNameMatches says whether the row belongs to a project of the registry
// whose name has q (doc 06 §31.1).
func regNameMatches(ps []RegProject, rw row, q string) bool {
	id := projectOf(ps, rw)
	if id == "" {
		return false
	}
	for _, p := range ps {
		if p.ID == id {
			return strings.Contains(strings.ToLower(p.Name), strings.ToLower(q))
		}
	}
	return false
}
