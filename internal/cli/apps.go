package cli

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Aplicações dentro do projeto (doc 06 §61): a file may say which application
// it is of, and may have a folder of its own in this computer. A file without
// one follows the folder of the project, as before.

// normalizeApp is the application as it is kept: the rule of the environment.
func normalizeApp(s string) (string, error) {
	app, err := envfile.NormalizeTag(s)
	if err != nil {
		return "", errors.New("aplicação inválida: use até 32 letras sem acento, números, - ou _")
	}
	return app, nil
}

// appEnv names a file inside its project: "api · dev".
func appEnv(app, tag string) string {
	if tag == "" {
		tag = "sem ambiente"
	}
	if app == "" {
		return tag
	}
	return app + " · " + tag
}

// projectFileOf is the registry project of a vault file and the path of the
// file inside it; id is "" without one.
func (a *App) projectFileOf(file string) (reg *registry.Registry, id, rel string) {
	vf, ok := a.vaultFileOf(file)
	if !ok {
		return nil, "", ""
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return nil, "", ""
	}
	return reg, reg.ByEntry(vf.Entry), vf.Rel
}

// appOf is the application of a vault file, or "".
func (a *App) appOf(file string) string {
	if reg, id, rel := a.projectFileOf(file); id != "" {
		return reg.Projects[id].App(rel)
	}
	return ""
}

// notInFolder: file (its path inside the project) is in the project of lk, but
// envguard does not use it in the folder of lk: it has a folder of its own, or
// the folder is only of other files.
func (lk regLookup) notInFolder(file string) bool {
	return lk.Project != nil && (!lk.Wide || lk.elsewhere[file])
}

// placed are the files whose own folder is the one lk was looked up for.
func (a *App) placed(lk regLookup) []protectedFile {
	var out []protectedFile
	for _, rel := range lk.Placed {
		t := a.vaultFileTarget(lk.Project, rel)
		if enc, _, err := readEnc(t.Path); err == nil {
			out = append(out, protectedFile{Name: rel, App: lk.Project.App(rel), Tag: enc.Tag(), Target: t})
		}
	}
	return out
}

func (a *App) vaultFileTarget(p *registry.Project, rel string) encTarget {
	repo := &vault.Repo{Dir: a.vaultDir()}
	return encTarget{Path: repo.Path(p.Entry, filepath.FromSlash(rel)), InVault: true, VaultRel: p.Entry + "/" + rel}
}

// unsignedPlaces refuses the folder of a file when the project was changed by
// someone else: it says which file the folder uses (R63).
func (lk regLookup) unsignedPlaces() error {
	if len(lk.Placed) == 0 || lk.Signed {
		return nil
	}
	return fmt.Errorf("as aplicações ou o ambiente padrão de %s podem ter sido mudados fora do EnvGuard; confira em Segredos → Projetos → Abrir", lk.Project.Name)
}

// filesOnly refuses to protect a .env in a folder that belongs only to some
// files: nothing says which of them it goes to.
func (a *App) filesOnly(dir string) error {
	lk := a.regFind(dir)
	if lk.Project == nil || lk.Wide {
		return nil
	}
	var names []string
	for _, f := range a.placed(a.regFind(lk.Folder)) {
		names = append(names, appEnv(f.App, f.Tag))
	}
	return fmt.Errorf("esta pasta é de %s, no projeto %s. Para guardar este .env, use Anexar → Enviar outros arquivos no projeto, ou copie os valores em Editar valores", joinAnd(names), lk.Project.Name)
}

// nameCommands are the commands that tell files apart, by the project's name.
func nameCommands(p *registry.Project, files []protectedFile, cmd string) string {
	var out, none []string
	for _, f := range files {
		ref := registry.Slug(p.Name)
		if f.App == "" {
			// The project's name alone would say nothing among these.
			none = append(none, path.Base(f.Name))
			continue
		}
		ref += "/" + f.App
		if f.Tag != "" {
			ref += ":" + f.Tag
		}
		c := instance.Command() + " " + cmd + " " + ref
		if cmd == "run" {
			c += " -- <comando>"
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	msg := strings.Join(out, "; ")
	if len(none) > 0 {
		msg += ". Sem aplicação: " + joinAnd(none) + "; dê uma no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Aplicação, ambiente e pasta"
	}
	return msg
}

// pairOwner is the file of the project that already has this application and
// environment, in the same folder of the project as vt; "" if none. dir, when
// set, is the folder of the project here, which may hold files out of the
// vault.
func (a *App) pairOwner(vt encTarget, dir, app, tag, except string) string {
	if tag == "" {
		return ""
	}
	reg, id, rel := a.projectFileOf(vt.Path)
	if id == "" {
		if app != "" {
			return ""
		}
		return a.tagOwnerIn(vt, dir, tag, except)
	}
	sub := path.Dir(rel)
	for _, f := range a.namedFiles(id, reg.Projects[id]) {
		if f.Tag != tag || f.App != app || f.Target.Path == vt.Path && except != "" {
			continue
		}
		if app != "" || path.Dir(f.Name) == sub && path.Base(f.Name) != except {
			return path.Base(f.Name)
		}
	}
	return ""
}

// checkPlace checks folder as the one of a file of project id: a folder of
// this computer that is not of another project.
func (a *App) checkPlace(id, folder string) (string, error) {
	if folder = strings.TrimSpace(folder); folder == "" {
		return "", nil
	}
	dir, err := checkFolder(folder)
	if err != nil {
		return "", err
	}
	if isHomeOrRoot(dir) {
		return "", errors.New("escolha a pasta da aplicação, e não a pasta pessoal nem a raiz")
	}
	if reg, mine := a.myRegistry(); mine != nil {
		if owner, p := reg.Resolve(reg.FolderOwner(mine, dir)); p != nil && owner != id {
			return "", fmt.Errorf("%s já é uma pasta de %s", dir, p.Name)
		}
		used := maps.Clone(mine.Folders)
		for _, pl := range mine.Files {
			if pl.Folder != "" {
				used[pl.Folder] = pl.Project
			}
		}
		for _, f := range sortedKeys(used) {
			if owner, p := reg.Resolve(used[f]); p != nil && owner != id {
				if _, in := relInside(dir, f); in {
					return "", fmt.Errorf("%s tem dentro uma pasta de %s; escolha a pasta da aplicação", dir, p.Name)
				}
			}
		}
	}
	return dir, nil
}

// projectDirs is where a file follows the folder of its project: each project
// folder here, plus the folder of the file inside the project.
func projectDirs(reg *registry.Registry, mine *registry.Machine, id, rel string) []string {
	var out []string
	if mine == nil {
		return nil
	}
	for _, f := range sortedKeys(mine.Folders) {
		if rid, _ := reg.Resolve(mine.Folders[f]); rid == id {
			out = append(out, filepath.Join(f, filepath.FromSlash(path.Dir(rel))))
		}
	}
	return out
}

// setFileInfo records the application and the folder of a file of project id,
// replacing whatever an old file with the same name had. folder nil leaves the
// file with the folder of the project.
func (a *App) setFileInfo(id, rel, app string, folder *string) error {
	return a.regUpdate(nil, "projetos: aplicação e pasta", func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		p.SetApp(rel, app)
		if folder == nil {
			reg.FollowProject(mine, id, rel)
			return []string{id}, nil
		}
		dirs := projectDirs(reg, mine, id, rel)
		switch {
		case *folder == "" && len(dirs) == 0,
			*folder != "" && slices.ContainsFunc(dirs, func(d string) bool { return registry.SameFolder(d, *folder) }):
			reg.FollowProject(mine, id, rel)
		default:
			reg.SetFileFolder(mine, id, rel, *folder)
		}
		return []string{id}, nil
	})
}

// freshInfo is setFileInfo for a file that just came into the project: the
// registry is written only when there is something to say or to forget.
func (a *App) freshInfo(vaultFile, app string, folder *string) error {
	reg, id, rel := a.projectFileOf(vaultFile)
	if id == "" {
		if app != "" || folder != nil && *folder != "" {
			return errors.New("o projeto não está no registro; a aplicação e a pasta não foram gravadas")
		}
		return nil
	}
	_, had := reg.Projects[id].Files[rel]
	if !had && app == "" && folder == nil {
		return nil
	}
	if had {
		// The name was of a file that is gone: nothing of it stays.
		if err := a.regUpdate(nil, "projetos: arquivo novo", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
			if p := reg.Projects[id]; p == nil || !p.DropFile(rel) {
				return nil, nil
			}
			return []string{id}, nil
		}); err != nil {
			return err
		}
	}
	if app == "" && folder == nil {
		return nil
	}
	return a.setFileInfo(id, rel, app, folder)
}

// forgetFiles takes files that left their projects out of the registry.
func (a *App) forgetFiles(files ...string) {
	drop := map[string][]string{}
	for _, f := range files {
		if reg, id, rel := a.projectFileOf(f); id != "" {
			if _, ok := reg.Projects[id].Files[rel]; ok {
				drop[id] = append(drop[id], rel)
			}
		}
	}
	if len(drop) == 0 {
		return
	}
	if err := a.regUpdate(nil, "projetos: arquivo que saiu", func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		var changed []string
		for _, id := range sortedKeys(drop) {
			if p := reg.Projects[id]; p != nil {
				for _, rel := range drop[id] {
					reg.FollowProject(mine, id, rel)
					p.DropFile(rel)
				}
				changed = append(changed, id)
			}
		}
		return changed, nil
	}); err != nil {
		fmt.Fprintf(a.stderr(), "aviso: o registro de projetos ainda fala de um arquivo que saiu (%v)\n", err)
	}
}

// setPlace is Aplicação, ambiente e pasta (doc 06 §61.1): it reveals no value,
// so it needs no approval; the audit records it.
func (a *App) setPlace(file string, want homepage.FilePlace) (string, error) {
	file = filepath.Clean(file)
	reg, id, rel := a.projectFileOf(file)
	if id == "" {
		return "", errors.New("só arquivos de um projeto do cofre têm aplicação e pasta")
	}
	enc, _, err := readEnc(file)
	if err != nil {
		return "", err
	}
	bad := &homepage.PlaceErrors{}
	app, err := normalizeApp(want.App)
	if err != nil {
		bad.App = sentence(err.Error())
	}
	tag, err := envfile.NormalizeTag(want.Tag)
	if err != nil {
		bad.Tag = sentence(err.Error())
	}
	folder, err := a.checkPlace(id, want.Folder)
	if err != nil {
		bad.Folder = sentence(err.Error())
	}
	p := reg.Projects[id]
	t := a.vaultFileTarget(p, rel)
	if bad.App+bad.Tag == "" {
		if other := a.pairOwner(t, "", app, tag, filepath.Base(file)); other != "" {
			bad.Tag = fmt.Sprintf("%s já tem %s. Escolha outra aplicação ou outro ambiente.", p.Name, appEnv(app, tag))
		}
	}
	if *bad != (homepage.PlaceErrors{}) {
		return "", bad
	}
	oldTag, oldApp := enc.Tag(), p.App(rel)
	if (tag != oldTag || app != oldApp) && len(a.heirs(file)) > 0 {
		return "", fmt.Errorf("%s herda variáveis deste arquivo; tire a herança antes de mudar a aplicação ou o ambiente", strings.Join(a.heirs(file), ", "))
	}
	if app != oldApp {
		// First without the environment: the pair of the way between the two
		// changes may be the one of another file.
		if err := a.setFileInfo(id, rel, app, a.ownFolder(id, rel)); err != nil {
			return "", err
		}
	}
	if tag != oldTag {
		if _, err := a.writeTag(file, tag); err != nil {
			return "", err
		}
	}
	if err := a.setFileInfo(id, rel, app, &folder); err != nil {
		return "", err
	}
	fields := map[string]any{"action": "place_file", "project_id": id, "project_name": p.Name, "from": appEnv(oldApp, oldTag), "to": appEnv(app, tag), "vault": t.VaultRel}
	if folder != "" {
		fields["folder"] = folder
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", fields)
	msg := fmt.Sprintf("%s: %s", p.Name, appEnv(app, tag))
	if folder == "" {
		return msg + ", sem pasta neste computador.", nil
	}
	return msg + ", na pasta " + folder + ".", nil
}

// ownFolder is the folder of its own that a file has here, nil when it follows
// the project.
func (a *App) ownFolder(id, rel string) *string {
	if reg, mine := a.myRegistry(); mine != nil {
		if f, ok := reg.FileFolder(mine, id, rel); ok {
			return &f
		}
	}
	return nil
}

// pairClash names the first application and environment that both lists have,
// at the same place of their projects.
func pairClash(a, b []protectedFile) string {
	for _, x := range a {
		for _, y := range b {
			if x.App != "" && x.App == y.App && x.Tag != "" && x.Tag == y.Tag {
				return appEnv(x.App, x.Tag)
			}
		}
	}
	return ""
}
