package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/logpage"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/safefiles"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// The Projetos page of the home over the registry (doc 06 §24.6-24.8).

// homeRegistry is what the pages show: the projects with their folders, the
// state of this machine's section and the migration, when it is due.
func (a *App) homeRegistry() homepage.RegView {
	var v homepage.RegView
	s, ok := a.regSigner()
	if !a.vaultRepo(nil).Exists() {
		return v
	}
	if !ok {
		v.Unread = a.signerError().Error()
		return v
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		v.Unread = err.Error()
		return v
	}
	mine, err := reg.Mine(s)
	if errors.Is(err, registry.ErrTampered) {
		v.Tampered = true
		mine = nil
	}
	names := loadComputerNames(a.vaultDir())
	machineName := func(key string, m *registry.Machine) string {
		if n := names[key]; n != "" {
			return n
		}
		if m != nil && m.Name != "" {
			return m.Name
		}
		return "outro computador"
	}
	byID := map[string]*homepage.RegProject{}
	// The name for the terminal, only when it is of one project.
	slug := func(p *registry.Project) string {
		if n := registry.Slug(p.Name); len(reg.BySlug(n)) == 1 {
			return n
		}
		return ""
	}
	// A key deleted since leaves its id behind: it is not shown.
	keys, _, _ := a.sshStore()
	attached := func(p *registry.Project) []string {
		return slices.DeleteFunc(slices.Clone(p.Keys), func(k string) bool { return keys == nil || keys.Keys[k] == nil })
	}
	for _, id := range reg.IDs() {
		p := reg.Projects[id]
		if p.Into != "" {
			continue
		}
		rp := &homepage.RegProject{ID: id, Name: p.Name, Entry: p.Entry, Default: p.Default, Unsigned: !reg.ProjectOK(id), Inherits: len(p.Inherit) > 0, Keys: attached(p), Slug: slug(p)}
		byID[id] = rp
	}
	machines := map[string]map[string]bool{}
	addFolder := func(key string, m *registry.Machine, f, id string, isMine bool) {
		rid, _ := reg.Resolve(id)
		rp := byID[rid]
		if rp == nil {
			return
		}
		rp.Folders = append(rp.Folders, homepage.RegFolder{Machine: machineName(key, m), Path: f, Mine: isMine})
		if machines[rid] == nil {
			machines[rid] = map[string]bool{}
		}
		machines[rid][key] = true
		if isMine {
			rp.Here = true
		}
	}
	if mine != nil {
		for _, f := range sortedKeys(mine.Folders) {
			addFolder(s.Recipient, mine, f, mine.Folders[f], true)
		}
	}
	// The files with an application or a folder of their own (doc 06 §61).
	repo := &vault.Repo{Dir: a.vaultDir()}
	for _, id := range reg.IDs() {
		rp, p := byID[id], reg.Projects[id]
		if rp == nil || !vault.ValidEntry(p.Entry) {
			continue
		}
		rp.Safe = p.Safe
		for _, file := range sortedKeys(p.Files) {
			rf := homepage.RegFile{File: repo.Path(p.Entry, filepath.FromSlash(file)), App: p.App(file)}
			rf.Folder, rf.Own = reg.FileFolder(mine, id, file)
			rp.Files = append(rp.Files, rf)
		}
		for _, f := range reg.FileFolders(mine, id) {
			if !mine.HasFolder(f) {
				addFolder(s.Recipient, mine, f, id, true)
				rp.Folders[len(rp.Folders)-1].Own = true
			}
		}
	}
	for _, key := range sortedKeys(reg.Machines) {
		if key == s.Recipient {
			continue
		}
		m := reg.Machines[key]
		for _, f := range sortedKeys(m.Folders) {
			addFolder(key, m, f, m.Folders[f], false)
		}
	}
	for _, id := range reg.IDs() {
		if rp := byID[id]; rp != nil {
			rp.Machines = len(machines[id])
			v.Projects = append(v.Projects, *rp)
		}
	}
	if !v.Tampered {
		v.Migrate = a.migratePlan(reg, mine)
	}
	return v
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// legacyFiles are ligacoes.json and padroes.json of this machine, if present.
func (a *App) legacyFiles() []string {
	var out []string
	for _, p := range []string{a.linksPath(), a.defaultsPath()} {
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// vaultEntries groups the vault files by entry (the project's vault folder):
// the longest known entry that contains each file, else local/<nome> or the
// first three parts (host/dono/repo).
func (a *App) vaultEntries(reg *registry.Registry, known map[string][]string) map[string]int {
	files := (&vault.Repo{Dir: a.vaultDir()}).Files()
	out := map[string]int{}
	for _, f := range files {
		dir := path.Dir(f)
		if sshkeys.InDir(f) {
			continue // the SSH keys have their own tab
		}
		if dir == safefiles.Dir {
			continue // and so do the secure files (doc 06 §62)
		}
		if dir == projects.OrganizeDir || strings.HasPrefix(dir, projects.OrganizeDir+"/") || dir == "." {
			continue
		}
		best := ""
		consider := func(e string) {
			if (dir == e || strings.HasPrefix(dir, e+"/")) && len(e) > len(best) {
				best = e
			}
		}
		for e := range known {
			consider(e)
		}
		for _, p := range reg.Projects {
			consider(p.Entry)
		}
		if best == "" {
			parts := strings.Split(dir, "/")
			n := 3
			if parts[0] == "local" {
				n = 2
			}
			if len(parts) < n {
				n = len(parts)
			}
			best = strings.Join(parts[:n], "/")
		}
		if vault.ValidEntry(best) {
			out[best]++
		}
	}
	return out
}

// migratePlan is the conference screen of the migration (doc 06 §24.8): due
// when this machine still has ligacoes.json or padroes.json, or has no
// section yet and the vault has files of a project not in the registry.
func (a *App) migratePlan(reg *registry.Registry, mine *registry.Machine) *homepage.MigratePlan {
	legacy := a.legacyFiles()
	if mine != nil && len(legacy) == 0 {
		return nil
	}
	_, known := a.vaultMap(nil)
	entries := a.vaultEntries(reg, known)
	if len(entries) == 0 && len(legacy) == 0 {
		return nil
	}
	// A computer configured with the vault of another one, on a version
	// that already has the registry, has nothing to migrate: every project
	// of the vault is in the registry, and its folders here come from Ligar
	// (achado 2 das telas da v0.5.0-rc.11).
	if len(legacy) == 0 {
		all := true
		for e := range entries {
			all = all && reg.ByEntry(e) != ""
		}
		if all {
			return nil
		}
	}
	defs := a.loadDefaults()
	plan := &homepage.MigratePlan{}
	for _, e := range sortedKeys(entries) {
		row := homepage.MigrateRow{Entry: e, Name: registry.NameFromEntry(e)}
		if id := reg.ByEntry(e); id != "" {
			row.Name, row.Exists, row.Default = reg.Projects[id].Name, true, reg.Projects[id].Default
		}
		row.Folders = append(row.Folders, known[e]...)
		seen := map[string]bool{}
		for dir, name := range defs {
			for _, f := range row.Folders {
				if vault.SameFolder(dir, f) || strings.HasPrefix(realPath(dir), realPath(f)+string(filepath.Separator)) {
					if !seen[name] {
						seen[name] = true
						row.Defaults = append(row.Defaults, name)
					}
				}
			}
		}
		sort.Strings(row.Defaults)
		if len(row.Defaults) == 1 && row.Default == "" {
			row.Default = row.Defaults[0]
		}
		plan.Rows = append(plan.Rows, row)
	}
	return plan
}

// migrate writes the plan into the registry, then removes ligacoes.json and
// padroes.json (doc 06 §24.8). choice holds the default picked for each
// entry whose folders had different ones.
func (a *App) migrate(choice map[string]string) (string, error) {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return "", err
	}
	s, ok := a.regSigner()
	if !ok {
		return "", errors.New("este computador ainda não foi configurado")
	}
	mine, err := reg.Mine(s)
	if err != nil {
		return "", tamperedError()
	}
	plan := a.migratePlan(reg, mine)
	if plan == nil {
		return "Os projetos já estão no novo formato.", nil
	}
	n := 0
	err = a.regUpdate(nil, "projetos: novo formato", func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		var changed []string
		n = 0
		for _, row := range plan.Rows {
			id := reg.ByEntry(row.Entry)
			if id == "" {
				id = registry.NewID()
				reg.Projects[id] = &registry.Project{Name: row.Name, Entry: row.Entry}
				changed = append(changed, id)
			}
			p := reg.Projects[id]
			def := row.Default
			if c, ok := choice[row.Entry]; ok {
				def = c
			}
			if def != "" && vault.ValidDefaultName(def) && p.Default != def {
				p.Default = def
				changed = append(changed, id)
			}
			for _, f := range row.Folders {
				mine.AddFolder(f, id)
			}
			n++
		}
		return changed, nil
	})
	if err != nil {
		return "", err
	}
	for _, p := range a.legacyFiles() {
		_ = os.Remove(p)
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "migrate", "projects": n})
	return fmt.Sprintf("Pronto: %d %s no novo formato, iguais em todos os computadores.", n, plural(n, "projeto", "projetos")), nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// count writes "1 arquivo" or "2 arquivos" (nada de "arquivo(s)").
func count(n int, one, many string) string {
	return logpage.Plural(n, one, many)
}

func (a *App) renameProject(id, name string) (string, error) {
	name = registry.CleanName(name)
	if name == "" {
		return "", errors.New("escreva um nome")
	}
	// The same name again (a form sent twice, B2 do manual) changes nothing
	// and says what the last rename did, never "X agora se chama X".
	if reg, _, err := a.loadRegistry(); err == nil {
		if p := reg.Projects[id]; p != nil && p.Into == "" && p.Name == name {
			if from := a.lastRename(id, name); from != "" {
				return fmt.Sprintf("%s agora se chama %s.", from, name), nil
			}
			return fmt.Sprintf("O projeto já se chama %s.", name), nil
		}
	}
	var old string
	err := a.regUpdate(nil, "projetos: renomear", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		old, p.Name = p.Name, name
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "rename", "project_id": id, "from": old, "to": name})
	return fmt.Sprintf("%s agora se chama %s.", old, name), nil
}

// joinProjects moves the files of from into the vault entry of into (nothing
// is decrypted; a name in both stops before anything changes), then records
// the join: the folders of every machine follow (doc 06 §24.6).
func (a *App) joinProjects(into, from string) (string, error) {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return "", err
	}
	pi, pf := reg.Projects[into], reg.Projects[from]
	if pi == nil || pf == nil || pi.Into != "" || pf.Into != "" {
		return "", errors.New("projeto fora da lista")
	}
	dev := a.loadDeviceQuiet()
	repo := a.vaultRepo(dev)
	moved := 0
	var movedFiles, movedFrom []string
	// One project keeps one default (doc 06 §24.5): the one of into, marked or
	// its .env.enc; the absorbed project's default only when into has none.
	effective := func(p *registry.Project) string {
		if p.Default != "" {
			return p.Default
		}
		if _, err := os.Stat(filepath.Join(repo.Dir, filepath.FromSlash(p.Entry), ".env.enc")); err == nil {
			return ".env.enc"
		}
		return ""
	}
	own, lost := effective(pi), effective(pf)
	intoEnvs, fromEnvs := slices.Sorted(maps.Keys(a.projectEnvs(pi))), slices.Sorted(maps.Keys(a.projectEnvs(pf)))
	kept := own
	if kept == "" {
		kept = lost
	}
	if msg := pairClash(a.namedFiles(into, pi), a.namedFiles(from, pf)); msg != "" && pf.Entry != pi.Entry {
		return "", fmt.Errorf("os dois projetos têm %s; mude a aplicação ou o ambiente de um deles antes de juntar", msg)
	}
	if pf.Entry == pi.Entry {
		intoEnvs = nil // the same files: every environment of from is one of into
	}
	if pf.Entry != pi.Entry {
		src := filepath.Join(repo.Dir, filepath.FromSlash(pf.Entry))
		dst := filepath.Join(repo.Dir, filepath.FromSlash(pi.Entry))
		type mv struct{ from, to string }
		var moves []mv
		var clash []string
		_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(src, p)
			to := filepath.Join(dst, rel)
			if _, err := os.Stat(to); err == nil {
				clash = append(clash, filepath.ToSlash(rel))
			}
			moves = append(moves, mv{p, to})
			return nil
		})
		if len(clash) > 0 {
			return "", fmt.Errorf("os dois projetos têm %s; exclua um deles antes de juntar (Excluir… na linha do arquivo)", strings.Join(clash, ", "))
		}
		var paths, gone, came []string
		for _, m := range moves {
			if err := os.MkdirAll(filepath.Dir(m.to), 0o700); err != nil {
				return "", err
			}
			if err := os.Rename(m.from, m.to); err != nil {
				return "", fmt.Errorf("não foi possível mover %s: %v", filepath.Base(m.from), err)
			}
			paths = append(paths, m.from, m.to)
			gone, came = append(gone, m.from), append(came, m.to)
			moved++
		}
		for d := src; d != repo.Dir && strings.HasPrefix(d, repo.Dir); d = filepath.Dir(d) {
			if os.Remove(d) != nil {
				break
			}
		}
		if len(paths) > 0 {
			a.commitVault(dev, "juntar", paths...)
		}
		// The index of the home knows files by the audit: the moved files
		// are listed under their new paths, and the old ones leave it
		// (achado 24 da bateria de QA).
		movedFiles, movedFrom = came, gone
	}
	err = a.regUpdate(dev, "projetos: juntar", func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		pi, pf := reg.Projects[into], reg.Projects[from]
		if pi == nil || pf == nil {
			return nil, errors.New("projeto fora da lista")
		}
		if pi.Default == "" && kept != ".env.enc" {
			pi.Default = kept
		}
		pi.Inherit = joinInherit(reg, into, from, intoEnvs, fromEnvs)
		pi.Attach(pf.Keys...)
		pi.AttachSafe(pf.Safe...)
		for _, file := range sortedKeys(pf.Files) {
			pi.TakeFile(file, pf.Files[file])
		}
		pf.Into, pf.Entry, pf.Inherit, pf.Keys, pf.Files, pf.Safe = into, pi.Entry, nil, nil, nil, nil
		for f, id := range mine.Folders {
			if id == from {
				mine.Folders[f] = into
			}
		}
		for fid, pl := range mine.Files {
			if pl.Project == from {
				pl.Project = into
				mine.Files[fid] = pl
			}
		}
		return []string{into, from}, nil
	})
	if err != nil {
		return "", err
	}
	fields := map[string]any{"action": "join", "project_id": into, "from_project": from, "moved": moved, "project_name": pi.Name, "from_name": pf.Name}
	if len(movedFiles) > 0 {
		fields["files"], fields["moved_from"] = movedFiles, movedFrom
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", fields)
	msg := fmt.Sprintf("%s foi juntado a %s.", pf.Name, pi.Name)
	if moved > 0 {
		msg = fmt.Sprintf("%s foi juntado a %s (%s).", pf.Name, pi.Name, count(moved, "arquivo", "arquivos"))
	}
	return msg + joinDefaultNote(pf.Name, own, lost), nil
}

// lastRename is the name project id had before it was last renamed to name,
// from the audit; "" when the audit does not say.
func (a *App) lastRename(id, name string) string {
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return ""
	}
	for i := len(events) - 1; i >= 0; i-- {
		f := events[i].Fields
		if events[i].Type != "projects" || f["action"] != "rename" || f["project_id"] != id {
			continue
		}
		from, _ := f["from"].(string)
		if f["to"] == name && from != name {
			return from
		}
		return ""
	}
	return ""
}

// joinDefaultNote says, after a join, which file stays the default of the
// project (one project has one default, doc 06 §24.5): own is the default the
// project that stays had (marked, or its .env.enc), lost the one of the
// project joined to it (from). The home shows this text as it is (novo 3 da
// terceira rodada e itens 1 e 3 do reteste).
func joinDefaultNote(from, own, lost string) string {
	switch {
	case lost == "" || own == lost:
		return ""
	case own == "":
		return fmt.Sprintf(" O ambiente padrão do projeto passa a ser %s, que era o de %s.", lost, from)
	}
	return fmt.Sprintf(" O ambiente padrão do projeto continua %s; o %s de %s deixou de ser o padrão (troque em Usar como ambiente padrão).", own, lost, from)
}

func (a *App) addProjectFolder(id, dir string) (string, error) {
	dir, err := checkFolder(dir)
	if err != nil {
		return "", err
	}
	var name string
	err = a.regUpdate(nil, "projetos: pasta "+filepath.Base(dir), func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		name = p.Name
		for _, pid := range reg.IDs() {
			if other := reg.Projects[pid]; pid != id && other.Into == "" && len(reg.PlacedAt(mine, pid, dir)) > 0 {
				return nil, fmt.Errorf("%s é a pasta de um arquivo de %s; escolha outra", dir, other.Name)
			}
		}
		mine.AddFolder(dir, id)
		return nil, nil
	})
	if err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "add_folder", "project_id": id, "folder": dir})
	return fmt.Sprintf("%s agora é uma pasta de %s neste computador: envguard run usa os arquivos do projeto ali.", dir, name), nil
}

func (a *App) removeProjectFolder(dir string) (string, error) {
	err := a.regUpdate(nil, "projetos: tirar pasta "+filepath.Base(dir), func(_ *registry.Registry, mine *registry.Machine) ([]string, error) {
		if !mine.RemoveFolder(dir) {
			return nil, errors.New("pasta fora da lista")
		}
		return nil, nil
	})
	if err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "remove_folder", "folder": dir})
	return fmt.Sprintf("%s saiu do projeto. Os arquivos continuam no cofre.", dir), nil
}

// resignRegistry signs again this machine's section after it was changed
// outside EnvGuard (doc 06 §24.3): an approval with full authentication that
// lists the folders, like a configuration change.
// It runs from the home, in its window (doc 06 §29.2): the result goes back
// to Projetos.
func (a *App) resignRegistry(w *homepage.Window) (string, error) {
	return a.withHomeWindow(w, "Pronto: as pastas deste computador voltam a valer.", "as pastas não foram gravadas de novo", func(b *App) int {
		return b.resignRegistryNow()
	})
}

func (a *App) resignRegistryNow() int {
	fail := func(msg string) int {
		fmt.Fprintln(a.stderr(), "erro: "+msg)
		return 1
	}
	s, ok := a.regSigner()
	if !ok {
		return fail("este computador ainda não foi configurado")
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return fail(err.Error())
	}
	m := reg.Machines[s.Recipient]
	if m == nil {
		return fail("este computador não tem pastas no registro de projetos")
	}
	req, err := a.pageReq(request.NewNoFile("projects", []string{"envguard", "app", "regravar pastas"}))
	if err != nil {
		return fail(err.Error())
	}
	for _, f := range sortedKeys(m.Folders) {
		req.Files = append(req.Files, request.FileRef{Path: f})
	}
	// Which file uses each folder of its own (doc 06 §61).
	for _, id := range reg.IDs() {
		p := reg.Projects[id]
		for _, file := range sortedKeys(p.Files) {
			if f, _ := reg.FileFolder(m, id, file); f != "" {
				req.Files = append(req.Files, request.FileRef{Path: f + " (" + originName(p.Name, p.App(file)) + " · " + path.Base(file) + ")"})
			}
		}
	}
	return a.authorizeRequest(req, "projects", func() (map[string]any, error) {
		unlock := a.lockVault()
		defer unlock()
		reg, _, err := a.loadRegistry()
		if err != nil {
			return nil, err
		}
		cur := reg.Machines[s.Recipient]
		if cur == nil || !maps.Equal(cur.Folders, m.Folders) || !maps.Equal(cur.Files, m.Files) {
			return nil, errors.New("as pastas mudaram durante a aprovação; confira de novo")
		}
		reg.Sign(s)
		if err := reg.Save(a.vaultDir()); err != nil {
			return nil, err
		}
		a.regInvalidate()
		if a.send != nil {
			a.send.commit("projetos: gravar de novo as pastas deste computador", registry.File) // doc 06 §25.8
		} else if err := a.vaultRepo(a.loadDeviceQuiet()).Commit("projetos: gravar de novo as pastas deste computador", []string{registry.File}); err != nil {
			return nil, err
		}
		return map[string]any{"action": "resign", "folders": len(cur.Folders)}, nil
	})
}

// realPath resolves links in the longest part of p that exists, so a folder
// that is gone (or not created yet) still compares with its parent (on macOS,
// /var is a link to /private/var).
func realPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for dir := p; ; {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}
