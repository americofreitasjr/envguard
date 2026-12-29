package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/editor"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Criar arquivo (doc 06 §60): a protected file made from nothing in the
// editor. It asks for no approval, like sending a file: no stored value is
// read, only the names of another environment, which are not encrypted.
// Nothing is written before the person saves, and what is written is already
// encrypted.

// newPlace is where a new file goes: the place in the vault, the folder of
// the project here, when it has one, and the project's name.
type newPlace struct {
	vt      encTarget
	project string
	folder  string
}

// newFilePlace checks the application, the environment and the folder, and
// finds the place. It runs before the editor opens and again on save, as the
// vault may have changed meanwhile.
func (a *App) newFilePlace(project string, in homepage.FilePlace) (newPlace, error) {
	repo := &vault.Repo{Dir: a.vaultDir()}
	tag := in.Tag
	if project == "" {
		name := ".env"
		if tag != "" {
			name = tag + ".env"
		}
		dir := filepath.Join(repo.Dir, projects.OrganizeDir)
		enc := freeName(dir, name, nil)
		return newPlace{vt: encTarget{Path: filepath.Join(dir, enc), InVault: true, VaultRel: projects.OrganizeDir + "/" + enc}}, nil
	}
	dir, entry, pname, err := a.projectPlace(project)
	if err != nil {
		return newPlace{}, err
	}
	folder, err := a.checkPlace(project, in.Folder)
	if err != nil {
		return newPlace{}, &homepage.PlaceErrors{Folder: sentence(err.Error())}
	}
	name := ".env"
	if in.App != "" {
		name += "." + in.App
	}
	if tag != "" {
		name += "." + tag
	}
	at := func(file string) (encTarget, error) {
		if entry != "" {
			return encTarget{Path: repo.Path(entry, file), InVault: true, VaultRel: entry + "/" + file}, nil
		}
		vt, _, err := a.vaultPlace(filepath.Join(dir, file))
		return vt, err
	}
	vt, err := at(name + ".enc")
	if err != nil {
		return newPlace{}, err
	}
	if tag == "" {
		has := len(encNames(filepath.Dir(vt.Path))) > 0
		if dir != "" {
			has = has || len(encNames(dir)) > 0
		}
		who := pname
		if reg, _, err := a.loadRegistry(); err == nil && in.App != "" {
			id, p := reg.Resolve(project)
			who = in.App
			has = slices.ContainsFunc(a.namedFiles(id, p), func(f protectedFile) bool { return f.App == in.App })
		}
		if has {
			return newPlace{}, &homepage.PlaceErrors{Tag: "Escreva o ambiente: " + who + " já tem outro arquivo."}
		}
	} else if other := a.pairOwner(vt, dir, in.App, tag, ""); other != "" {
		if in.App != "" {
			return newPlace{}, &homepage.PlaceErrors{Tag: fmt.Sprintf("%s já tem %s. Escolha outra aplicação ou outro ambiente.", pname, appEnv(in.App, tag))}
		}
		return newPlace{}, &homepage.PlaceErrors{Tag: fmt.Sprintf("%s já tem o ambiente %s. Escolha outro nome ou edite o que existe.", pname, tag)}
	}
	taken := func(enc string) bool {
		if dir == "" {
			return false
		}
		_, err := os.Lstat(filepath.Join(dir, enc))
		return !errors.Is(err, os.ErrNotExist)
	}
	if vt, err = at(freeName(filepath.Dir(vt.Path), name, taken)); err != nil {
		return newPlace{}, err
	}
	return newPlace{vt: vt, project: pname, folder: folder}, nil
}

// newFileKeys are the keys that open a new file: every approved one (doc 06
// §58.8). It waits for the person to say who has access (§58.4).
func (a *App) newFileKeys(dev *keystore.Device) ([]string, []age.Recipient, error) {
	if out := a.strangers(dev); len(out) > 0 && !dev.DoorsSeen {
		return nil, nil, &strangeKeys{windows: dev.Annex != nil}
	}
	recips := []string{dev.Recipient()}
	if dev.Config.RecoveryRecipient != "" {
		recips = append(recips, dev.Config.RecoveryRecipient)
	}
	recips = a.doorsForNew(dev, recips)
	to, err := a.recipientsOf(dev, recips)
	return recips, to, err
}

// createFile opens the editor of a new file for the home. from, when set, is
// a file of the same project, checked by the home: only its names are read.
// saved gets the result, once, after the file is in the vault.
func (a *App) createFile(project string, in homepage.FilePlace, from string, saved func(homepage.NewFile)) (*editor.Session, error) {
	tag, err := envfile.NormalizeTag(in.Tag)
	if err != nil {
		return nil, &homepage.PlaceErrors{Tag: sentence(err.Error())}
	}
	app, err := normalizeApp(in.App)
	if err != nil {
		return nil, &homepage.PlaceErrors{App: sentence(err.Error())}
	}
	in.App, in.Tag = app, tag
	dev, err := a.homeDevice()
	if err != nil {
		return nil, err
	}
	place, err := a.newFilePlace(project, in)
	if err != nil {
		return nil, err
	}
	var names []string
	if from != "" {
		enc, _, err := readEnc(from)
		if err != nil {
			return nil, fmt.Errorf("não foi possível ler os nomes de %s", filepath.Base(from))
		}
		names = namesFromVars(enc.Vars())
		if len(names) > editor.MaxNewRows {
			return nil, fmt.Errorf("%s tem mais de %d variáveis; comece em branco", filepath.Base(from), editor.MaxNewRows)
		}
	}
	recips, ageRecips, err := a.newFileKeys(dev)
	if err != nil {
		return nil, err
	}
	file := &envfile.File{Recipients: recips}
	file.SetTag(tag)
	label := appEnv(app, tag)
	head := place.project
	if head == "" {
		head = "Sem projeto"
	}
	return &editor.Session{
		New: true, Names: names,
		Project: head, FileLabel: label,
		File: file, Values: map[string]string{}, Recips: ageRecips,
		Save: func(data []byte, ch editor.Changes) error {
			// The keys and the environment may have changed since the
			// editor opened: a key closed meanwhile receives nothing.
			now, err := a.homeDevice()
			if err != nil {
				return err
			}
			cur, _, err := a.newFileKeys(now)
			if err != nil {
				return err
			}
			if !sameSet(cur, recips) {
				return errors.New("quem tem acesso ao cofre mudou enquanto você escrevia; crie o arquivo de novo")
			}
			place, err := a.newFilePlace(project, in)
			if err != nil {
				return err
			}
			repo := a.vaultRepo(now)
			if err := a.ensureVault(repo); err != nil {
				return err
			}
			vt := place.vt
			if err := os.MkdirAll(filepath.Dir(vt.Path), 0o700); err != nil {
				return fmt.Errorf("erro ao criar a pasta no cofre: %v", err)
			}
			if err := writeFileAtomic(vt.Path, data, 0o644); err != nil {
				return fmt.Errorf("erro ao gravar no cofre: %v", err)
			}
			fields := map[string]any{"file": absPath(vt.Path), "vault": vt.VaultRel, "vars": ch.Added, "var_count": len(ch.Added), "recipients": len(recips), "created": true}
			if vt.ProjectDir != "" {
				fields["project"] = vt.ProjectDir
			}
			if tag != "" {
				fields["tag"] = tag
			}
			if err := audit.Open(a.auditPath()).Append("init", "", fields); err != nil {
				_ = os.Remove(vt.Path)
				return fmt.Errorf("não foi possível gravar a auditoria (%v); nada foi guardado", err)
			}
			a.captured(func(sub *App) int { sub.commitVault(now, "init", vt.Path); return 0 })
			if project != "" {
				var folder *string
				if place.folder != "" {
					folder = &place.folder
				}
				if err := a.sure().freshInfo(vt.Path, app, folder); err != nil {
					_ = os.Remove(vt.Path)
					return fmt.Errorf("a aplicação e a pasta não foram gravadas, e o arquivo não ficou no cofre: %v", err)
				}
			}
			res := homepage.NewFile{Name: filepath.Base(vt.Path), App: app, Tag: tag, Project: place.project, Blank: ch.Blank}
			if project == "" {
				res.Rel = vt.VaultRel
			}
			saved(res)
			return nil
		},
	}, nil
}
