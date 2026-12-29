package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Herdar variáveis de outro projeto (doc 06 §54, R57): each environment of a
// project also receives the variables of the environment of the same name in
// the projects it inherits from. Nothing is copied: the file of the origin is
// opened too, listed in the approval with its hash, and read again after it.
// Anything wrong with an origin stops the command: it never runs without the
// inherited variables.

// inheritWhere is where the person fixes the inheritance.
const inheritWhere = "Confira no EnvGuard: Projetos → Abrir → Mais ações → Herdar variáveis de…"

// inheritedEnv is one environment that another file inherits from.
type inheritedEnv struct {
	Project string // the origin's name
	Tag     string
	Path    string
	SHA256  string
	File    *envfile.File
}

// envName names an environment: "comuns · dev".
func envName(project, env string) string {
	if env == "" {
		env = "sem ambiente"
	}
	return project + " · " + env
}

func (e inheritedEnv) Label() string { return envName(e.Project, e.Tag) }

// inheritProject is the project of the registry that t belongs to; nil
// without one.
func (a *App) inheritProject(t encTarget) (*registry.Registry, string, *registry.Project) {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return nil, "", nil
	}
	if !t.InVault {
		if lk := a.regFind(filepath.Dir(t.Path)); lk.Project != nil {
			return reg, lk.ID, reg.Projects[lk.ID]
		}
		return nil, "", nil
	}
	best := ""
	for _, id := range reg.IDs() {
		p := reg.Projects[id]
		if p.Into == "" && vault.ValidEntry(p.Entry) && strings.HasPrefix(t.VaultRel, p.Entry+"/") &&
			(best == "" || len(p.Entry) > len(reg.Projects[best].Entry) ||
				// Two projects with one entry: the one that inherits decides.
				// Its origins are checked next; the other would drop the
				// inheritance without a word.
				len(p.Entry) == len(reg.Projects[best].Entry) && len(p.Inherit) > 0 && len(reg.Projects[best].Inherit) == 0) {
			best = id
		}
	}
	if best == "" {
		return nil, "", nil
	}
	return reg, best, reg.Projects[best]
}

// projectEnvs are the environments of a project, of all its applications.
func (a *App) projectEnvs(p *registry.Project) map[string]string {
	out := a.appEnvs(p, "")
	for _, app := range p.Apps() {
		for env, file := range a.appEnvs(p, app) {
			if out[env] == "" {
				out[env] = file
			}
		}
	}
	return out
}

// appEnvs are the environments of one application of a project, or of its
// files without one: environment → file.
// A file at the root of the project counts before the ones of its folders; an
// environment with two files at the same level is ambiguous and gives "".
func (a *App) appEnvs(p *registry.Project, app string) map[string]string {
	out := map[string]string{}
	entry := p.Entry
	if !vault.ValidEntry(entry) {
		return out
	}
	root := filepath.Join(a.vaultDir(), filepath.FromSlash(entry))
	atRoot := map[string]bool{}
	add := func(file string, top bool) {
		if rel, err := filepath.Rel(root, file); err != nil || p.App(filepath.ToSlash(rel)) != app {
			return
		}
		enc, _, err := readEnc(file)
		if err != nil {
			return
		}
		env := enc.Tag()
		if _, dup := out[env]; dup {
			if top == atRoot[env] {
				out[env] = ""
			}
			return
		}
		out[env], atRoot[env] = file, top
	}
	regular := func(p string) bool {
		info, err := os.Lstat(p)
		return err == nil && info.Mode().IsRegular()
	}
	for _, n := range encNames(root) {
		if p := filepath.Join(root, n); regular(p) {
			add(p, true)
		}
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && filepath.Dir(p) != root && strings.HasSuffix(p, ".enc") {
			add(p, false)
		}
		return nil
	})
	return out
}

// inheritedFor lists the environments that the file t, of environment env,
// inherits from, in the order that decides between two with the same variable.
// Any doubt is an error (doc 06 §54): a link not signed by one of the
// person's computers, an origin that is gone or that this computer does not
// open.
func (a *App) inheritedFor(t encTarget, env string) ([]inheritedEnv, error) {
	reg, id, p := a.inheritProject(t)
	if p == nil || len(p.Inherit) == 0 {
		return nil, nil
	}
	if !reg.ProjectOK(id) {
		return nil, fmt.Errorf("a herança de %s foi alterada fora do EnvGuard. %s, e salve de novo", p.Name, inheritWhere)
	}
	s, ok := a.regSigner()
	if !ok {
		return nil, errors.New("este computador ainda não foi configurado")
	}
	var out []inheritedEnv
	seen := map[string]bool{id: true} // a project never inherits from itself
	for _, h := range p.Inherit {
		if h.Skips(env) {
			continue
		}
		from, o := reg.Resolve(h.From)
		if o == nil {
			if h.Had(env) {
				return nil, fmt.Errorf("o ambiente %s herda variáveis de %s, que saiu do cofre. %s", envName(p.Name, env), h.Name, inheritWhere)
			}
			continue
		}
		if seen[from] || seen[originKey(from, h.App)] {
			continue
		}
		seen[originKey(from, h.App)] = true
		path, found := a.appEnvs(o, h.App)[env]
		if !found && !h.Had(env) {
			continue // the origin has no such environment yet
		}
		oname := originName(o.Name, h.App)
		name := envName(oname, env)
		switch {
		case !found:
			return nil, fmt.Errorf("o ambiente %s herda variáveis de %s, que não existe mais. %s", envName(p.Name, env), name, inheritWhere)
		case path == "":
			return nil, fmt.Errorf("o projeto %s, de onde %s herda variáveis, tem mais de um arquivo com o mesmo ambiente; dê um nome diferente a cada um", o.Name, p.Name)
		case !reg.ProjectOK(from) || reg.ByEntry(o.Entry) != from:
			return nil, fmt.Errorf("o projeto %s, de onde %s herda variáveis, foi alterado fora do EnvGuard. %s, e salve de novo", o.Name, p.Name, inheritWhere)
		}
		enc, data, err := readEnc(path)
		if err != nil {
			return nil, fmt.Errorf("não foi possível ler %s, de onde %s herda variáveis: %v", name, p.Name, err)
		}
		if keys := enc.PlainKeys(); len(keys) > 0 {
			return nil, fmt.Errorf("o ambiente %s, de onde %s herda variáveis, contém valores sem cifra (%s); proteja de novo no EnvGuard: Segredos → Mais ações → Proteger uma pasta", name, p.Name, strings.Join(keys, ", "))
		}
		if !slices.Contains(enc.Recipients, s.Recipient) {
			return nil, fmt.Errorf("este computador não tem acesso a %s, de onde %s herda variáveis; dê acesso em outro computador: EnvGuard → Cofre", name, p.Name)
		}
		out = append(out, inheritedEnv{Project: oname, Tag: env, Path: path, SHA256: sha256Hex(data), File: enc})
	}
	return out, nil
}

// inheritRef describes an origin in a request.
func (a *App) inheritRef(op string, e inheritedEnv) (request.FileRef, error) {
	r, err := request.NewWith(op, e.Path, nil, a.reqGit())
	if err != nil {
		return request.FileRef{}, err
	}
	if r.FileSHA256 != e.SHA256 {
		return request.FileRef{}, fmt.Errorf("%s mudou enquanto o pedido era preparado; tente de novo", e.Label())
	}
	return request.FileRef{Path: r.File, SHA256: r.FileSHA256, Tag: e.Tag, Label: e.Project, Changed: r.EncUncommitted}, nil
}

// addInherited puts in req, a run or an edit of t, what t inherits, and what
// changed in the inheritance since the last approved use of the file here.
func (a *App) addInherited(req *request.Request, t encTarget) ([]inheritedEnv, error) {
	envs, err := a.inheritedFor(t, req.Tag)
	if err != nil {
		return nil, err
	}
	for _, e := range envs {
		ref, err := a.inheritRef(req.Op, e)
		if err != nil {
			return nil, err
		}
		req.Inherits = append(req.Inherits, ref)
	}
	last := a.lastInherits(req.File)
	labels := map[string]bool{}
	for _, e := range envs {
		labels[e.Label()] = true
		if _, had := last[e.Path]; had {
			delete(last, e.Path)
			continue
		}
		req.InheritNew = append(req.InheritNew, e.Label())
	}
	for _, label := range last {
		if !labels[label] {
			req.InheritLost = append(req.InheritLost, label)
		}
	}
	sort.Strings(req.InheritLost)
	return envs, nil
}

// lastInherits is what the last approved run or edit of file in this computer
// inherited (path → name), from the audit; empty when it never ran here. No
// state besides the audit.
func (a *App) lastInherits(file string) map[string]string {
	last := map[string]string{}
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return last
	}
	pending := map[string]map[string]string{}
	for _, ev := range events {
		switch ev.Type {
		case "requested":
			op, _ := ev.Fields["op"].(string)
			f, _ := ev.Fields["file"].(string)
			if ev.RequestID == "" || (op != "run" && op != "edit") || !sameFile(f, file) {
				continue
			}
			got := map[string]string{}
			list, _ := ev.Fields["inherits"].([]any)
			for _, item := range list {
				m, _ := item.(map[string]any)
				p, _ := m["path"].(string)
				label, _ := m["label"].(string)
				env, _ := m["tag"].(string)
				if p != "" {
					got[p] = envName(label, env)
				}
			}
			pending[ev.RequestID] = got
		case "approved":
			if got, ok := pending[ev.RequestID]; ok {
				last = got
			}
		}
	}
	return last
}

// inheritedKV is one inherited variable, with the origin it came from.
type inheritedKV struct {
	envfile.KV
	From inheritedEnv
}

// openInherited reads the origins again after the approval and decrypts them:
// a file that is not the approved one denies everything.
func openInherited(envs []inheritedEnv, id age.Identity) ([]inheritedKV, error) {
	var out []inheritedKV
	seen := map[string]bool{}
	for _, e := range envs {
		data, err := os.ReadFile(e.Path)
		if err != nil || sha256Hex(data) != e.SHA256 {
			return nil, &release.DenyError{Reason: "arquivo alterado após a aprovação (" + e.Label() + ")"}
		}
		kvs, err := e.File.DecryptAll(id)
		if err != nil {
			return nil, fmt.Errorf("abrir %s: %w", e.Label(), err)
		}
		if why := notEnv(kvs); why != "" {
			return nil, &release.DenyError{Reason: why}
		}
		for _, kv := range kvs {
			if k := envKey(kv.Key); !seen[k] {
				seen[k] = true
				out = append(out, inheritedKV{KV: kv, From: e})
			}
		}
	}
	return out, nil
}

// envKey compares names of variables as the system does.
func envKey(k string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(k)
	}
	return k
}

// inheritedOnly are the inherited variables that own does not have: the
// file's own value always counts.
func inheritedOnly(own []envfile.KV, inh []inheritedKV) []envfile.KV {
	has := map[string]bool{}
	for _, kv := range own {
		has[envKey(kv.Key)] = true
	}
	var out []envfile.KV
	for _, kv := range inh {
		if !has[envKey(kv.Key)] {
			out = append(out, kv.KV)
		}
	}
	return out
}

// ---------------------------------------------------------------- the home

// inheritedNames are the variables file inherits, by name, for the page of
// the project; problem says why the inheritance does not work.
func (a *App) inheritedNames(file string) (vars []homepage.InheritedVar, problem string) {
	t, err := a.resolveEnc(file)
	if err != nil {
		return nil, ""
	}
	enc, _, err := readEnc(t.Path)
	if err != nil {
		return nil, ""
	}
	envs, err := a.inheritedFor(t, enc.Tag())
	if err != nil {
		return nil, sentence(err.Error())
	}
	has := map[string]bool{}
	for _, l := range enc.Vars() {
		has[envKey(l.Key)] = true
	}
	for _, e := range envs {
		for _, l := range e.File.Vars() {
			if k := envKey(l.Key); !has[k] {
				has[k] = true
				vars = append(vars, homepage.InheritedVar{Name: l.Key, From: e.Label()})
			}
		}
	}
	return vars, ""
}

// heirs names the environments that inherit from file, for the warning before
// it is deleted.
func (a *App) heirs(file string) []string {
	// Asked for every file of a page, and most vaults have no inheritance.
	if r, err := a.readRegistry(); err != nil || !inherits(r) {
		return nil
	}
	rel, ok := (&vault.Repo{Dir: a.vaultDir()}).Contains(file)
	if !ok {
		return nil
	}
	reg, id, p := a.inheritProject(encTarget{Path: file, InVault: true, VaultRel: rel})
	if p == nil {
		return nil
	}
	enc, _, err := readEnc(file)
	if err != nil || !sameFile(a.appEnvs(p, a.appOf(file))[enc.Tag()], file) {
		return nil
	}
	return a.heirEnvs(reg, id, a.appOf(file), enc.Tag())
}

// heirEnvs are the environments named env of the projects that inherit from
// the application app of project id.
func (a *App) heirEnvs(reg *registry.Registry, id, app, env string) []string {
	var out []string
	for _, hid := range reg.HeirsOf(id) {
		h := reg.Projects[hid]
		for _, in := range h.Inherit {
			if from, _ := reg.Resolve(in.From); from != id || in.App != app || in.Skips(env) {
				continue
			}
			if _, has := a.projectEnvs(h)[env]; has || in.Had(env) {
				out = append(out, envName(h.Name, env))
				break
			}
		}
	}
	return out
}

// entryHeirs names the projects that inherit from the one kept in entry.
func (a *App) entryHeirs(entry string) []string {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return nil
	}
	var out []string
	for _, id := range reg.HeirsOf(reg.ByEntry(entry)) {
		out = append(out, reg.Projects[id].Name)
	}
	return out
}

// inheritView is Herdar variáveis de… for project id: one line per project,
// with the environments the two have.
func (a *App) inheritView(id string) homepage.InheritView {
	var v homepage.InheritView
	reg, _, err := a.loadRegistry()
	if err != nil || reg.Projects[id] == nil {
		return v
	}
	p := reg.Projects[id]
	for _, hid := range reg.HeirsOf(id) {
		v.Heirs = append(v.Heirs, reg.Projects[hid].Name)
	}
	linked := map[string]registry.Inherit{}
	for _, h := range p.Inherit {
		from, o := reg.Resolve(h.From)
		switch {
		case o == nil:
			v.Gone = append(v.Gone, h.Name)
		case from != id:
			if _, dup := linked[originKey(from, h.App)]; !dup {
				linked[originKey(from, h.App)] = h
			}
		}
	}
	own := a.projectEnvs(p)
	for _, oid := range reg.IDs() {
		o := reg.Projects[oid]
		if oid == id || o.Into != "" {
			continue
		}
		for _, app := range a.originApps(o) {
			h, on := linked[originKey(oid, app)]
			if len(o.Inherit) > 0 && !on {
				continue
			}
			opt := homepage.InheritOption{ID: originKey(oid, app), Name: originName(o.Name, app), On: on}
			for _, env := range commonEnvs(own, a.appEnvs(o, app)) {
				opt.Envs = append(opt.Envs, homepage.InheritEnv{Name: env, On: !h.Skips(env)})
			}
			v.Options = append(v.Options, opt)
		}
	}
	return v
}

// originKey names an origin of the inheritance: a project, or one of its
// applications.
func originKey(id, app string) string {
	if app == "" {
		return id
	}
	return id + "/" + app
}

// originName is how the pages show it: "comuns", or "comuns · api".
func originName(project, app string) string {
	if app == "" {
		return project
	}
	return project + " · " + app
}

// originApps are what can be inherited from o: its files without an
// application, when there are some, and each application.
func (a *App) originApps(o *registry.Project) []string {
	apps := o.Apps()
	if len(apps) == 0 || len(a.appEnvs(o, "")) > 0 {
		return append([]string{""}, apps...)
	}
	return apps
}

// commonEnvs are the environments two projects have, without the ambiguous
// ones, in the order the pages list them.
func commonEnvs(a, b map[string]string) []string {
	var out []string
	for env, p := range a {
		if q, ok := b[env]; ok && p != "" && q != "" {
			out = append(out, env)
		}
	}
	homepage.SortTags(out)
	return out
}

// setInherit saves the inheritance of project id: choice has, for each origin
// marked, the environments checked. It needs no approval, as it reveals no
// value; the next use of each environment shows the change and asks for the
// full authentication (R57).
func (a *App) setInherit(id string, choice map[string][]string) (string, error) {
	var name string
	var from []string
	changed := false
	err := a.regUpdate(nil, "projetos: herança", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		name = p.Name
		if heirs := reg.HeirsOf(id); len(heirs) > 0 && len(choice) > 0 {
			return nil, fmt.Errorf("%s herda de %s; um projeto de onde outros herdam não pode herdar", reg.Projects[heirs[0]].Name, p.Name)
		}
		// The order decides between two origins with the same variable: the
		// ones already there keep their places, new ones go after them.
		old := map[string]registry.Inherit{}
		var order []string
		for _, h := range p.Inherit {
			if oid, o := reg.Resolve(h.From); o != nil && oid != id {
				if key := originKey(oid, h.App); old[key].From == "" {
					old[key] = h
					order = append(order, key)
				}
			}
		}
		for _, oid := range reg.IDs() {
			for _, app := range a.originApps(reg.Projects[oid]) {
				if key := originKey(oid, app); old[key].From == "" {
					order = append(order, key)
				}
			}
		}
		own := a.projectEnvs(p)
		sign := []string{id}
		var links []registry.Inherit
		known := 0
		for _, key := range order {
			oid, app, _ := strings.Cut(key, "/")
			checked, on := choice[key]
			if !on {
				continue
			}
			known++
			o := reg.Projects[oid]
			if oid == id || o == nil || o.Into != "" {
				return nil, errors.New("escolha o projeto na lista")
			}
			if len(o.Inherit) > 0 {
				return nil, fmt.Errorf("%s já herda de outro projeto e não pode ser origem", o.Name)
			}
			theirs := a.appEnvs(o, app)
			common := commonEnvs(own, theirs)
			h := registry.Inherit{From: oid, Name: o.Name, App: app}
			for _, env := range common {
				if slices.Contains(checked, env) {
					h.Envs = append(h.Envs, env)
				} else {
					h.Except = append(h.Except, env)
				}
			}
			if len(common) > 0 && len(h.Envs) == 0 {
				continue // every environment left out: the same as not marked
			}
			// Left out before and not in both projects now, or with two
			// files: stays out until the person checks it.
			for _, env := range old[key].Except {
				if !slices.Contains(common, env) {
					h.Except = append(h.Except, env)
				}
			}
			for env, path := range theirs {
				if path == "" && !slices.Contains(h.Except, env) {
					h.Except = append(h.Except, env)
				}
			}
			sort.Strings(h.Envs)
			sort.Strings(h.Except)
			links = append(links, h)
			from = append(from, originName(o.Name, app)+inheritEnvs(h.Envs))
			if !reg.ProjectOK(oid) {
				sign = append(sign, oid) // chosen by name in the page: confirmed
			}
		}
		if known != len(choice) {
			return nil, errors.New("escolha o projeto na lista")
		}
		changed = !slices.EqualFunc(p.Inherit, links, func(x, y registry.Inherit) bool {
			return x.From == y.From && x.App == y.App && x.Name == y.Name && slices.Equal(x.Envs, y.Envs) && slices.Equal(x.Except, y.Except)
		})
		p.Inherit = links
		return sign, nil
	})
	if err != nil {
		return "", err
	}
	if !changed {
		return "Nada mudou na herança de " + name + ".", nil
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "inherit", "project_id": id, "project_name": name, "inherits_from": from})
	if len(from) == 0 {
		return name + " não herda mais variáveis de outros projetos.", nil
	}
	return fmt.Sprintf("%s agora herda de %s. O próximo uso de cada ambiente avisa da mudança.", name, joinAnd(from)), nil
}

// inheritEnvs lists environments in a sentence: " (dev e prd)".
func inheritEnvs(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	names := make([]string, len(tags))
	for i, t := range tags {
		if names[i] = t; t == "" {
			names[i] = "sem ambiente"
		}
	}
	return " (" + joinAnd(names) + ")"
}

// joinAnd writes "a", "a e b" or "a, b e c".
func joinAnd(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " e " + s[len(s)-1]
}

// joinInherit is the inheritance of into after project from joined it: the
// links of from come along, only for its own environments (into is not from).
func joinInherit(reg *registry.Registry, into, from string, intoEnvs, fromEnvs []string) []registry.Inherit {
	var out []registry.Inherit
	has := map[string]bool{into: true, from: true}
	for _, h := range reg.Projects[into].Inherit {
		if id, _ := reg.Resolve(h.From); !has[id] && !has[originKey(id, h.App)] {
			has[originKey(id, h.App)] = true
			out = append(out, h)
		}
	}
	if len(reg.HeirsOf(into)) > 0 {
		return out // one level only: into is an origin
	}
	for _, h := range reg.Projects[from].Inherit {
		id, _ := reg.Resolve(h.From)
		if has[id] || has[originKey(id, h.App)] {
			continue
		}
		has[originKey(id, h.App)] = true
		h.Envs = slices.DeleteFunc(slices.Clone(h.Envs), func(t string) bool { return !slices.Contains(fromEnvs, t) })
		h.Except = slices.Clone(h.Except)
		for _, t := range intoEnvs {
			if !h.Skips(t) {
				h.Except = append(h.Except, t)
			}
		}
		out = append(out, h)
	}
	return out
}

// inherits reports whether any project inherits from another.
func inherits(r *registry.Registry) bool {
	for _, p := range r.Projects {
		if len(p.Inherit) > 0 {
			return true
		}
	}
	return false
}
