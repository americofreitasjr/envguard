package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/safefiles"
)

// maxEncRead bounds what is read to find a file's tag.
const maxEncRead = 1 << 20

// protectedFile is one protected file of a project, with its tag (doc 06 §15).
type protectedFile struct {
	Name   string
	App    string // its application inside the project (doc 06 §61)
	Tag    string
	Target encTarget
}

// readEnc reads a protected file, refusing anything without the EnvGuard header.
func readEnc(path string) (*envfile.File, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	limit := maxEncRead
	if safefiles.InDir(path) {
		limit = safefiles.MaxEnc
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > limit || !envfile.IsEnc(data) {
		return nil, nil, fmt.Errorf("%s não é um arquivo protegido pelo EnvGuard", filepath.Base(path))
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		return nil, nil, err
	}
	return enc, data, nil
}

// encNames lists the *.enc files in dir that start with the EnvGuard header
// (doc 06 §15.5). Only the start of each file is read.
func encNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".enc") {
			continue
		}
		if projects.HasHeader(filepath.Join(dir, e.Name())) {
			out = append(out, e.Name())
		}
	}
	return out
}

// projectFiles lists the protected files of the folder dir: the ones in the
// folder and its place in the vault, the folder's copy first (doc 05 §4).
func (a *App) projectFiles(dir string) []protectedFile {
	names := map[string]bool{}
	for _, n := range encNames(dir) {
		names[n] = true
	}
	lk := a.regFind(dir)
	if vt, ok := a.vaultTarget(filepath.Join(dir, "x.enc")); ok {
		sub := path.Dir(strings.TrimPrefix(vt.VaultRel, vt.entryOf(lk)+"/"))
		for _, n := range encNames(filepath.Dir(vt.Path)) {
			// Not the ones used in another folder; asking resolveEnc for them
			// would come back here, for the list of its error.
			if !lk.notInFolder(path.Join(sub, n)) {
				names[n] = true
			}
		}
	}
	out := a.placed(lk)
	have := map[string]bool{}
	for _, f := range out {
		have[f.Target.Path] = true
	}
	for n := range names {
		t, err := a.resolveEnc(filepath.Join(dir, n))
		if err != nil || have[t.Path] {
			continue
		}
		enc, _, err := readEnc(t.Path)
		if err != nil {
			continue
		}
		app := ""
		if t.InVault && lk.Project != nil {
			app = lk.Project.App(strings.TrimPrefix(t.VaultRel, lk.Project.Entry+"/"))
		}
		out = append(out, protectedFile{Name: n, App: app, Tag: enc.Tag(), Target: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func tagList(files []protectedFile) []string {
	var tags []string
	for _, f := range files {
		if f.Tag != "" && !slices.Contains(tags, f.Tag) {
			tags = append(tags, f.Tag)
		}
	}
	sort.Strings(tags)
	return tags
}

// resolveTag picks the file of the current folder's project with tag (doc 06
// §15.4). No file, or more than one, is an error that lists the options: the
// CLI never chooses on its own.
func (a *App) resolveTag(tag, cmd string) (encTarget, error) {
	files := a.projectFiles(a.cwd())
	var hits []string
	var hit encTarget
	var same []protectedFile
	apps := false
	for _, f := range files {
		if f.Tag == tag {
			hits = append(hits, f.Name)
			hit = f.Target
			same = append(same, f)
			apps = apps || f.App != ""
		}
	}
	if lk := a.regFind(a.cwd()); len(hits) > 1 && apps && lk.Project != nil {
		return encTarget{}, fmt.Errorf("mais de uma aplicação de %s tem o ambiente %s nesta pasta; diga qual: %s", lk.Project.Name, tag, nameCommands(lk.Project, same, cmd))
	}
	switch {
	case len(hits) == 1:
		return hit, nil
	case len(hits) > 1:
		return encTarget{}, fmt.Errorf("mais de um arquivo tem o ambiente %s (%s); troque o ambiente de um deles no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Aplicação, ambiente e pasta", tag, strings.Join(hits, ", "))
	}
	if tags := tagList(files); len(tags) > 0 {
		return encTarget{}, noEnvError(fmt.Sprintf("nenhum arquivo deste projeto tem o ambiente %s; este projeto tem: %s", tag, strings.Join(tags, ", ")))
	}
	if len(files) > 0 {
		return encTarget{}, noEnvError(fmt.Sprintf("nenhum arquivo deste projeto tem o ambiente %s; dê um ambiente a um arquivo no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Aplicação, ambiente e pasta", tag))
	}
	return encTarget{}, noEnvError(fmt.Sprintf("esta pasta não tem arquivos protegidos, e nenhum projeto se chama %s. Proteja a pasta ou crie o projeto no EnvGuard: Segredos", tag))
}

// tagOwner returns the name of another file of dir's project that already has
// tag, or "".
func (a *App) tagOwner(dir, tag, except string) string {
	if tag == "" {
		return ""
	}
	for _, f := range a.projectFiles(dir) {
		if f.Tag == tag && f.App == "" && f.Name != except {
			return f.Name
		}
	}
	return ""
}

// noDefaultHint explains, when the folder has neither a default nor .env.enc
// but has protected files, how to choose one (decision 14, revised by doc 06
// §22.2: the CLI never chooses on its own, but follows the default the person
// marked).
func (a *App) noDefaultHint(cmd string) string {
	files := a.projectFiles(a.cwd())
	if len(files) == 0 {
		return ""
	}
	if lk := a.regFind(a.cwd()); lk.Project != nil && slices.ContainsFunc(files, func(f protectedFile) bool { return f.App != "" }) {
		return fmt.Sprintf("esta pasta tem mais de um arquivo de %s; diga qual: %s", lk.Project.Name, nameCommands(lk.Project, files, cmd))
	}
	if tags := tagList(files); len(tags) > 0 {
		return fmt.Sprintf("este projeto não tem .env.enc nem ambiente padrão; escolha pelo ambiente: envguard %s <ambiente> (ambientes: %s), ou marque um ambiente padrão no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Usar como ambiente padrão", cmd, strings.Join(tags, ", "))
	}
	return fmt.Sprintf("este projeto não tem .env.enc nem ambiente padrão; marque um no EnvGuard: Segredos → Projetos → Abrir → ⋯ → Usar como ambiente padrão, ou escolha o arquivo: envguard %s -f <arquivo>", cmd)
}

// noEnvError: the folder has no file with that environment, so the word may
// be the name of a project (doc 06 §59).
type noEnvError string

func (e noEnvError) Error() string { return string(e) }

// looksLikeTag tells a tag from a file name in "edit <arg>": names have a dot
// or a path separator, tags never do.
func looksLikeTag(arg string) bool {
	return !strings.ContainsAny(arg, `./\`) && envfile.IsTag(strings.ToLower(arg))
}

// filesDir is the folder whose protected files run and edit use without -f:
// the current folder or, in a subfolder of a project that has no files of
// its own (src/, a folder without git), the nearest folder above it, up to
// the project folder, that has them.
func (a *App) filesDir() string {
	cwd := a.cwd()
	if cwd == "" || len(a.projectFiles(cwd)) > 0 {
		return cwd
	}
	_, root := a.projectEntry(cwd)
	// Compare by the resolved form: the project folder may come from git or
	// the registry resolved (/private/var on macOS) and the current folder
	// by a link (/var). The folders returned keep the form of cwd.
	rel, ok := relInside(root, cwd)
	if !ok || rel == "." {
		return cwd
	}
	d := filepath.Clean(cwd)
	for range strings.Split(rel, string(filepath.Separator)) {
		d = filepath.Dir(d)
		// Going up the literal path may leave the project when cwd came
		// through a link into it: stop at the first folder outside, or the
		// files of another folder would be taken as this project's.
		if _, in := relInside(root, d); !in {
			break
		}
		if len(a.projectFiles(d)) > 0 {
			return d
		}
	}
	return cwd
}

// relInside is the path of dir relative to root when dir is root or a folder
// inside it, comparing the link-resolved forms of both.
func relInside(root, dir string) (string, bool) {
	if root == "" || dir == "" {
		return "", false
	}
	rel, err := filepath.Rel(canonDir(root), canonDir(dir))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// canonDir is the absolute, link-resolved form of a folder, for comparing
// folders reached by different paths. It is never shown.
func canonDir(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Clean(p)
}

// sameForm is root (a folder that contains dir, as git gives it, resolved)
// in the form of dir, so the path shown is the one the person used; root
// itself when dir is not inside it.
func sameForm(dir, root string) string {
	rel, ok := relInside(root, dir)
	if !ok {
		return root
	}
	d := filepath.Clean(dir)
	if rel != "." {
		for range strings.Split(rel, string(filepath.Separator)) {
			d = filepath.Dir(d)
		}
	}
	if canonDir(d) != canonDir(root) {
		return root
	}
	return d
}

// resolveNamed is resolveEnc for a file given by name (-f, edit <arquivo>): in
// a subfolder of a project without files of its own, a relative name is also
// looked up in the folder run and edit use without -f (filesDir).
func (a *App) resolveNamed(file string) (encTarget, error) {
	t, err := a.resolveEnc(file)
	if err == nil || filepath.IsAbs(file) {
		return t, err
	}
	if d := a.filesDir(); d != "" && d != a.cwd() {
		if t2, err2 := a.inDir(d).resolveEnc(file); err2 == nil {
			return t2, nil
		} else {
			return t2, err2
		}
	}
	return t, err
}

// inDir is a copy of the App working in dir (a itself when dir is already
// the working folder).
func (a *App) inDir(dir string) *App {
	if dir == "" || dir == a.cwd() {
		return a
	}
	b := *a
	b.Getwd = func() (string, error) { return dir, nil }
	return &b
}

// pickEnc chooses the file of run and edit (doc 06 §22.2): by tag, by -f, or,
// without either, the default marked for the folder, else .env.enc. byDefault
// tells the file came from the default.
func (a *App) pickEnc(file, tag string, explicit bool, cmd string) (t encTarget, byDefault bool, err error) {
	if a.regTampered() {
		return encTarget{}, false, tamperedError()
	}
	if explicit {
		t, err = a.resolveNamed(file)
		return t, false, err
	}
	here := a.cwd()
	a = a.inDir(a.filesDir())
	if err := a.regFind(a.cwd()).unsignedPlaces(); err != nil {
		return encTarget{}, false, err
	}
	if tag != "" {
		t, err = a.resolveTag(tag, cmd)
		return t, false, err
	}
	fd := a.folderDefault(a.cwd())
	if fd.Stale {
		fmt.Fprintf(a.stderr(), "aviso: %s\n", staleDefaultWarning(fd.Marked))
	} else if (fd.Marked != "" || fd.Only) && fd.File != nil {
		return fd.File.Target, true, nil
	}
	t, err = a.resolveEnc(file)
	if err != nil {
		if hint := a.noDefaultHint(cmd); hint != "" {
			return encTarget{}, false, fmt.Errorf("%s", hint)
		}
		if file == ".env.enc" {
			if hint := outsideProjectHint(here, cmd); hint != "" {
				return encTarget{}, false, errors.New(hint)
			}
		}
		return t, false, err
	}
	return t, true, nil
}

// flagSet reports whether the flag name was given on the command line.
func flagSet(fs interface{ Visit(func(*flag.Flag)) }, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// outsideProjectHint explains a run (or edit) outside a project, when nothing
// protected was found (doc 06 §30.8): the personal folder or the root, a
// .env not yet protected, or only a template. It only checks that the files
// exist and never reads the .env (G3). "" when none applies.
func outsideProjectHint(dir, cmd string) string {
	if dir == "" {
		return ""
	}
	usage := "envguard run -- <comando>"
	if cmd != "run" {
		usage = "envguard " + cmd
	}
	if isHomeOrRoot(dir) {
		where := "a sua pasta pessoal"
		if d := filepath.Clean(dir); filepath.Dir(d) == d {
			where = "a raiz do sistema"
		}
		return "esta é " + where + ", não a pasta de um projeto. Entre na pasta do projeto: cd <pasta> && " + usage
	}
	again := "rode de novo"
	if cmd != "run" {
		again = "tente de novo"
	}
	if exists(filepath.Join(dir, ".env")) {
		return "o .env desta pasta ainda não está protegido. Proteja com envguard init (abre o EnvGuard em Proteger) e " + again + "."
	}
	for _, tpl := range envTemplates {
		if exists(filepath.Join(dir, tpl)) {
			return fmt.Sprintf("esta pasta só tem o modelo %s, ainda sem arquivo protegido. Proteja com envguard init (abre o EnvGuard em Proteger, a partir do modelo) e %s.", tpl, again)
		}
	}
	return ""
}

// exists reports whether path exists, without reading it.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// isHomeOrRoot: dir is the personal folder or the root of a disk.
func isHomeOrRoot(dir string) bool {
	dir = filepath.Clean(dir)
	if filepath.Dir(dir) == dir {
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	home = filepath.Clean(home)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(home, dir)
	}
	if home == dir {
		return true
	}
	a, errA := filepath.EvalSymlinks(home)
	b, errB := filepath.EvalSymlinks(dir)
	return errA == nil && errB == nil && a == b
}
