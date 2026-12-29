package cli

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// encFileName turns what the person typed into the protected file's name:
// trimmed, with .enc at the end, and refused when it is not a plain file
// name (doc 06 §36.1).
func encFileName(typed string) (string, error) {
	name := strings.TrimSpace(typed)
	if name == "" {
		return "", errors.New("escreva o nome novo")
	}
	if !strings.HasSuffix(name, ".enc") {
		name += ".enc"
	}
	if name == ".enc" {
		return "", errors.New("escreva o nome novo")
	}
	if err := validFileName(name); err != nil {
		return "", err
	}
	return name, nil
}

// errTemplateName refuses the name of a model file (.env.example and the
// like): EnvGuard treats them as examples without secrets (doc 06 §31.7).
var errTemplateName = errors.New("esse nome é de arquivo modelo, que o EnvGuard trata como exemplo sem segredos; escolha outro, como .env")

// renameFile renames a protected file of the vault (doc 06 §36.1): same
// encrypted content and tag, a commit in the vault and "rename" in the
// audit. It reveals no value, so it needs no approval, like setTag. The
// default of the project that pointed to the old name follows the new one.
func (a *App) renameFile(file, typed string) (string, error) {
	file = filepath.Clean(file)
	if !filepath.IsAbs(file) {
		return "", errors.New("arquivo inválido")
	}
	repo := &vault.Repo{Dir: a.vaultDir()}
	vrel, inVault := repo.Contains(file)
	if !inVault {
		return "", errors.New("só arquivos do cofre podem ser renomeados; use antes Mover para o cofre")
	}
	if _, _, err := readEnc(file); err != nil {
		return "", err
	}
	name, err := encFileName(typed)
	if err != nil {
		return "", err
	}
	if envfile.IsTemplate(strings.TrimSuffix(name, ".enc")) {
		return "", errTemplateName
	}
	old := filepath.Base(file)
	if name == old {
		return "", nil
	}
	dst := filepath.Join(filepath.Dir(file), name)
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("o projeto já tem %s; escolha outro nome", name)
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	if err := os.Rename(file, dst); err != nil {
		return "", fmt.Errorf("não foi possível renomear %s: %v", old, err)
	}
	nrel := path.Join(path.Dir(vrel), name)
	fields := map[string]any{"file": absPath(dst), "from": old, "to": name, "vault": nrel}
	_ = audit.Open(a.auditPath()).Append("rename", "", fields)
	a.captured(func(sub *App) int { sub.commitMove(dev, "renomear", dst, file); return 0 })
	if reg, id, rel := a.projectFileOf(dst); id != "" {
		was := path.Join(path.Dir(rel), old)
		if _, ok := reg.Projects[id].Files[was]; ok {
			if err := a.regUpdate(dev, "projetos: arquivo renomeado", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
				if p := reg.Projects[id]; p == nil || !p.MoveFile(was, rel) {
					return nil, nil
				}
				return []string{id}, nil
			}); err != nil {
				return "", fmt.Errorf("%s agora se chama %s, mas ficou sem a aplicação e a pasta: %v", old, name, err)
			}
		}
	}
	msg := fmt.Sprintf("%s agora se chama %s.", old, name)
	if a.followDefault(dev, file, old, name) {
		msg += " Ele continua o ambiente padrão: envguard run -- <comando>, sem ambiente, usa este arquivo."
	} else if name == ".env.enc" {
		msg += " Sem ambiente padrão marcado no projeto, envguard run -- <comando>, sem ambiente, usa este arquivo."
	}
	return msg, nil
}

// followDefault moves the default that named old, in the file's project, to
// name: in the registry (doc 06 §24.5) and in the defaults of the folders of
// this computer (doc 06 §22.4). It says whether the file is the default.
func (a *App) followDefault(dev *keystore.Device, file, old, name string) bool {
	vf, ok := a.vaultFileOf(filepath.Join(filepath.Dir(file), name))
	if !ok {
		return false
	}
	moved := false
	defs, defsErr := vault.LoadDefaults(a.defaultsPath())
	// Without a default marked, .env.enc is the default by itself: the
	// renamed file takes its place as the marked one (doc 06 §36.1).
	implicit := old == ".env.enc" && !a.folderDefaultFor(defs, vf.Entry)
	if reg, exists, err := a.loadRegistry(); err == nil && exists {
		if id := reg.ByEntry(vf.Entry); id != "" && (reg.Projects[id].Default == old || implicit && reg.Projects[id].Default == "") {
			err := a.regUpdate(dev, "projetos: padrão "+name, func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
				p := reg.Projects[id]
				if p == nil || p.Default != old && !(implicit && p.Default == "") {
					return nil, nil
				}
				p.Default = name
				return []string{id}, nil
			})
			if err == nil {
				moved = true
				_ = audit.Open(a.auditPath()).Append("config", "", map[string]any{"project_name": reg.Projects[id].Name, "from": old, "to": name})
			}
		}
	}
	if err := defsErr; err == nil {
		changed := false
		for dir, n := range defs {
			if n != old {
				continue
			}
			if entry, _ := a.projectEntry(dir); entry == vf.Entry {
				defs[dir] = name
				changed = true
			}
		}
		if changed && defs.Save(a.defaultsPath()) == nil {
			moved = true
		}
	}
	return moved
}

// folderDefaultFor says whether a folder of this computer has a default of
// its own for the project of entry (doc 06 §22.4).
func (a *App) folderDefaultFor(defs vault.Defaults, entry string) bool {
	for dir, n := range defs {
		if n == "" {
			continue
		}
		if e, _ := a.projectEntry(dir); e == entry {
			return true
		}
	}
	return false
}
