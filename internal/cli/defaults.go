package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Ambiente padrão por pasta (doc 06 §22.2-22.4, R32): padroes.json, next to
// the audit, maps a folder of this computer to the file that run and edit use
// there without a tag. Changing it needs no approval (it reveals no value), is
// recorded in the audit, and the next approval shows when the file used without
// a tag changed since the last time.

func (a *App) defaultsPath() string { return vault.DefaultsPath(a.auditPath()) }

func (a *App) loadDefaults() vault.Defaults {
	d, err := vault.LoadDefaults(a.defaultsPath())
	if err != nil {
		fmt.Fprintf(a.stderr(), "aviso: %v\n", err)
		return vault.Defaults{}
	}
	return d
}

// folderDefault is what run and edit use without a tag in a folder.
type folderDefault struct {
	Marked string         // the name in padroes.json, "" if none
	Stale  bool           // Marked names a file that no longer exists here
	File   *protectedFile // the file used: Marked, else .env.enc; nil if none
	// Only: File is the only one of the folder, used without a mark (doc 06
	// §61.3).
	Only bool
}

func (a *App) folderDefault(dir string) folderDefault {
	fd := folderDefault{Marked: a.loadDefaults().Get(dir)}
	lk := a.regFind(dir)
	if lk.Project != nil {
		// The default is the project's, the same in every folder and machine
		// (doc 06 §24.5).
		fd.Marked = lk.Project.Default
	}
	files := a.projectFiles(dir)
	pick := func(name string) *protectedFile {
		for i := range files {
			if files[i].Name == name {
				return &files[i]
			}
		}
		return nil
	}
	if fd.Marked != "" {
		if fd.File = pick(fd.Marked); fd.File == nil {
			// A folder of some files only (doc 06 §61) may not have it.
			fd.Stale = !lk.inProject(a, fd.Marked)
		}
	}
	if fd.File == nil {
		fd.File = pick(".env.enc")
	}
	if fd.File == nil && !fd.Stale && len(files) == 1 && len(lk.Placed) == 1 {
		fd.File, fd.Only = &files[0], true
	}
	return fd
}

// inProject says whether name is a file of the project kept elsewhere: only
// with files that have a folder of their own.
func (lk regLookup) inProject(a *App, name string) bool {
	if lk.Project == nil || lk.elsewhere == nil || lk.Wide && !lk.elsewhere[name] && len(lk.Placed) == 0 {
		return false
	}
	_, err := os.Stat(a.vaultFileTarget(lk.Project, name).Path)
	return err == nil
}

// homeDefault feeds the Projetos page (selo "padrão" and the stale warning).
func (a *App) homeDefault(dir string) homepage.FolderDefault {
	fd := a.folderDefault(dir)
	out := homepage.FolderDefault{Marked: fd.Marked, Stale: fd.Stale}
	if fd.File != nil {
		out.File = fd.File.Name
	}
	return out
}

// staleDefaultWarning is shown when the marked default was deleted or renamed.
func staleDefaultWarning(name string) string {
	return fmt.Sprintf("o ambiente padrão desta pasta (%s) não existe mais e foi ignorado; marque outro no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Usar como ambiente padrão", name)
}

// markDefault fills the default details of a run or edit request: the badge
// when the file is the folder's default, and, when it was chosen as the
// default, the file used the last time without a tag if it was another one.
func (a *App) markDefault(req *request.Request, t encTarget, byDefault bool) {
	dir := a.cwd()
	if dir == "" {
		return
	}
	if t.ByName != nil {
		// By the project's name, from any folder (doc 06 §59).
		req.ByName = true
		req.Default = filepath.Base(t.Path) == cmp.Or(t.ByName.Default, ".env.enc")
		if byDefault {
			req.ByDefault = true
			if prev := a.lastDefaultOf(t.Path); prev != "" && !sameFile(prev, t.Path) {
				req.DefaultWas = filepath.Base(prev)
			}
		}
		return
	}
	// In a subfolder without files of its own, the default is the one of the
	// folder run and edit use (filesDir), as in the project folder.
	if fd := a.folderDefault(a.filesDir()); fd.File != nil && sameFile(fd.File.Target.Path, t.Path) {
		req.Default = !fd.Only
	}
	if !byDefault {
		return
	}
	req.ByDefault = true
	if prev := a.lastDefaultUse(dir); prev != "" && !sameFile(prev, t.Path) {
		req.DefaultWas = filepath.Base(prev)
	}
}

func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	return vault.SameFolder(a, b)
}

// lastDefaultUse is the file of the last approved run or edit without a tag in
// dir, from the audit; "" if there is none. No state besides the audit.
func (a *App) lastDefaultUse(dir string) string {
	return a.lastByDefault(func(named bool, cwd, _ string) bool { return !named && vault.SameFolder(cwd, dir) })
}

// lastDefaultOf is the same for the project of a vault file, whatever the
// folder the command ran in.
func (a *App) lastDefaultOf(file string) string {
	return a.lastByDefault(func(_ bool, _, f string) bool { return vault.SameFolder(filepath.Dir(f), filepath.Dir(file)) })
}

func (a *App) lastByDefault(match func(named bool, cwd, file string) bool) string {
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return ""
	}
	pending := map[string]string{}
	last := ""
	for _, ev := range events {
		switch ev.Type {
		case "requested":
			if ev.RequestID == "" || ev.Fields["by_default"] != true {
				continue
			}
			op, _ := ev.Fields["op"].(string)
			cwd, _ := ev.Fields["cwd"].(string)
			file, _ := ev.Fields["file"].(string)
			if (op == "run" || op == "edit") && file != "" && match(ev.Fields["by_name"] == true, cwd, file) {
				pending[ev.RequestID] = file
			}
		case "approved":
			if f, ok := pending[ev.RequestID]; ok {
				last = f
			}
		}
	}
	return last
}

// setDefault marks file as the default of dir (doc 06 §22.4): no approval,
// recorded in the audit as config, with the folder and the old and new names.
func (a *App) setDefault(dir, file string) (string, error) {
	dir, err := checkFolder(dir)
	if err != nil {
		return "", err
	}
	name := filepath.Base(file)
	if !vault.ValidDefaultName(name) {
		return "", errors.New("arquivo inválido")
	}
	found := false
	for _, f := range a.projectFiles(dir) {
		found = found || f.Name == name
	}
	if !found {
		return "", fmt.Errorf("%s não é um arquivo protegido desta pasta", name)
	}
	if entry, root := a.projectEntry(dir); entry != "" {
		return a.setProjectDefault(dir, entry, root, name)
	}
	defs, err := vault.LoadDefaults(a.defaultsPath())
	if err != nil {
		return "", err
	}
	old := defs.Set(dir, name)
	if old == name {
		return fmt.Sprintf("%s já é o ambiente padrão de %s.", name, filepath.Base(dir)), nil
	}
	if err := defs.Save(a.defaultsPath()); err != nil {
		return "", fmt.Errorf("não foi possível gravar o ambiente padrão: %v", err)
	}
	fields := map[string]any{"default_folder": dir, "from": old, "to": name}
	if err := audit.Open(a.auditPath()).Append("config", "", fields); err != nil {
		if old == "" {
			delete(defs, filepath.Clean(dir))
			for k := range defs {
				if vault.SameFolder(k, dir) {
					delete(defs, k)
				}
			}
		} else {
			defs.Set(dir, old)
		}
		_ = defs.Save(a.defaultsPath())
		return "", fmt.Errorf("não foi possível gravar a auditoria (%v); o ambiente padrão não mudou", err)
	}
	return fmt.Sprintf("%s agora é o ambiente padrão de %s: envguard run -- <comando> e envguard edit, sem ambiente, usam este arquivo.", name, filepath.Base(dir)), nil
}

// setProjectDefault marks name as the default of the project of dir in the
// registry (doc 06 §24.5): the folder joins the registry if it was not there.
func (a *App) setProjectDefault(dir, entry, root, name string) (string, error) {
	lk := a.regFind(dir)
	var old, pname string
	err := a.regUpdate(nil, "projetos: padrão "+name, func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		id := lk.ID
		if id == "" || reg.Projects[id] == nil {
			if id = reg.ByEntry(entry); id == "" {
				id = registry.NewID()
				reg.Projects[id] = &registry.Project{Name: newProjectName(entry, root), Entry: entry}
			}
			mine.AddFolder(root, id)
		}
		p := reg.Projects[id]
		old, pname = p.Default, p.Name
		p.Default = name
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	if old == name {
		return fmt.Sprintf("%s já é o ambiente padrão de %s.", name, pname), nil
	}
	fields := map[string]any{"default_folder": dir, "project_name": pname, "from": old, "to": name}
	_ = audit.Open(a.auditPath()).Append("config", "", fields)
	return fmt.Sprintf("%s agora é o ambiente padrão do projeto %s, em todas as pastas e computadores: envguard run -- <comando> e envguard edit, sem ambiente, usam este arquivo.", name, pname), nil
}
