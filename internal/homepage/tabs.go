package homepage

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

// The page of a project in tabs (doc 06 §65): Variáveis, Arquivos seguros and
// Chaves SSH. In Variáveis each application opens and closes, and a long list
// has a search. What is shown lives only in the address of the page.

const (
	partSafe = "seguros"
	partKeys = "chaves"
	// noApp is the ?aberta= of the files without an application: never the
	// name of one, which has no dot.
	noApp = "."
	// foldOver: with more files than this, the applications start closed and
	// the search shows.
	foldOver = 6
)

// projView is what the address says of the page of a project.
type projView struct {
	Part string // "", partSafe or partKeys
	Open string // the application left open by the last action
	Find string // Buscar no projeto
	All  bool   // Abrir todas
}

func readProjView(q url.Values) projView {
	v := projView{Open: clip(q.Get("aberta"), 64), Find: clip(strings.TrimSpace(q.Get("busca")), 200), All: q.Get("todas") == "1"}
	if p := q.Get("parte"); p == partSafe || p == partKeys {
		v.Part = p
	}
	return v
}

// clip cuts s at n bytes, never in the middle of a letter; what is not text
// is dropped.
func clip(s string, n int) string {
	if !utf8.ValidString(s) {
		return ""
	}
	if len(s) > n {
		s = s[:n]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return s
}

// put adds the view to the query of an address.
func (v projView) put(q url.Values) {
	for k, s := range map[string]string{"parte": v.Part, "aberta": v.Open, "busca": v.Find} {
		if s != "" {
			q.Set(k, s)
		}
	}
	if v.All {
		q.Set("todas", "1")
	}
}

// openApp makes the page an action goes back to show the application app.
func openApp(r *http.Request, app string) {
	q := r.URL.Query()
	if projectKey(q) == "" {
		return
	}
	q.Set("aberta", appKey(app))
	r.URL.RawQuery = q.Encode()
}

func appKey(app string) string {
	if app == "" {
		return noApp
	}
	return app
}

// partTab is one tab of the page of a project.
type partTab struct {
	Name, URL string
	Count     int
	On        bool
}

// partRow is a file of Variáveis: I is its place in Proj.Rows, and Found the
// variables the search matched.
type partRow struct {
	I     int
	R     row
	Found string
}

// appGroup is an application in Variáveis; Name is "" when the project has
// none, and then the files are a plain list.
type appGroup struct {
	Key, Name string
	Rows      []partRow
	Tags      []string
	Warn      []string
	Open      bool
}

// Untagged is how many files have no environment, 0 for a single one: the
// line of the application then says only "sem ambiente".
func (g appGroup) Untagged() int {
	n := 0
	for _, rw := range g.Rows {
		if rw.R.Tag == "" && !rw.R.Missing {
			n++
		}
	}
	if n == 1 {
		return 0
	}
	return n
}

// fillParts fills the tabs and the applications of the project shown.
func (d *pageData) fillParts() {
	if d.Proj == nil {
		return
	}
	v := &d.View
	files := 0
	for _, rw := range d.Proj.Rows {
		if !rw.Missing {
			files++
		}
	}
	safe, keys := d.Proj.Project != nil && d.HasSafe, d.Proj.Project != nil && d.CanKeys
	if v.Part == partSafe && !safe || v.Part == partKeys && !keys {
		v.Part = ""
	}
	if safe || keys {
		tab := func(part, name string, n int) {
			q := url.Values{"projeto": {d.ProjKey}}
			if d.ListQuery != "" {
				q, _ = url.ParseQuery(d.ListQuery)
				q.Set("projeto", d.ProjKey)
			}
			if part != "" {
				q.Set("parte", part)
			}
			d.Tabs = append(d.Tabs, partTab{Name: name, URL: d.Base + "/projetos?" + q.Encode(), Count: n, On: v.Part == part})
		}
		tab("", "Variáveis", files)
		if safe {
			tab(partSafe, "Arquivos seguros", len(d.ProjSafe))
		}
		if keys {
			tab(partKeys, "Chaves SSH", len(d.ProjKeys))
		}
	}

	d.Long = len(d.Proj.Rows) > foldOver
	if !d.Long {
		v.Find = ""
	}
	find, apps, found := strings.ToLower(v.Find), d.Proj.HasApps(), 0
	for i, rw := range d.Proj.Rows {
		vars, ok := rw.find(find)
		if !ok {
			continue
		}
		found++
		key, name := "", ""
		if apps {
			key, name = appKey(rw.App), rw.App
			if name == "" {
				name = "Sem aplicação"
			}
		}
		if n := len(d.AppGroups); n == 0 || d.AppGroups[n-1].Key != key {
			d.AppGroups = append(d.AppGroups, appGroup{Key: key, Name: name})
		}
		g := &d.AppGroups[len(d.AppGroups)-1]
		g.Rows = append(g.Rows, partRow{I: i, R: rw, Found: vars})
		if rw.Missing {
			continue
		}
		if !slices.Contains(g.Tags, rw.Tag) {
			g.Tags = append(g.Tags, rw.Tag)
		}
		warn := rw.Warn
		if rw.InheritProblem != "" {
			warn = append(slices.Clone(warn), "variáveis herdadas não abrem")
		}
		for _, w := range warn {
			if !slices.Contains(g.Warn, w) {
				g.Warn = append(g.Warn, w)
			}
		}
	}
	d.Folds = d.Long && len(d.AppGroups) > 1 && find == ""
	for i := range d.AppGroups {
		d.AppGroups[i].Open = !d.Folds || v.All || d.AppGroups[i].Key == v.Open
	}
	if find != "" {
		d.FoundText = plural(found, "resultado", "resultados") + "."
	}
}

// find says whether the file matches the search, by names only: application,
// environment, file and variables. vars are the variables that matched.
func (r row) find(q string) (vars string, ok bool) {
	if q == "" {
		return "", true
	}
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	var names []string
	for _, v := range r.Vars {
		if has(v) {
			names = append(names, v)
		}
	}
	for _, v := range r.Inherited {
		if has(v.Name) {
			names = append(names, v.Name)
		}
	}
	const show = 3
	if n := len(names) - show; n > 0 {
		names = append(names[:show:show], fmt.Sprintf("e mais %d", n))
		vars = strings.Join(names[:show], ", ") + " " + names[show]
	} else {
		vars = strings.Join(names, ", ")
	}
	return vars, len(names) > 0 || has(r.App) || has(r.Tag) || has(r.Base) || r.Dir == "" && has(r.Name)
}

// At is the address of this page with one more value, such as the modal of a
// file; app, when given, is the application open when it comes back.
func (d pageData) At(app, key, value string) string {
	return d.Base + "/projetos" + d.QsApp(app) + "&" + key + "=" + url.QueryEscape(value)
}

// QsApp is Qs with the application app open.
func (d pageData) QsApp(app string) string {
	if app == "" || d.ProjKey == "" {
		return d.Qs
	}
	v, _ := url.ParseQuery(strings.TrimPrefix(d.Qs, "?"))
	v.Set("aberta", app)
	return "?" + v.Encode()
}

// AllURL is Abrir todas and Recolher todas.
func (d pageData) AllURL() string {
	v, _ := url.ParseQuery(strings.TrimPrefix(d.Qs, "?"))
	v.Del("aberta")
	if v.Del("todas"); !d.View.All {
		v.Set("todas", "1")
	}
	return d.Base + "/projetos?" + v.Encode()
}

// NoFindURL is Limpar a busca.
func (d pageData) NoFindURL() string {
	v, _ := url.ParseQuery(strings.TrimPrefix(d.Qs, "?"))
	v.Del("busca")
	return d.Base + "/projetos?" + v.Encode()
}
