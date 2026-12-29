package homepage

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// Projetos em lista e uma página por projeto (doc 06 §53): the list says the
// state of each project and offers the button that solves it; the page of a
// project (?projeto=…) has the command to use it, its environments and, in
// Mais ações, everything else. Only names and states, never values.

// noFolderKey is the ?projeto= of the vault files without a folder here.
const noFolderKey = "sem-pasta"

// Key is what ?projeto= names: the registry project's id, the folder of a
// project that is not in the registry, or noFolderKey.
func (g group) Key() string {
	if g.NoFolder {
		return noFolderKey
	}
	return g.exportKey()
}

// projectKey is the project whose page the request is on, "" for the list.
func projectKey(q url.Values) string {
	k := strings.TrimSpace(q.Get("projeto"))
	if len(k) > 4096 || !utf8.ValidString(k) || strings.ContainsAny(k, "\r\n") {
		return ""
	}
	return k
}

// placeQuery is where in Projetos the request is: the page of a project, with
// its tab, or Segredos → Variáveis; empty on the list of projects.
func placeQuery(r *http.Request) url.Values {
	q, v := r.URL.Query(), url.Values{}
	if k := projectKey(q); k != "" {
		v.Set("projeto", k)
		readProjView(q).put(v)
	} else if q.Get("aba") == "arquivos" {
		v, _ = url.ParseQuery(listQuery(q.Get("q"), q.Get("filtro")))
		v.Set("aba", "arquivos")
	}
	return v
}

// projectsPage is where an action of Projetos goes back to: the page of the
// project it was asked on, or the list.
func projectsPage(r *http.Request) string {
	if v := placeQuery(r); len(v) > 0 {
		return "/projetos?" + v.Encode()
	}
	return "/projetos"
}

// notHere: the project has no folder in this computer.
func (g group) notHere() bool {
	return g.NoFolder || (g.Project != nil && !g.Project.Here)
}

// groupState is the line of a project in the list: one sentence and, when
// something is up to the person, the button that solves it.
type groupState struct {
	Warn bool
	Text string
	// Protect is the folder of the plain .env; Upload, the project whose
	// plain file goes by Adicionar ambiente. At most one is set.
	Protect, Upload string
}

// State is the worst state of the project (doc 06 §53): a plain .env, no
// folder here, another warning, or protected.
func (g group) State() groupState {
	const plain = "Há um .env sem proteção nesta pasta"
	if g.Plain != nil {
		if g.Plain.EnvDir != "" {
			return groupState{Warn: true, Text: plain, Protect: g.Plain.EnvDir}
		}
		return groupState{Warn: true, Text: "Há um arquivo sem proteção nesta pasta: " + g.Plain.Other(), Upload: g.Plain.ID}
	}
	for _, rw := range g.Rows {
		if rw.PlainEnv && !rw.Missing {
			return groupState{Warn: true, Text: plain, Protect: rw.Root}
		}
	}
	if g.NoFolder {
		return groupState{Warn: true, Text: "Escolha onde cada um fica neste computador"}
	}
	if g.Project != nil && g.Project.Unsigned {
		return groupState{Warn: true, Text: "Confira o nome e o ambiente padrão"}
	}
	if g.Stale != "" {
		return groupState{Warn: true, Text: "O ambiente padrão não existe mais"}
	}
	alive := 0
	for _, rw := range g.Rows {
		if rw.Missing {
			continue
		}
		alive++
		if rw.InheritProblem != "" {
			return groupState{Warn: true, Text: rw.Base + ": as variáveis herdadas não abrem"}
		}
		if len(rw.Warn) > 0 {
			return groupState{Warn: true, Text: rw.Base + ": " + rw.Warn[0]}
		}
	}
	if len(g.Rows) == 0 {
		return groupState{} // the line says "nada anexado", or the keys
	}
	if alive == 0 {
		return groupState{Warn: true, Text: "Os arquivos não existem mais"}
	}
	if last := g.lastUse(); last != "" {
		return groupState{Text: "Protegido · último uso " + last}
	}
	return groupState{Text: "Protegido"}
}

// OK: nothing to solve and something protected (the green line).
func (st groupState) OK() bool { return !st.Warn && strings.HasPrefix(st.Text, "Protegido") }

// lastUse is the last operation on any file of the project.
func (g group) lastUse() string {
	best := -1
	for i, rw := range g.Rows {
		if rw.Missing || rw.LastTime.IsZero() {
			continue
		}
		if best < 0 || rw.LastTime.After(g.Rows[best].LastTime) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return g.Rows[best].Last
}

// Search is what the search of the list compares: names only.
func (g group) Search() string {
	parts := []string{g.Name, g.Dir}
	if g.Project != nil {
		for _, f := range g.Project.Folders {
			parts = append(parts, f.Path)
		}
	}
	return strings.Join(parts, " ")
}

// envChip is one environment of the list, with what the search compares.
type envChip struct {
	Tag    string
	Search string
}

// Chips are the environments of the project, one per name.
func (g group) Chips() []envChip {
	var out []envChip
	at := map[string]int{}
	for _, rw := range g.Rows {
		if rw.Missing {
			continue
		}
		text := strings.Join(append([]string{rw.Name, rw.Rel, rw.Tag, rw.Root}, rw.Vars...), " ")
		for _, v := range rw.Inherited {
			text += " " + v.Name
		}
		if i, ok := at[rw.Tag]; ok {
			out[i].Search += " " + text
			continue
		}
		at[rw.Tag] = len(out)
		out = append(out, envChip{Tag: rw.Tag, Search: text})
	}
	return out
}

// runCommand is the command that uses the file, as the terminal takes it:
// nothing when it is the only one of its folder, by the environment, by the
// default, by the project's name, or by the file's name.
func (g group) runCommand(rw row) string {
	bin := instance.Command()
	if g.notHere() || g.Project != nil && rw.Dir == "" {
		return g.NameCommand(rw)
	}
	here, same := 0, 0
	for _, o := range g.Rows {
		if o.Missing || o.Dir != rw.Dir {
			continue
		}
		if here++; o.Tag == rw.Tag {
			same++
		}
	}
	switch {
	case rw.Own && here == 1:
		return bin + " run -- npm start"
	case rw.Tag != "" && same == 1:
		return bin + " run " + rw.Tag + " -- npm start"
	case rw.Default:
		return bin + " run -- npm start"
	case rw.App != "":
		return g.NameCommand(rw)
	}
	return bin + " run -f " + ShellArg(rw.Base) + " -- npm start"
}

// usable: envguard run can use the file from a folder of this computer, or by
// the name of the project.
func (g group) usable(rw row) bool {
	return !rw.Missing && rw.Problem == "" && (rw.Dir != "" || g.Project != nil && (!g.Project.Here || g.ShowDirs()))
}

// Command is the one of the project's page: the default environment, else
// the first one; "" without a file. A project without a folder here is used by
// its name (doc 06 §59).
func (g group) Command() string {
	if g.NoFolder {
		return ""
	}
	first := -1
	for i, rw := range g.Rows {
		if !g.usable(rw) {
			continue
		}
		if rw.Default {
			return g.runCommand(rw)
		}
		if first < 0 {
			first = i
		}
	}
	if first < 0 {
		return ""
	}
	return g.runCommand(g.Rows[first])
}

// RowCommand is the command of one environment, "" when it cannot be used
// here.
func (g group) RowCommand(rw row) string {
	if g.NoFolder || !g.usable(rw) {
		return ""
	}
	return g.runCommand(rw)
}

// filterGroups applies the search and "Com aviso" to the cards of the list.
func filterGroups(all []group, query, filter string) []group {
	var out []group
	q := strings.ToLower(query)
	for _, g := range all {
		if filter == "aviso" && !g.State().Warn {
			continue
		}
		if q != "" && !(g.Project != nil && strings.Contains(strings.ToLower(g.Project.Name), q)) {
			var rows []row
			for _, rw := range g.Rows {
				if matches(rw.Project, query) {
					rows = append(rows, rw)
				}
			}
			if len(rows) == 0 {
				continue
			}
			// The state stays the project's: the search narrows only the
			// environments shown.
			st := g.State()
			g.Rows, g.shown = rows, &st
		}
		out = append(out, g)
	}
	return out
}

// Line is the state shown in the list, also when the search left out rows.
func (g group) Line() groupState {
	if g.shown != nil {
		return *g.shown
	}
	return g.State()
}

// plainFound is a folder found by "Não lembra onde está?" with a .env.
type plainFound struct{ Name, Dir string }

// searchPlain lists, among the project folders found in dir, the ones with a
// plain .env: only the names of each folder are read.
func (s *Server) searchPlain(dir string) []plainFound {
	if s.FoundFolders == nil {
		return nil
	}
	var found []string
	for f := range s.FoundFolders([]string{dir}) {
		found = append(found, f)
	}
	sort.Strings(found)
	var out []plainFound
	for _, f := range found {
		if containsString(plainEnvNames(f), ".env") {
			out = append(out, plainFound{Name: filepath.Base(f), Dir: f})
		}
	}
	return out
}

// fillProject narrows the page to one project (?projeto=…); an unknown key
// (the project was deleted or joined) shows the list.
func (d *pageData) fillProject(key string) {
	if key == "" {
		return
	}
	for i := range d.AllGroups {
		if g := d.AllGroups[i]; g.Key() == key {
			d.Proj, d.ProjKey = &g, key
			d.Groups = []group{g}
			d.Title = g.Name
			return
		}
	}
}

// setPageURL sets the addresses of this view: PageURL (the ✕ and Cancelar of
// the modals), Qs (added to the forms, so that the answer comes back here)
// and ListURL (← Projetos, with the search).
func (d *pageData) setPageURL() {
	list := listQuery(d.Query, d.Filter)
	d.ListQuery = list
	d.ListURL = d.Base + "/projetos"
	if list != "" {
		d.ListURL += "?" + list
	}
	d.PageURL, d.Qs = d.ListURL, ""
	if d.Tab != "" {
		v, _ := url.ParseQuery(list)
		v.Set("aba", d.Tab)
		if d.ShowMissing {
			v.Set("ausentes", "1")
		}
		d.Qs = "?" + v.Encode()
		d.PageURL = d.Base + "/projetos" + d.Qs
	}
	if d.ProjKey != "" {
		v, _ := url.ParseQuery(list)
		v.Set("projeto", d.ProjKey)
		d.View.put(v)
		if d.ShowMissing {
			v.Set("ausentes", "1")
		}
		d.Qs = "?" + v.Encode()
		d.PageURL = d.Base + "/projetos" + d.Qs
	}
}

// OpenURL is Abrir: the page of the project, keeping the search of the list.
func (d pageData) OpenURL(g group) string {
	v, _ := url.ParseQuery(listQuery(d.Query, d.Filter))
	v.Set("projeto", g.Key())
	if d.ShowMissing {
		v.Set("ausentes", "1")
	}
	return d.Base + "/projetos?" + v.Encode()
}

// searchNote is what the search inside Proteger um projeto found.
func searchNote(typed string, plain []plainFound, groups []group, dir string) string {
	msg := searchResult(typed, dir, groups)
	switch len(plain) {
	case 0:
		return msg + " Nenhuma pasta com .env sem proteção."
	case 1:
		return msg + " 1 pasta tem .env sem proteção."
	}
	return msg + fmt.Sprintf(" %d pastas têm .env sem proteção.", len(plain))
}

// editBack is the query of the page Editar goes back to: the search and the
// filter of the list (doc 06 §31.3) and the project (§53).
func editBack(r *http.Request) string {
	v, _ := url.ParseQuery(listQuery(r.PostFormValue("q"), r.PostFormValue("filtro")))
	for k, vs := range placeQuery(r) {
		v[k] = vs
	}
	return v.Encode()
}

// withProject adds the project of the request to an address of Projetos that
// already has a query.
func withProject(r *http.Request) string {
	if v := placeQuery(r); len(v) > 0 {
		return "&" + v.Encode()
	}
	return ""
}
