package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Projeto pelo nome (doc 06 §59): a project is a record with a name; the
// folder of each computer is optional and only a shortcut. run and edit take
// the project by its name from any folder: loja, or loja:prd.

// isProjectRef tells "projeto:ambiente" from a file name.
//
// projeto/aplicação and projeto/aplicação:ambiente too (doc 06 §61.3), but
// not a path: C:/x, ./x and pasta/.env.enc.
func isProjectRef(arg string) bool {
	if strings.Contains(arg, `\`) {
		return false
	}
	name, env, named := cutLast(arg, ":")
	project, app, hasApp := strings.Cut(name, "/")
	if !hasApp {
		return named && !strings.Contains(env, "/")
	}
	return !strings.Contains(env, "/") && registry.Slug(project) != "" && !strings.HasPrefix(project, ".") && envfile.IsTag(strings.ToLower(app))
}

// pickNamed is pickEnc for what is typed before the --: nothing (the folder's
// default), an environment of the folder's project, a project, or
// project:environment. When the word is both, the environment of the folder
// wins: a project created later never changes what a command already uses.
func (a *App) pickNamed(file, arg string, explicit bool, cmd string) (encTarget, bool, error) {
	t, byDefault, err := a.pickNamedHere(file, arg, explicit, cmd)
	var none noEnvError
	if errors.As(err, &none) && a.vaultNews() {
		return a.pickNamedHere(file, arg, explicit, cmd)
	}
	return t, byDefault, err
}

func (a *App) pickNamedHere(file, arg string, explicit bool, cmd string) (encTarget, bool, error) {
	if explicit || arg == "" {
		return a.pickEnc(file, "", explicit, cmd)
	}
	if name, env, ok := cutLast(arg, ":"); ok {
		tag, err := envfile.NormalizeTag(env)
		if err != nil || tag == "" || name == "" {
			return encTarget{}, false, fmt.Errorf("%q não é projeto:ambiente; por exemplo, loja:dev ou loja/api:dev", arg)
		}
		name, app, err := cutApp(name)
		if err != nil {
			return encTarget{}, false, err
		}
		return a.pickProject(name, app, tag, cmd)
	}
	if strings.Contains(arg, "/") {
		name, app, err := cutApp(arg)
		if err != nil {
			return encTarget{}, false, err
		}
		return a.pickProject(name, app, "", cmd)
	}
	tag, err := envfile.NormalizeTag(arg)
	if err != nil {
		tag = ""
	}
	var missing error
	if tag != "" {
		t, byDefault, err := a.pickEnc(file, tag, false, cmd)
		var none noEnvError
		if err == nil || !errors.As(err, &none) {
			return t, byDefault, err
		}
		missing = err
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return encTarget{}, false, err
	}
	if len(reg.BySlug(arg)) == 0 && missing != nil {
		return encTarget{}, false, missing
	}
	return a.pickProject(arg, "", "", cmd)
}

// cutApp cuts projeto/aplicação; app is "" without one.
func cutApp(s string) (name, app string, err error) {
	name, app, has := strings.Cut(s, "/")
	if !has {
		return s, "", nil
	}
	if app, err = normalizeApp(app); err != nil || app == "" || name == "" {
		return "", "", fmt.Errorf("%q não é projeto/aplicação; por exemplo, loja/api:dev", s)
	}
	return name, app, nil
}

// cutLast cuts s around the last sep.
func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// pickProject is the file of the project called ref with the environment env,
// or its default without one; app, when set, is its application. It never guesses: no default is an error with
// the commands that work.
func (a *App) pickProject(ref, app, env, cmd string) (encTarget, bool, error) {
	fail := func(format string, args ...any) (encTarget, bool, error) {
		return encTarget{}, false, fmt.Errorf(format, args...)
	}
	if a.regTampered() {
		return encTarget{}, false, tamperedError()
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return encTarget{}, false, err
	}
	ids := reg.BySlug(ref)
	switch {
	case len(ids) == 0:
		var names []string
		for _, id := range reg.IDs() {
			if p := reg.Projects[id]; p.Into == "" && registry.Slug(p.Name) != "" {
				names = append(names, registry.Slug(p.Name))
			}
		}
		if len(names) == 0 {
			return encTarget{}, false, noEnvError(fmt.Sprintf("nenhum projeto se chama %s; crie um no EnvGuard: Segredos → Projetos → Novo projeto", ref))
		}
		slices.Sort(names)
		return encTarget{}, false, noEnvError(fmt.Sprintf("nenhum projeto se chama %s; os seus projetos: %s", ref, strings.Join(names, ", ")))
	case len(ids) > 1:
		return fail("mais de um projeto se chama %s; troque o nome de um deles no EnvGuard: Segredos → Projetos → Abrir → Mais ações → Renomear o projeto", ref)
	}
	id, p := ids[0], reg.Projects[ids[0]]
	if !reg.ProjectOK(id) {
		// The name decides which secrets go: one changed in the repository by
		// someone else must not (R62).
		return fail("o nome ou o ambiente padrão de %s pode ter sido mudado fora do EnvGuard; confira em Segredos → Projetos → Abrir", p.Name)
	}
	files := a.namedFiles(id, p)
	if app != "" {
		var apps []string
		for _, f := range files {
			if f.App != "" && !slices.Contains(apps, f.App) {
				apps = append(apps, f.App)
			}
		}
		if !slices.Contains(apps, app) {
			slices.Sort(apps)
			if len(apps) == 0 {
				return fail("o projeto %s não tem aplicações; use %s:<ambiente>", p.Name, registry.Slug(p.Name))
			}
			return fail("o projeto %s não tem a aplicação %s; ele tem: %s", p.Name, app, strings.Join(apps, ", "))
		}
		files = slices.DeleteFunc(files, func(f protectedFile) bool { return f.App != app })
	}
	pick := func(match func(protectedFile) bool) (hit []protectedFile) {
		for _, f := range files {
			if match(f) {
				hit = append(hit, f)
			}
		}
		if slices.ContainsFunc(hit, func(f protectedFile) bool { return f.App != hit[0].App }) {
			return hit // of two applications: the person says which
		}
		// The files at the top of the project come before the ones of its
		// subfolders, as in the inheritance.
		if top := slices.DeleteFunc(slices.Clone(hit), func(f protectedFile) bool { return strings.Contains(f.Name, "/") }); len(top) > 0 {
			return top
		}
		return hit
	}
	slug, bin := registry.Slug(p.Name), instance.Command()
	if app != "" {
		slug += "/" + app
	}
	var tags []string
	for _, f := range files {
		if f.Tag != "" && !slices.Contains(tags, f.Tag) {
			tags = append(tags, f.Tag)
		}
	}
	slices.Sort(tags)
	usage := func(tag string) string {
		if cmd == "run" {
			return bin + " run " + slug + ":" + tag + " -- <comando>"
		}
		return bin + " " + cmd + " " + slug + ":" + tag
	}
	if len(files) == 0 {
		return fail("o projeto %s ainda não tem arquivos; anexe no EnvGuard: Segredos → Projetos → Abrir → Anexar arquivos", p.Name)
	}
	done := func(f protectedFile, byDefault bool) (encTarget, bool, error) {
		f.Target.ByName = p
		return f.Target, byDefault, nil
	}
	if env != "" {
		switch hit := pick(func(f protectedFile) bool { return f.Tag == env }); {
		case len(hit) == 1:
			return done(hit[0], false)
		case len(hit) > 1 && slices.ContainsFunc(hit, func(f protectedFile) bool { return f.App != hit[0].App }):
			return fail("mais de uma aplicação de %s tem o ambiente %s; diga qual: %s", p.Name, env, nameCommands(p, hit, cmd))
		case len(hit) > 1:
			return fail("mais de um arquivo de %s tem o ambiente %s; troque o ambiente de um deles no EnvGuard", p.Name, env)
		case len(tags) > 0:
			return fail("o projeto %s não tem o ambiente %s; ele tem: %s", p.Name, env, strings.Join(tags, ", "))
		}
		return fail("nenhum arquivo do projeto %s tem um ambiente; dê um no EnvGuard: Segredos → Projetos → Abrir", p.Name)
	}
	marked := p.Default
	if marked == "" {
		marked = ".env.enc"
	}
	if hit := pick(func(f protectedFile) bool { return f.Name == marked }); len(hit) == 1 {
		return done(hit[0], true)
	}
	if app != "" && len(files) == 1 {
		return done(files[0], false)
	}
	if app == "" && slices.ContainsFunc(files, func(f protectedFile) bool { return f.App != "" }) {
		return fail("o projeto %s não tem ambiente padrão; diga a aplicação e o ambiente: %s", p.Name, nameCommands(p, files, cmd))
	}
	if len(tags) > 0 {
		return fail("o projeto %s não tem ambiente padrão; diga qual: %s (ambientes: %s)", p.Name, usage(tags[0]), strings.Join(tags, ", "))
	}
	return fail("o projeto %s não tem ambiente padrão; marque um no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Usar como ambiente padrão", p.Name)
}

// namedFiles are the protected files of a project, by its folder here (which
// may still hold files out of the vault) or, without one, by its place in
// the vault. Name is the path inside the project, with /.
func (a *App) namedFiles(id string, p *registry.Project) []protectedFile {
	var out []protectedFile
	have := map[string]bool{}
	add := func(f protectedFile) {
		if !have[f.Name] {
			have[f.Name] = true
			if f.Target.InVault {
				f.App = p.App(f.Name)
			}
			out = append(out, f)
		}
	}
	if reg, mine := a.myRegistry(); mine != nil {
		for _, folder := range sortedKeys(mine.Folders) {
			if rid, _ := reg.Resolve(mine.Folders[folder]); rid == id {
				for _, f := range a.inDir(folder).projectFiles(folder) {
					add(f)
				}
				break
			}
		}
	}
	if !vault.ValidEntry(p.Entry) {
		return out
	}
	root := filepath.Join(a.vaultDir(), filepath.FromSlash(p.Entry))
	_ = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".enc") {
			return nil
		}
		enc, _, err := readEnc(file)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		add(protectedFile{Name: rel, Tag: enc.Tag(), Target: encTarget{Path: file, InVault: true, VaultRel: p.Entry + "/" + rel}})
		return nil
	})
	return out
}

// ---------------------------------------------------------------- the record

// newProject registers a project by its name; dir, a folder of this
// computer, is optional. It gives the project's id.
func (a *App) newProject(name, dir string) (string, error) {
	if name = registry.CleanName(name); name == "" {
		return "", errors.New("escreva o nome do projeto")
	}
	if registry.Slug(name) == "" {
		return "", errors.New("o nome precisa ter pelo menos uma letra ou um número")
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	entry, folder := "", ""
	if strings.TrimSpace(dir) != "" {
		if dir, err = checkFolder(dir); err != nil {
			return "", err
		}
		folder = dir
		// The project of a repository keeps the repository's place in the
		// vault, so that the other computers find it by the folder.
		if e, root := a.projectEntry(dir); e != "" && samePath(root, dir) {
			entry = e
		}
	}
	links := a.loadLinks()
	var id string
	err = a.regUpdate(dev, "projetos: novo", func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		if ids := reg.BySlug(name); len(ids) > 0 {
			return nil, fmt.Errorf("já existe um projeto chamado %s; escolha outro nome", reg.Projects[ids[0]].Name)
		}
		if entry != "" {
			if other := reg.ByEntry(entry); other != "" {
				return nil, fmt.Errorf("esta pasta já é do projeto %s", reg.Projects[other].Name)
			}
		} else {
			entry = a.freeEntry(reg, links, name)
		}
		id = registry.NewID()
		reg.Projects[id] = &registry.Project{Name: name, Entry: entry}
		if folder != "" {
			mine.AddFolder(folder, id)
		}
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	fields := map[string]any{"action": "create", "project_id": id, "project_name": name}
	if folder != "" {
		fields["folder"] = folder
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", fields)
	return id, nil
}

// freeEntry is a place in the vault that nothing uses for a project called
// name: files already there would come into the project by themselves.
func (a *App) freeEntry(reg *registry.Registry, links map[string]string, name string) string {
	base := vault.LocalEntry(registry.Slug(name))
	if base == "" {
		base = "local/projeto"
	}
	used := func(e string) bool {
		for _, p := range reg.Projects {
			if strings.EqualFold(p.Entry, e) {
				return true
			}
		}
		_, linked := links[e]
		_, err := os.Lstat(filepath.Join(a.vaultDir(), filepath.FromSlash(e)))
		return linked || err == nil
	}
	e := base
	for n := 2; used(e); n++ {
		e = fmt.Sprintf("%s-%d", base, n)
	}
	return e
}

// confirmProject signs the project's record again as it is, after the person
// checked its name and default.
func (a *App) confirmProject(id string) (string, error) {
	var name string
	err := a.regUpdate(nil, "projetos: conferido", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		name = p.Name
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "confirm", "project_id": id, "project_name": name})
	return name + " conferido.", nil
}

// projectKeys attaches SSH keys to a project, or takes one out. It only
// organizes: no key is opened and no access changes.
func (a *App) projectKeys(id string, add []string, drop string) (string, error) {
	st, _, err := a.sshStore()
	if err != nil {
		return "", err
	}
	for _, k := range add {
		if st.Keys[k] == nil {
			return "", errors.New("chave fora da lista")
		}
	}
	var name string
	err = a.regUpdate(nil, "projetos: chaves SSH", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		name = p.Name
		p.Attach(add...)
		if drop != "" {
			p.Detach(drop)
		}
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	action := "attach_key"
	if drop != "" {
		action = "detach_key"
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": action, "project_id": id, "project_name": name})
	if drop != "" {
		return "A chave saiu de " + name + ". Ela continua em Chaves SSH.", nil
	}
	return count(len(add), "chave anexada a ", "chaves anexadas a ") + name + ".", nil
}

// detachFile takes a file out of its project: it goes, still encrypted, to
// the files without a project. Nothing is deleted.
func (a *App) detachFile(file string) (string, error) {
	file = filepath.Clean(file)
	repo := &vault.Repo{Dir: a.vaultDir()}
	rel, inVault := repo.Contains(file)
	vf, known := a.vaultFileOf(file)
	if !inVault || !known || strings.HasPrefix(rel, projects.OrganizeDir+"/") {
		return "", errors.New("só arquivos de um projeto do cofre podem ser desanexados")
	}
	if _, _, err := readEnc(file); err != nil {
		return "", err
	}
	if heirs := a.heirs(file); len(heirs) > 0 {
		return "", fmt.Errorf("%s herda variáveis deste arquivo; tire a herança antes de desanexar", strings.Join(heirs, ", "))
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(repo.Dir, projects.OrganizeDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("erro ao criar a pasta no cofre: %v", err)
	}
	name := freeName(dir, strings.TrimSuffix(filepath.Base(file), ".enc"), nil)
	dst := filepath.Join(dir, name)
	if err := os.Rename(file, dst); err != nil {
		return "", fmt.Errorf("não foi possível desanexar: %v", err)
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "detach_file", "project_name": vf.Name, "moved_from": []string{file}, "to": name})
	a.captured(func(sub *App) int { sub.commitMove(dev, "desanexar", dst, file); return 0 })
	a.forgetFiles(file)
	msg := fmt.Sprintf("%s saiu de %s. Ele continua cifrado em Arquivos, sem projeto.", filepath.Base(file), vf.Name)
	// A default that names a file no longer there would only warn.
	if reg, _, err := a.loadRegistry(); err == nil {
		if id := reg.ByEntry(vf.Entry); id != "" && reg.Projects[id].Default == vf.Rel {
			if err := a.regUpdate(dev, "projetos: sem padrão", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
				if p := reg.Projects[id]; p != nil && p.Default == vf.Rel {
					p.Default = ""
					return []string{id}, nil
				}
				return nil, nil
			}); err == nil {
				msg += " " + vf.Name + " ficou sem ambiente padrão."
			}
		}
	}
	return msg, nil
}

// projectDefault marks a file of the project as its default, with or without
// a folder in this computer (doc 06 §59).
func (a *App) projectDefault(id, file string) (string, error) {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return "", err
	}
	p := reg.Projects[id]
	if p == nil || p.Into != "" {
		return "", errors.New("projeto fora da lista")
	}
	name := filepath.Base(file)
	if !vault.ValidDefaultName(name) || !slices.ContainsFunc(a.namedFiles(id, p), func(f protectedFile) bool { return f.Name == name }) {
		return "", fmt.Errorf("%s não é um arquivo de %s", name, p.Name)
	}
	var old string
	err = a.regUpdate(nil, "projetos: padrão "+name, func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil {
			return nil, errors.New("projeto fora da lista")
		}
		old, p.Default = p.Default, name
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	if old != name {
		_ = audit.Open(a.auditPath()).Append("config", "", map[string]any{"project_name": p.Name, "from": old, "to": name})
	}
	return fmt.Sprintf("%s agora é o ambiente padrão de %s: %s run %s -- <comando> usa este arquivo, de qualquer pasta.", name, p.Name, instance.Command(), registry.Slug(p.Name)), nil
}
