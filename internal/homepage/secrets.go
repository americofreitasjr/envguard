package homepage

import (
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
)

// Segredos and the page of a project (doc 06 §66): the same tab is the same
// page in both. Segredos shows everything in the vault, each line with its
// project; the page of a project, only what is its own. The templates
// "variaveis", "seguros" and "chaves" are the only ones that draw a tab, and
// an action goes back to where it started.

// loose is the ?filtro= of Sem projeto, in Segredos.
const loose = "soltos"

// inTab is the project whose tab part the request is on, nil in Segredos.
func (s *Server) inTab(r *http.Request, part string) *RegProject {
	if q := r.URL.Query(); q.Get("parte") == part {
		return s.regProject(projectKey(q))
	}
	return nil
}

func tabOf(own string) string {
	if own == sshPage {
		return partKeys
	}
	return partSafe
}

// tabPage is the page of an action of the tab own (sshPage or safePage): the
// project's, when it was asked there.
func (s *Server) tabPage(r *http.Request, own string) string {
	if s.inTab(r, tabOf(own)) != nil {
		return "/projetos"
	}
	return own
}

// tabBack is tabPage as an address, with the project, the tab and the search:
// where an approval goes back to.
func (s *Server) tabBack(r *http.Request, own string) string {
	if s.inTab(r, tabOf(own)) != nil {
		return projectsPage(r)
	}
	q := r.URL.Query()
	if l := listQuery(q.Get("q"), q.Get("filtro")); l != "" {
		return own + "?" + l
	}
	return own
}

// withQuery adds one more value to an address that may already have a query.
func withQuery(target, key, value string) string {
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return target + sep + key + "=" + url.QueryEscape(value)
}

// tabAction is actionW for the actions of a tab.
func (s *Server) tabAction(host, base, own string, fn func(w http.ResponseWriter, r *http.Request) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.actionW(host, base, s.tabPage(r, own), fn)(w, r) }
}

// path is the address of the page without the query.
func (d pageData) path() string {
	switch d.Page {
	case "ssh":
		return sshPage
	case "seguros":
		return safePage
	}
	return "/projetos"
}

// At is the address of this page with one more value, such as the modal of a
// file; app, when given, is the application open when it comes back.
func (d pageData) At(app, key, value string) string {
	return withQuery(d.Base+d.path()+d.QsApp(app), key, value)
}

// With is this page with more values, in pairs.
func (d pageData) With(kv ...string) string {
	u := d.Base + d.path() + d.Qs
	for i := 0; i+1 < len(kv); i += 2 {
		u = withQuery(u, kv[i], kv[i+1])
	}
	return u
}

// ShowFind: a tab with something in it has the search.
func (d pageData) ShowFind() bool {
	if d.Searching() || d.Proj != nil && d.View.Part == "" && len(d.Proj.Rows) > 0 {
		return true
	}
	return slices.ContainsFunc(d.Tabs, func(t partTab) bool { return t.On && t.Count > 0 })
}

// Listed are the files of Variáveis in the page, in the project or in Segredos.
func (d pageData) Listed() []varLine {
	if d.Proj == nil {
		return d.VarLines
	}
	var out []varLine
	for _, ap := range d.AppGroups {
		for _, p := range ap.Rows {
			out = append(out, varRow(d, d.Proj, ap.Key, p))
		}
	}
	return out
}

// ProjName is the project of the page, "" in Segredos.
func (d pageData) ProjName() string {
	if d.Proj == nil || d.Proj.Project == nil {
		return ""
	}
	return d.Proj.Project.Name
}

// OnNav says whether key is the item of the menu of this page.
func (d pageData) OnNav(key string) bool {
	switch d.Page {
	case "projetos":
		if d.Tab != "" {
			return key == "segredos"
		}
	case "ssh", "seguros", "trocar":
		return key == "segredos"
	case "conferir":
		return key == "cofre"
	}
	return key == d.Page
}

// hiddenField is a value of the address the search keeps.
type hiddenField struct{ Name, Value string }

// FindBox is the search of a tab: by names, in the address.
type FindBox struct {
	Action, Name, Value, Hint string
	Keep                      []hiddenField
}

func (d pageData) FindBox() FindBox {
	b := FindBox{Action: d.Base + d.path(), Name: "q", Value: d.Query}
	switch {
	case d.Proj != nil:
		b.Name, b.Value = "busca", d.View.Find
		b.Hint = "Buscar aplicação, ambiente ou variável"
	case d.Tab != "":
		b.Hint = "Buscar arquivo, projeto ou variável"
	}
	switch {
	case d.Page == "ssh" || d.Proj != nil && d.View.Part == partKeys:
		b.Hint = "Buscar chave ou servidor"
	case d.Page == "seguros" || d.Proj != nil && d.View.Part == partSafe:
		b.Hint = "Buscar arquivo"
	}
	v, _ := url.ParseQuery(strings.TrimPrefix(d.Qs, "?"))
	v.Del(b.Name)
	v.Del("aberta")
	v.Del("todas")
	for k, vs := range v {
		b.Keep = append(b.Keep, hiddenField{k, vs[0]})
	}
	sort.Slice(b.Keep, func(i, j int) bool { return b.Keep[i].Name < b.Keep[j].Name })
	return b
}

// Finding is what is being searched, in lower case.
func (d pageData) finding() string {
	if d.Proj != nil {
		return strings.ToLower(d.View.Find)
	}
	return strings.ToLower(d.Query)
}

// Searching says whether a search or Sem projeto narrows the list.
func (d pageData) Searching() bool {
	return d.finding() != "" || d.Proj == nil && d.Filter == loose
}

// LooseURL is Sem projeto, and Todos when it is on.
func (d pageData) LooseURL() string {
	f := loose
	if d.Filter == loose {
		f = ""
	}
	v, _ := url.ParseQuery(listQuery(d.Query, f))
	if d.Tab != "" {
		v.Set("aba", d.Tab)
	}
	u := d.Base + d.path()
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return u
}

// menuLink is an item of Mais ações in Segredos.
type menuLink struct {
	Text, URL string
	Danger    bool
}

// fillSecrets sets what the three tabs of Segredos share: the tabs with how
// many, and Mais ações. The page of a project has its own.
func (s *Server) fillSecrets(d *pageData, files, missing int) {
	st := d.Status
	all := d.Base + "/projetos?aba=arquivos"
	tab := func(name, u string, n int, on bool) {
		d.Tabs = append(d.Tabs, partTab{Name: name, URL: u, Count: n, On: on})
	}
	if s.canOrganize(st) {
		n := len(s.Organize())
		if files += n; d.Tab != "" {
			d.Loose = n // all of them, whatever the search
		}
	}
	tab("Variáveis", all, files, d.Page == "projetos")
	if d.HasSafe {
		tab("Arquivos seguros", d.Base+safePage, len(s.Safe.List()), d.Page == "seguros")
	}
	if d.HasSSH {
		v := d.SSH
		if v == nil {
			x := s.SSH.View()
			v = &x
		}
		tab("Chaves SSH", d.Base+sshPage, len(v.Keys), d.Page == "ssh")
	}
	add := func(ok bool, text, u string) {
		if ok {
			d.Menu = append(d.Menu, menuLink{Text: text, URL: u})
		}
	}
	add(s.ProtectPlan != nil && s.Protect != nil && st.Configured, "Proteger uma pasta", all+"#proteger")
	add(d.CanExport && files > 0, "Baixar uma cópia de vários projetos", all+"#exportar")
	add(d.CanRotate && files > 0, "Trocar todas as chaves", d.Base+rotatePage)
	if d.ShowMissing {
		add(missing > 0, "Esconder arquivos que não existem mais", all)
	} else {
		add(missing > 0, "Mostrar arquivos que não existem mais", all+"&ausentes=1")
	}
	if s.canDelete(st) && files > 0 {
		d.Menu = append(d.Menu, menuLink{Text: "Excluir vários arquivos", URL: all + "#excluir", Danger: true})
	}
}

// countFiles counts the files of the index, for the tabs of the other pages.
func (s *Server) countFiles(st Status) (files, missing int) {
	list, _, _ := s.index(st, "")
	seen := map[string]bool{}
	for _, p := range list {
		switch {
		case p.Missing:
			missing++
		case !seen[p.File]:
			seen[p.File] = true
			files++
		}
	}
	return files, missing
}

// fillTab reads the search of Segredos → Arquivos seguros and Chaves SSH.
func (d *pageData) fillTab(r *http.Request) {
	if r != nil {
		d.Query, d.Filter = clip(strings.TrimSpace(r.URL.Query().Get("q")), 200), r.URL.Query().Get("filtro")
	}
	if l := listQuery(d.Query, d.Filter); l != "" {
		d.Qs = "?" + l
	}
	d.PageURL = d.Base + d.path() + d.Qs
}

// shows says whether a line of a tab is in the list: its project, the search
// and Sem projeto.
func (d *pageData) shows(ps []KeyProject, names ...string) bool {
	if d.Proj != nil {
		if !slices.ContainsFunc(ps, func(p KeyProject) bool { return p.ID == d.ProjKey }) {
			return false
		}
	} else {
		if d.Filter == loose && len(ps) > 0 {
			return false
		}
		for _, p := range ps {
			names = append(names, p.Name)
		}
	}
	return strings.Contains(strings.ToLower(strings.Join(names, "\n")), d.finding())
}

// showKeys sets Chaves SSH: d.SSH has every key, as the modals need them, and
// d.Keys the ones of the list.
func (d *pageData) showKeys() {
	d.Keys = nil
	for _, k := range d.SSH.Keys {
		if len(k.Projects) == 0 {
			d.Loose++
		}
		names := []string{k.Name, k.Type, k.File}
		for _, v := range k.Servers {
			names = append(names, v.Name, v.Addr, v.User)
		}
		if d.shows(k.Projects, names...) {
			d.Keys = append(d.Keys, k)
		}
	}
}

// others are the projects of ps other than the one of the page.
func others(ps []KeyProject, but string) []KeyProject {
	return slices.DeleteFunc(slices.Clone(ps), func(p KeyProject) bool { return p.ID == but })
}

// Elsewhere are the projects of a key or of a secure file, without the one of
// the page: what Excluir warns about.
func (d pageData) Elsewhere(ps []KeyProject) []KeyProject { return others(ps, d.ProjKey) }

func (d pageData) ElsewhereNames(ps []KeyProject) string {
	var out []string
	for _, p := range d.Elsewhere(ps) {
		out = append(out, p.Name)
	}
	return ListAnd(out)
}

// varLine is a file of Variáveis inside the page, for its template.
type varLine struct {
	D pageData
	G group
	P partRow
	// Key is the application open when an action comes back; Project and URL,
	// the project of the line, only in Segredos.
	Key, Project, URL string
}

func varRow(d pageData, g *group, key string, p partRow) varLine {
	return varLine{D: d, G: *g, P: p, Key: key}
}

// fillVariables sets the files of Segredos → Variáveis: the ones without a
// project first, then the others by project, with the same line of the page
// of the project.
func (d *pageData) fillVariables() {
	d.Loose = len(d.Organize)
	for _, f := range d.Organize {
		d.Lines = append(d.Lines, fileLine{Rel: f.Rel, File: f.File, Name: f.Name, Tag: f.Tag, Count: f.Count})
	}
	if d.Filter == loose {
		return
	}
	i := 0
	for _, g := range d.Groups {
		for _, rw := range g.Rows {
			name := g.Name
			if g.NoFolder {
				name = rw.Name
			}
			d.VarLines = append(d.VarLines, varLine{G: g, P: partRow{I: i, R: rw}, Project: rw.inProject(name), URL: d.OpenURL(g)})
			i++
		}
	}
	sort.SliceStable(d.VarLines, func(i, j int) bool {
		return strings.ToLower(d.VarLines[i].Project) < strings.ToLower(d.VarLines[j].Project)
	})
}

// On is the line with the page it is on.
func (v varLine) On(d pageData) varLine { v.D = d; return v }

// ActWith is the address of an action of the page with one more value.
func (d pageData) ActWith(action, key, value string) string {
	return withQuery(d.Base+action+d.Qs, key, value)
}

// projectLinks is a list of projects of a line, for its template.
type projectLinks struct {
	D        pageData
	Projects []KeyProject
	Part     string
}

func projLinks(d pageData, ps []KeyProject, part string) projectLinks {
	return projectLinks{D: d, Projects: ps, Part: part}
}

// In says whether the key is in the project id.
func (k SSHKey) In(id string) bool {
	return slices.ContainsFunc(k.Projects, func(p KeyProject) bool { return p.ID == id })
}
