package cli

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// "A organizar" (doc 06 §15.2, §15.3): files sent from the home are encrypted
// at once into a-organizar/ in the vault, with their original name. Linking one
// to a project moves it inside the vault; nothing is decrypted.

func (a *App) homeDevice() (*keystore.Device, error) {
	var dev *keystore.Device
	msg, _ := a.captured(func(sub *App) int {
		dev = sub.loadDevice()
		return 0
	})
	if dev == nil {
		return nil, errors.New(strings.TrimPrefix(msg, "erro: "))
	}
	return dev, nil
}

func validFileName(name string) error {
	if name == "" || name == "." || name == ".." || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("nome de arquivo inválido: %q", name)
	}
	if len(name) > 120 {
		return errors.New("nome de arquivo longo demais")
	}
	return nil
}

// numbered gives name a suffix: dev.env → dev-2.env, .env → .env-2.
func numbered(name string, n int) string {
	suffix := "-" + strconv.Itoa(n)
	if i := strings.Index(name, "."); i > 0 {
		return name[:i] + suffix + name[i:]
	}
	return name + suffix
}

// freeName returns name+".enc", or a numbered variant, that does not exist in dir.
func freeName(dir, name string, taken func(string) bool) string {
	for n := 1; ; n++ {
		cand := name
		if n > 1 {
			cand = numbered(name, n)
		}
		enc := cand + ".enc"
		if _, err := os.Stat(filepath.Join(dir, enc)); errors.Is(err, os.ErrNotExist) && (taken == nil || !taken(enc)) {
			return enc
		}
	}
}

// uploadStore encrypts a sent file into a-organizar/ (doc 06 §15.2) with the
// tag suggested by its name. data is only read; the caller wipes it.
func (a *App) uploadStore(name string, data []byte) (rel, tag string, err error) {
	if err := validFileName(name); err != nil {
		return "", "", err
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", "", err
	}
	plain, err := envfile.ParsePlain(data)
	if err != nil {
		return "", "", fmt.Errorf("não é um .env válido (%v)", err)
	}
	recips := []string{dev.Recipient()}
	if dev.Config.RecoveryRecipient != "" {
		recips = append(recips, dev.Config.RecoveryRecipient)
	}
	recips = a.doorsForNew(dev, recips)
	ageRecips, err := a.recipientsOf(dev, recips)
	if err != nil {
		return "", "", err
	}
	tag = envfile.SuggestTag(name)
	plain.Recipients = recips
	plain.SetTag(tag)
	if err := plain.EncryptAll(ageRecips); err != nil {
		return "", "", fmt.Errorf("erro ao cifrar: %v", err)
	}
	repo := a.vaultRepo(dev)
	if err := a.ensureVault(repo); err != nil {
		return "", "", err
	}
	dir := filepath.Join(repo.Dir, projects.OrganizeDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("erro ao criar a pasta no cofre: %v", err)
	}
	enc := freeName(dir, name, nil)
	file := filepath.Join(dir, enc)
	if err := writeFileAtomic(file, plain.MarshalEnc(), 0o644); err != nil {
		return "", "", fmt.Errorf("erro ao gravar no cofre: %v", err)
	}
	rel = projects.OrganizeDir + "/" + enc
	names := namesFromVars(plain.Vars())
	fields := map[string]any{"file": absPath(file), "vault": rel, "vars": names, "var_count": len(names), "recipients": len(recips), "upload": true}
	if tag != "" {
		fields["tag"] = tag
	}
	if err := audit.Open(a.auditPath()).Append("init", "", fields); err != nil {
		_ = os.Remove(file)
		return "", "", fmt.Errorf("não foi possível gravar a auditoria (%v); nada foi guardado", err)
	}
	a.captured(func(sub *App) int { sub.commitVault(dev, "organizar", file); return 0 })
	return rel, tag, nil
}

// organizeList lists the files waiting in a-organizar/.
func (a *App) organizeList() []homepage.OrganizeFile {
	dir := filepath.Join(a.vaultDir(), projects.OrganizeDir)
	var out []homepage.OrganizeFile
	for _, n := range encNames(dir) {
		enc, _, err := readEnc(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		out = append(out, homepage.OrganizeFile{Rel: projects.OrganizeDir + "/" + n, File: filepath.Join(dir, n), Name: n, Tag: enc.Tag(), Count: len(enc.Vars())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// organizeSource checks that rel is a file of a-organizar/ and reads it.
func (a *App) organizeSource(rel string) (string, *envfile.File, error) {
	rel = path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	dirPart, name := path.Split(rel)
	if dirPart != projects.OrganizeDir+"/" || validFileName(name) != nil {
		return "", nil, errors.New("este arquivo já tem projeto ou não existe mais")
	}
	file := filepath.Join(a.vaultDir(), filepath.FromSlash(rel))
	enc, _, err := readEnc(file)
	if err != nil {
		return "", nil, fmt.Errorf("%s já tem projeto ou não existe mais", name)
	}
	return file, enc, nil
}

// vaultPlace is where projectFile goes in the vault: its project's entry, or a
// new local entry named after the folder (like init). newLink is that entry.
func (a *App) vaultPlace(projectFile string) (encTarget, string, error) {
	vt, ok := a.vaultTarget(projectFile)
	if ok {
		return vt, "", nil
	}
	entry := vault.LocalEntry(filepath.Base(vt.ProjectDir))
	if entry == "" {
		return vt, "", errors.New("o nome desta pasta não serve como projeto no cofre; escolha a pasta em Segredos → Projetos")
	}
	if f := a.localEntryTaken(entry, vt.ProjectDir); f != "" {
		return vt, "", fmt.Errorf("já existe um projeto %s no cofre, na pasta %s", filepath.Base(vt.ProjectDir), f)
	}
	rel := projects.RelPath(vt.ProjectDir, projectFile)
	vt.Path = (&vault.Repo{Dir: a.vaultDir()}).Path(entry, rel)
	vt.InVault, vt.VaultRel = true, entry+"/"+filepath.ToSlash(rel)
	return vt, entry, nil
}

// projectPlace is where the files of a registry project go: its folder in this
// computer or, without one, its place in the vault. name is the project's.
func (a *App) projectPlace(project string) (dir, entry, name string, err error) {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return "", "", "", err
	}
	id, p := reg.Resolve(project)
	if p == nil {
		return "", "", "", errors.New("esse projeto não existe mais; escolha outro")
	}
	if _, mine := a.myRegistry(); mine != nil {
		for _, f := range sortedKeys(mine.Folders) {
			if rid, _ := reg.Resolve(mine.Folders[f]); rid == id {
				if _, err := checkFolder(f); err != nil {
					break // the folder is gone: straight into the vault
				}
				return f, "", p.Name, nil
			}
		}
	}
	return "", p.Entry, p.Name, nil // no folder here: straight into the vault
}

// numberedEnv is .env with the number freeName gives (.env-2.enc).
var numberedEnv = regexp.MustCompile(`^(\.env)-[0-9]+(\.enc)$`)

// organizeLink moves a file of a-organizar/ to a project, as name and with
// tag (doc 06 §15.3): the registry project, when given (doc 06 §24), or the
// project in dir. A file with the same name in the project is a
// *homepage.NameConflict unless merge; a tag already used is an error.
//
// at also has its application in the project and its folder in this computer
// (doc 06 §61); without a folder, it follows the one of the project.
func (a *App) organizeLink(rel, project, dir, name string, at homepage.FilePlace, merge bool) (string, error) {
	tag := at.Tag
	var folder *string
	app, err := normalizeApp(at.App)
	if err != nil {
		return "", err
	}
	src, enc, err := a.organizeSource(rel)
	if err != nil {
		return "", err
	}
	entry := ""
	if project != "" {
		if dir, entry, _, err = a.projectPlace(project); err != nil {
			return "", err
		}
		if at.Folder != "" {
			clean, err := a.checkPlace(project, at.Folder)
			if err != nil {
				return "", err
			}
			folder = &clean
		}
	}
	if entry == "" {
		if dir, err = checkFolder(dir); err != nil {
			return "", err
		}
	}
	if name == "" {
		name = filepath.Base(src)
		// The number only avoided a clash among the files without a project:
		// in a project without a .env, the file is its .env again.
		if m := numberedEnv.FindStringSubmatch(name); m != nil {
			where := dir
			if entry != "" {
				where = filepath.Dir((&vault.Repo{Dir: a.vaultDir()}).Path(entry, name))
			} else if vt, _, err := a.vaultPlace(filepath.Join(dir, name)); err == nil {
				where = filepath.Dir(vt.Path)
			}
			if _, err := os.Lstat(filepath.Join(where, m[1]+m[2])); errors.Is(err, os.ErrNotExist) {
				name = m[1] + m[2]
			}
		}
	}
	if !strings.HasSuffix(name, ".enc") {
		name += ".enc"
	}
	if err := validFileName(name); err != nil {
		return "", err
	}
	if tag, err = envfile.NormalizeTag(tag); err != nil {
		return "", err
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	var vt encTarget
	newLink := ""
	if entry != "" {
		vt = encTarget{Path: (&vault.Repo{Dir: a.vaultDir()}).Path(entry, name), InVault: true, VaultRel: entry + "/" + name}
	} else {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return "", fmt.Errorf("a pasta do projeto já tem %s fora do cofre; guarde com outro nome", name)
		}
		if vt, newLink, err = a.vaultPlace(filepath.Join(dir, name)); err != nil {
			return "", err
		}
	}
	if other := a.pairOwner(vt, dir, app, tag, name); other != "" {
		if app != "" {
			return "", fmt.Errorf("este projeto já tem %s; escolha outra aplicação ou outro ambiente", appEnv(app, tag))
		}
		return "", fmt.Errorf("o ambiente %s já é de %s neste projeto; escolha outro ambiente", tag, other)
	}
	out := enc
	merged := false
	if existing, _, err := readEnc(vt.Path); err == nil {
		added, replaced := mergeCounts(existing, enc)
		if !merge {
			return "", &homepage.NameConflict{Name: name, Suggest: freeName(filepath.Dir(vt.Path), strings.TrimSuffix(name, ".enc"), nil), Added: added, Replaced: replaced}
		}
		if !sameSet(existing.Recipients, enc.Recipients) {
			return "", errors.New("os dois arquivos estão cifrados para chaves diferentes; guarde com outro nome")
		}
		if tag == "" {
			tag = existing.Tag()
		}
		mergeCipher(existing, enc)
		out, merged = existing, true
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("não foi possível ler %s no cofre: %v", name, err)
	}
	out.SetTag(tag)
	if err := os.MkdirAll(filepath.Dir(vt.Path), 0o700); err != nil {
		return "", fmt.Errorf("erro ao criar a pasta no cofre: %v", err)
	}
	if err := writeFileAtomic(vt.Path, out.MarshalEnc(), 0o644); err != nil {
		return "", fmt.Errorf("erro ao gravar no cofre: %v", err)
	}
	if err := os.Remove(src); err != nil {
		return "", fmt.Errorf("o arquivo foi copiado, mas continua também sem projeto: %v", err)
	}
	if newLink != "" {
		_, _ = a.registerFolder(dev, newLink, vt.ProjectDir, "")
	}
	var placeErr error
	if !merged {
		placeErr = a.freshInfo(vt.Path, app, folder)
	}
	fields := map[string]any{"file": absPath(vt.Path), "from": rel, "vault": vt.VaultRel, "merged": merged}
	if vt.ProjectDir != "" {
		fields["project"] = vt.ProjectDir
	}
	if tag != "" {
		fields["tag"] = tag
	}
	if app != "" {
		fields["application"] = app
	}
	_ = audit.Open(a.auditPath()).Append("organize", "", fields)
	a.captured(func(sub *App) int { sub.commitMove(dev, "organizar", vt.Path, src); return 0 })
	if placeErr != nil {
		return "", fmt.Errorf("%s entrou no projeto, mas a aplicação e a pasta não foram gravadas: %v", name, placeErr)
	}
	// The file's final name and the project's name, never the vault entry
	// (achados 44 e 105 da bateria de QA).
	pname := ""
	if vf, ok := a.vaultFileOf(vt.Path); ok {
		pname = vf.Name
	}
	if pname == "" {
		pname = path.Base(vt.VaultRel[:strings.LastIndex(vt.VaultRel, "/")])
	}
	if merged {
		return fmt.Sprintf("%s juntado em %s de %s", filepath.Base(src), name, pname), nil
	}
	return fmt.Sprintf("%s guardado em %s", name, pname), nil
}

// mergeCounts says how many variables of src are new in dst and how many
// replace one.
func mergeCounts(dst, src *envfile.File) (added, replaced int) {
	have := map[string]bool{}
	for _, l := range dst.Vars() {
		have[l.Key] = true
	}
	for _, l := range src.Vars() {
		if have[l.Key] {
			replaced++
		} else {
			added++
		}
	}
	return
}

// mergeCipher puts the encrypted values of src into dst, without decrypting:
// both are encrypted to the same keys.
func mergeCipher(dst, src *envfile.File) {
	idx := map[string]int{}
	for i, l := range dst.Lines {
		if l.IsVar {
			idx[l.Key] = i
		}
	}
	for _, l := range src.Lines {
		if !l.IsVar {
			continue
		}
		if i, ok := idx[l.Key]; ok {
			dst.Lines[i] = l
		} else {
			dst.Lines = append(dst.Lines, l)
		}
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if !m[x] {
			return false
		}
	}
	return true
}

// organizeTag changes the tag of a file in "A organizar".
func (a *App) organizeTag(rel, tag string) (string, error) {
	src, _, err := a.organizeSource(rel)
	if err != nil {
		return "", err
	}
	return a.setTag(src, tag)
}

// setTag changes the tag of a protected file (doc 06 §15.3, decision 15): it
// reveals no value, so it needs no approval; the audit records it.
func (a *App) setTag(file, tag string) (string, error) {
	file = filepath.Clean(file)
	if !filepath.IsAbs(file) {
		return "", errors.New("arquivo inválido")
	}
	enc, _, err := readEnc(file)
	if err != nil {
		return "", err
	}
	if tag, err = envfile.NormalizeTag(tag); err != nil {
		return "", err
	}
	old := enc.Tag()
	if old == tag {
		return "", nil
	}
	name := filepath.Base(file)
	repo := &vault.Repo{Dir: a.vaultDir()}
	vrel, inVault := repo.Contains(file)
	if tag != "" && !(inVault && strings.HasPrefix(vrel, projects.OrganizeDir+"/")) {
		other := ""
		if inVault {
			other = a.pairOwner(encTarget{Path: file, InVault: true, VaultRel: vrel}, "", a.appOf(file), tag, name)
		} else {
			other = a.tagOwner(filepath.Dir(file), tag, name)
		}
		if other != "" {
			return "", fmt.Errorf("o ambiente %s já é de %s neste projeto; escolha outro ambiente", tag, other)
		}
	}
	return a.writeTag(file, tag)
}

// writeTag is setTag after the environment was checked.
func (a *App) writeTag(file, tag string) (string, error) {
	enc, _, err := readEnc(file)
	if err != nil {
		return "", err
	}
	old, name := enc.Tag(), filepath.Base(file)
	vrel, inVault := (&vault.Repo{Dir: a.vaultDir()}).Contains(file)
	var dev *keystore.Device
	if inVault {
		if dev, err = a.homeDevice(); err != nil {
			return "", err
		}
	}
	enc.SetTag(tag)
	if err := writeFileAtomic(file, enc.MarshalEnc(), 0o644); err != nil {
		return "", fmt.Errorf("erro ao gravar %s: %v", name, err)
	}
	fields := map[string]any{"file": absPath(file), "from": old, "to": tag}
	if inVault {
		fields["vault"] = vrel
	}
	_ = audit.Open(a.auditPath()).Append("tag", "", fields)
	if inVault {
		a.captured(func(sub *App) int { sub.commitVault(dev, "tag", file); return 0 })
	}
	if tag == "" {
		return name + " ficou sem ambiente", nil
	}
	return fmt.Sprintf("%s agora é o ambiente %s", name, tag), nil
}

// tagOwnerIn is tagOwner for a project that may have no folder here: then the
// files are those of its vault folder.
func (a *App) tagOwnerIn(vt encTarget, dir, tag, except string) string {
	if dir != "" {
		return a.tagOwner(dir, tag, except)
	}
	if tag == "" {
		return ""
	}
	vdir := filepath.Dir(vt.Path)
	for _, n := range encNames(vdir) {
		if n == except {
			continue
		}
		if f, _, err := readEnc(filepath.Join(vdir, n)); err == nil && f.Tag() == tag {
			return n
		}
	}
	return ""
}
