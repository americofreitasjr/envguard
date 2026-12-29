package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// ---------------------------------------------------------------- locations

func (a *App) vaultDir() string {
	if a.VaultPath != "" {
		return a.VaultPath
	}
	d, _ := vault.DefaultDir()
	return d
}

func (a *App) linksPath() string { return vault.LinksPath(a.auditPath()) }

func (a *App) loadLinks() vault.Links {
	l, err := vault.LoadLinks(a.linksPath())
	if err != nil {
		fmt.Fprintf(a.stderr(), "aviso: %v\n", err)
		return vault.Links{}
	}
	return l
}

// vaultRepo is the vault with the remote from the device, if any.
func (a *App) vaultRepo(dev *keystore.Device) *vault.Repo {
	r := &vault.Repo{Dir: a.vaultDir()}
	if dev != nil {
		r.Remote = dev.Config.VaultRemote
	}
	return r
}

// ---------------------------------------------------------------- resolution

// encTarget is the .env.enc an operation uses, after doc 05 §4.
type encTarget struct {
	// ByName is the project chosen by its name (doc 06 §59); nil otherwise.
	ByName      *registry.Project
	Path        string // file to read and write
	InVault     bool
	VaultRel    string // path inside the vault, forward slashes
	ProjectDir  string // project folder on this machine, if known
	ProjectFile string // where the file is, or would be, in the project
	Twin        string // the vault copy, when the project also has the file
}

// entryOf is the vault entry of the project of lk.
func (t encTarget) entryOf(lk regLookup) string {
	if lk.Project == nil {
		return ""
	}
	return lk.Project.Entry
}

// projectEntry finds the vault entry of the project that contains dir: the
// normalized git remote, or a manual link (projects without remote). root is
// the project folder.
func (a *App) projectEntry(dir string) (entry, root string) {
	// The registry of the vault first (doc 06 §24.4): the most specific folder
	// of this machine that contains dir.
	if lk := a.regFind(dir); lk.Project != nil {
		return lk.Project.Entry, lk.Folder
	}
	// In the home, git's answers come from the git queue (doc 06 §25.8).
	src := a.gitSource()
	root = src.Toplevel(dir)
	if root != "" {
		if e := vault.NormalizeRemote(src.Origin(root)); e != "" {
			return e, root
		}
	}
	if e, f := a.loadLinks().EntryFor(dir); e != "" {
		return e, f
	}
	if root == "" {
		root = dir
	}
	return "", root
}

// vaultTarget maps a project file to its place in the vault.
func (a *App) vaultTarget(projectFile string) (encTarget, bool) {
	entry, root := a.projectEntry(filepath.Dir(projectFile))
	t := encTarget{ProjectDir: root, ProjectFile: projectFile}
	if entry == "" {
		return t, false
	}
	rel := projects.RelPath(root, projectFile)
	repo := &vault.Repo{Dir: a.vaultDir()}
	t.Path = repo.Path(entry, rel)
	t.InVault = true
	t.VaultRel = entry + "/" + filepath.ToSlash(rel)
	return t, true
}

// resolveEnc picks the file for name (doc 05 §4): a path inside the vault is
// used as is; a file in the project wins (compatibility, C4); otherwise the
// project's file in the vault.
func (a *App) resolveEnc(name string) (encTarget, error) {
	p := name
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.cwd(), p)
	}
	repo := &vault.Repo{Dir: a.vaultDir()}
	if rel, ok := repo.Contains(p); ok {
		if _, err := os.Stat(p); err != nil {
			return encTarget{}, fmt.Errorf("%s não existe no cofre", rel)
		}
		return encTarget{Path: p, InVault: true, VaultRel: rel}, nil
	}
	vt, hasEntry := a.vaultTarget(p)
	lk := a.regFind(filepath.Dir(p))
	if hasEntry && len(lk.Placed) > 0 {
		// A file whose own folder is this one (doc 06 §61).
		var hits []protectedFile
		for _, f := range a.placed(lk) {
			if path.Base(f.Name) == filepath.Base(p) {
				hits = append(hits, f)
			}
		}
		if _, err := os.Stat(p); len(hits) == 1 && err != nil {
			return hits[0].Target, nil
		}
	}
	away := hasEntry && lk.notInFolder(strings.TrimPrefix(vt.VaultRel, vt.entryOf(lk)+"/"))
	if _, err := os.Stat(p); err == nil {
		t := encTarget{Path: p, ProjectDir: vt.ProjectDir, ProjectFile: p}
		if hasEntry && !away {
			if _, err := os.Stat(vt.Path); err == nil {
				t.Twin = vt.Path
			}
		}
		return t, nil
	}
	if hasEntry && !away {
		if _, err := os.Stat(vt.Path); err == nil {
			return vt, nil
		}
	}
	if hasEntry {
		if hint := a.otherFolderHint(vt, p); hint != "" && !away {
			return encTarget{}, fmt.Errorf("%s não existe nesta pasta; %s", name, hint)
		}
		return encTarget{}, a.missingInProject(name, vt)
	}
	return encTarget{}, fmt.Errorf("%s não existe nesta pasta. Para proteger o projeto, crie o .env com as variáveis e rode envguard init", name)
}

// missingInProject explains that name is not one of the files of the project
// of vt, naming the project and its files, never the vault's inner path.
func (a *App) missingInProject(name string, vt encTarget) error {
	project := filepath.Base(vt.ProjectDir)
	if lk := a.regFind(vt.ProjectDir); lk.Project != nil && lk.Project.Name != "" {
		project = lk.Project.Name
	}
	var names []string
	for _, f := range a.inDir(vt.ProjectDir).projectFiles(vt.ProjectDir) {
		names = append(names, f.Name)
	}
	if len(names) == 0 {
		return fmt.Errorf("%s não existe em %s, que ainda não tem arquivos protegidos; proteja no EnvGuard: Segredos → Variáveis → Mais ações → Proteger uma pasta", name, project)
	}
	return fmt.Errorf("%s não existe em %s; os arquivos deste projeto: %s", name, project, strings.Join(names, ", "))
}

// otherFolderHint names the folders of this project that do have protected
// files in the vault, when the command ran in another one (for example the
// repository root, with the file in api/). Empty when there are none.
func (a *App) otherFolderHint(vt encTarget, missing string) string {
	entry := strings.TrimSuffix(vt.VaultRel, "/"+filepath.ToSlash(projects.RelPath(vt.ProjectDir, missing)))
	if entry == vt.VaultRel || entry == "" {
		return ""
	}
	// Compare folders relative to the project: RelPath resolves symbolic
	// links (macOS keeps temporary folders under /var -> /private/var).
	here := path.Dir(filepath.ToSlash(projects.RelPath(vt.ProjectDir, missing)))
	var files []string
	seen := map[string]bool{}
	var dirs []string
	for _, f := range (&vault.Repo{Dir: a.vaultDir()}).Files() {
		rel, ok := strings.CutPrefix(f, entry+"/")
		if !ok {
			continue
		}
		dir := path.Dir(rel)
		if dir == here {
			continue
		}
		files = append(files, rel)
		if !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	if len(files) == 0 {
		return ""
	}
	const max = 3
	shown := files
	if len(shown) > max {
		shown = shown[:max]
	}
	msg := "este projeto tem arquivos protegidos em outra pasta: " + strings.Join(shown, ", ")
	if len(files) > max {
		msg += fmt.Sprintf(" e mais %d", len(files)-max)
	}
	if len(dirs) == 1 {
		if rel, err := filepath.Rel(filepath.FromSlash(here), filepath.FromSlash(dirs[0])); err == nil {
			msg += ". Rode o comando lá: cd " + filepath.ToSlash(rel)
		}
	} else {
		msg += ". Rode o comando na pasta do arquivo"
	}
	return msg
}

// twinWarning is shown when the project and the vault both hold the file.
func twinWarning(t encTarget) string {
	return fmt.Sprintf("há duas versões de %s (no projeto e no cofre); vale a do projeto. Para ficar só com o cofre: EnvGuard → Segredos → Projetos → Mover para o cofre", filepath.Base(t.ProjectFile))
}

// newRequest describes an operation on t, with the vault details (doc 05).
func (a *App) newRequest(op string, t encTarget, argv []string) (req *request.Request, err error) {
	// In the home, the git details come from what the git queue asked
	// before, and the request never waits for git: one round per request
	// was still slow with the project in a folder of the WSL (teste da
	// rc.11, 20/12/2026).
	g := a.reqGit()
	req, err = request.NewWith(op, t.Path, argv, g)
	if err != nil {
		return nil, err
	}
	dir := t.ProjectDir
	if t.InVault {
		pf := t.ProjectFile
		vf, ok := a.vaultFileOf(t.Path)
		if dir == "" && ok && vf.Folder != "" {
			// A vault file opened from the home: the folder linked on this
			// computer, for the approval's Pasta (achado 130 da bateria de QA).
			dir, pf = vf.Folder, filepath.Join(vf.Folder, filepath.FromSlash(vf.Rel))
		}
		req.SetProjectWith(dir, pf, t.VaultRel, g)
		if ok {
			req.Project = vf.Name
		}
	}
	if t.Twin != "" {
		req.Twin = t.Twin
	}
	if dir == "" {
		if t.InVault {
			// The project is the file's, never the one of the folder where
			// the command runs (doc 06 §59: run by the project's name).
			if app := a.appOf(t.Path); app != "" {
				req.Project += " · " + app
			}
			return req, nil
		}
		dir = a.cwd()
	}
	if lk := a.regFind(dir); lk.Project != nil {
		req.Project = lk.Project.Name
	}
	if app := a.appOf(t.Path); app != "" {
		req.Project += " · " + app // the application too (doc 06 §61.3)
	}
	return req, nil
}

// fileLabel names a file for the person: "<projeto> · <arquivo>" for a vault
// file, never the vault's folder (achado 66 da bateria de QA); the path
// otherwise.
func (a *App) fileLabel(t encTarget, project string) string {
	if !t.InVault {
		return t.Path
	}
	name := filepath.Base(t.Path)
	if vf, ok := a.vaultFileOf(t.Path); ok {
		name = vf.Rel
		if project == "" {
			project = vf.Name
		}
	}
	if project == "" {
		return name
	}
	return project + " · " + name
}

// commitVault commits the vault files an operation wrote, then pushes. A push
// failure only leaves the change pending (doc 05 §5). Files outside the vault
// are ignored.
func (a *App) commitVault(dev *keystore.Device, op string, files ...string) {
	repo := a.vaultRepo(dev)
	var rels []string
	for _, f := range files {
		if rel, ok := repo.Contains(f); ok {
			rels = append(rels, rel)
		}
	}
	if len(rels) == 0 {
		return
	}
	msg := op + " " + rels[0]
	if len(rels) > 1 {
		msg = fmt.Sprintf("%s %d arquivos", op, len(rels))
	}
	a.commitRels(repo, msg, rels)
}

// commitMove commits a file of the vault that went from src to dst (a
// rename, or a file linked from A organizar): one file, "renomear a → b",
// never "2 arquivos" (achado do teste da rc.14).
func (a *App) commitMove(dev *keystore.Device, op, dst, src string) {
	repo := a.vaultRepo(dev)
	d, okD := repo.Contains(dst)
	s, okS := repo.Contains(src)
	if !okD || !okS {
		a.commitVault(dev, op, dst, src)
		return
	}
	a.commitRels(repo, op+" "+s+" → "+d, []string{d, s})
}

// commitRels commits rels (relative to the vault) and pushes; in the home,
// the git queue does both in its next round (doc 06 §25.8) and this returns
// at once.
func (a *App) commitRels(repo *vault.Repo, msg string, rels []string) {
	if a.send != nil {
		a.send.commit(msg, rels...)
		return
	}
	if err := repo.Commit(msg, rels); err != nil {
		fmt.Fprintf(a.stderr(), "aviso: o arquivo foi gravado, mas o commit no cofre falhou: %v\n", err)
		return
	}
	if err := repo.PushQuiet(); err != nil {
		fmt.Fprintf(a.stderr(), "aviso: alteração gravada no cofre, mas não enviada ao repositório privado (%v); vai no próximo envio ou em Sincronizar, no EnvGuard (Cofre)\n", err)
	}
}

// pullBeforeEdit brings the vault up to date before an edit (doc 05 §5, C9).
// Returns false when a conflict must be solved first.
func (a *App) pullBeforeEdit(dev *keystore.Device) bool {
	repo := a.vaultRepo(dev)
	if repo.Remote == "" {
		return true
	}
	// In the home, editing never waits for the repository: the git queue
	// syncs when the home opens, on Sincronizar and after each change, and a
	// conflict shows on the Cofre (teste da rc.11, 20/12/2026; doc 05 §5).
	if a.send != nil {
		return true
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := repo.Sync(ctx)
	var ce *vault.ConflictError
	switch {
	case errors.As(err, &ce):
		fmt.Fprintf(a.stderr(), "erro: %v\nResolva no EnvGuard (envguard → Cofre).\n", err)
		return false
	case err != nil:
		fmt.Fprintf(a.stderr(), "aviso: não foi possível sincronizar o cofre antes de editar (%v); editando a versão local\n", err)
	}
	return true
}

// vaultNews brings what the other computers sent, for a command that did not
// find a name here: the WSL and the second computer only learn of a project or
// server when they ask (doc 06 §64). It says whether it is worth looking again.
// Without a private repository, or in the window (the git queue syncs), no.
func (a *App) vaultNews() bool {
	dev := a.loadDeviceQuiet()
	if dev == nil || dev.Config.VaultRemote == "" || a.send != nil {
		return false
	}
	repo := a.vaultRepo(dev)
	if !repo.Exists() {
		return false
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, vault.GitTimeout)
	defer cancel()
	_, err := repo.Sync(ctx)
	a.regInvalidate()
	var ce *vault.ConflictError
	switch {
	case errors.As(err, &ce):
		fmt.Fprintf(a.stderr(), "aviso: a sincronização do cofre parou num conflito; resolva no EnvGuard (%s → Cofre)\n", instance.Command())
	case err != nil:
		fmt.Fprintf(a.stderr(), "aviso: não foi possível buscar as novidades do cofre (%v)\n", plainGitError(err))
	}
	return err == nil
}

// ---------------------------------------------------------------- vault command

func (a *App) cmdVault(args []string) int {
	if len(args) == 0 {
		return a.vaultStatus()
	}
	switch args[0] {
	case "status":
		return a.vaultStatus()
	case "sync":
		return a.vaultSync(args[1:])
	case "remote":
		if len(args) != 2 {
			fmt.Fprintln(a.stderr(), "erro: uso: envguard vault remote <url>")
			return 2
		}
		return a.vaultRemote(args[1])
	case "clone":
		if len(args) != 2 {
			fmt.Fprintln(a.stderr(), "erro: uso: envguard vault clone <url>")
			return 2
		}
		return a.vaultClone(args[1])
	case "move":
		return a.vaultMove(args[1:])
	case "link":
		return a.vaultLink(args[1:])
	default:
		fmt.Fprintf(a.stderr(), "erro: subcomando desconhecido: %s\n", args[0])
		return 2
	}
}

func (a *App) vaultStatus() int {
	out := a.stdout()
	var dev *keystore.Device
	if d, err := keystore.Load(a.devicePath()); err == nil {
		dev = d
	}
	repo := a.vaultRepo(dev)
	st := repo.Status()
	fmt.Fprintf(out, "Cofre:          %s\n", st.Dir)
	if !st.Exists && dev == nil {
		fmt.Fprintln(out, "                ainda não criado. Comece configurando este computador: envguard")
		return 0
	}
	if !st.Exists {
		fmt.Fprintln(out, "                ainda não criado: proteger um projeto cria; para usar o cofre de outro computador, abra o EnvGuard (envguard) → Cofre → Conectar repositório")
		return 0
	}
	if st.Remote == "" {
		fmt.Fprintln(out, "Repositório:    nenhum")
		fmt.Fprintln(out, "                Se perder este computador, perde os arquivos do cofre; a chave de recuperação sozinha não basta.")
		fmt.Fprintln(out, "                Conecte um repositório privado no EnvGuard (envguard) → Cofre → Conectar repositório")
	} else {
		fmt.Fprintf(out, "Repositório:    %s\n", st.Remote)
		switch {
		case st.Pending > 0:
			fmt.Fprintf(out, "Envio:          %s (EnvGuard → Cofre → Sincronizar)\n", plural(st.Pending, "1 alteração não enviada", fmt.Sprintf("%d alterações não enviadas", st.Pending)))
		default:
			fmt.Fprintln(out, "Envio:          em dia")
		}
		if st.Behind > 0 {
			fmt.Fprintf(out, "                %s\n", plural(st.Behind, "1 alteração no repositório ainda não trazida", fmt.Sprintf("%d alterações no repositório ainda não trazidas", st.Behind)))
		}
	}
	if st.LastCommit != "" {
		fmt.Fprintf(out, "Último commit:  %s · %s\n", st.LastCommit, st.LastTime.Format("02/01/2006 15:04"))
	}
	for _, d := range st.Dirty {
		fmt.Fprintf(out, "ALTERADO FORA DO ENVGUARD: %s\n", d)
	}
	fmt.Fprintf(out, "Arquivos:       %d\n", len(st.Files))
	links := a.loadLinks()
	for _, f := range st.Files {
		line := "  " + f
		for e, folder := range links {
			if strings.HasPrefix(f, e+"/") {
				line += "  →  " + folder
			}
		}
		fmt.Fprintln(out, line)
	}
	return 0
}

func (a *App) vaultSync(args []string) int {
	stderr, out := a.stderr(), a.stdout()
	fs := a.flagSet("vault sync")
	keep := fs.String("manter", "", "num conflito, fica com os valores daqui (aqui) ou do remote (remote)")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	prefer := ""
	switch *keep {
	case "":
	case "aqui":
		prefer = vault.PreferOurs
	case "remote":
		prefer = vault.PreferTheirs
	default:
		fmt.Fprintln(stderr, "erro: use --manter aqui ou --manter remote")
		return 2
	}
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	repo := a.vaultRepo(dev)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := repo.SyncPrefer(ctx, prefer)
	if err != nil {
		var ce *vault.ConflictError
		if errors.As(err, &ce) {
			fmt.Fprintln(stderr, "A sincronização parou: a mesma variável mudou aqui e no repositório privado. Nada foi alterado.")
			for _, c := range ce.Conflicts {
				what := strings.Join(c.Vars, ", ")
				if what == "" {
					what = c.Why
				}
				fmt.Fprintf(stderr, "  %s: %s\n", c.File, what)
			}
			fmt.Fprintln(stderr, "Escolha o lado, só para essas variáveis (nada é decifrado):")
			fmt.Fprintln(stderr, "  envguard vault sync --manter aqui      fica com os valores deste computador")
			fmt.Fprintln(stderr, "  envguard vault sync --manter remote    fica com os valores do repositório privado")
			_ = audit.Open(a.auditPath()).Append("vault", "", map[string]any{"action": "sync", "result": "conflito", "files": len(ce.Conflicts)})
			return 1
		}
		fmt.Fprintf(stderr, "erro: %v\n", plainGitError(err))
		return 1
	}
	switch {
	case res.UpToDate:
		fmt.Fprintln(out, "Cofre em dia com o repositório privado.")
	case res.Merged:
		fmt.Fprintln(out, "Alterações daqui e do repositório privado juntadas.")
	case res.Pulled:
		fmt.Fprintln(out, "Alterações do repositório privado trazidas.")
	}
	if res.Pushed {
		fmt.Fprintln(out, "Alterações enviadas ao repositório privado.")
	}
	fields := map[string]any{"action": "sync", "pulled": res.Pulled, "merged": res.Merged, "pushed": res.Pushed}
	if prefer != "" {
		fields["prefer"] = prefer
	}
	_ = audit.Open(a.auditPath()).Append("vault", "", fields)
	return 0
}

// vaultRemote saves the remote URL in the device after a full authentication:
// redirecting the vault's pushes is a configuration change (doc 05 §5, C8).
// Before the approval it refuses the address of a project and a repository
// with content that is not this vault (doc 06 §32.4, R21); the address is
// saved only after the sync with it works, so a failure keeps the previous
// one.
func (a *App) vaultRemote(url string) int {
	stderr, out := a.stderr(), a.stdout()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	if vault.NormalizeRemote(url) == "" && !filepath.IsAbs(url) {
		fmt.Fprintln(stderr, "erro: endereço inválido; use o do repositório privado, ex.: git@github.com:voce/envguard-cofre.git")
		return 2
	}
	same := dev.Config.VaultRemote == url
	if same && a.vaultRepo(dev).Exists() {
		fmt.Fprintln(out, "Nada a mudar: o cofre já usa esse repositório.")
		return 0
	}
	if err := a.projectRemote(url, nil); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(a.baseCtx(), os.Interrupt)
	defer stop()
	var kind vault.RemoteState
	var err error
	a.inGit(func(*App) { kind, err = a.vaultRemoteKind(ctx, dev, url) }) // in the home, the git queue (doc 06 §25.8)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	empty := kind == vault.RemoteEmpty
	// The remote is already the one on the device: only the folder is missing,
	// nothing to authorize.
	if same {
		code := 0
		a.inGit(func(b *App) { code = b.vaultRemoteGit(ctx, dev, url, empty) })
		return code
	}
	before := dev.Config.VaultRemote
	code := a.authorizeConfigAfter(dev, []string{"vault", "remote", url}, func() map[string]any {
		dev.Config.VaultRemote = url
		return map[string]any{"vault_remote": url, "previous_vault_remote": before}
	}, func() int {
		code := 0
		a.inGit(func(b *App) { code = b.vaultRemoteGit(ctx, dev, url, empty) })
		return code
	}, func() { dev.Config.VaultRemote = before })
	if code != 0 {
		if before != "" {
			fmt.Fprintf(stderr, "O cofre continua com o repositório anterior: %s\n", before)
		}
		return code
	}
	// In the home, what the git queue committed while connecting (the
	// recovery key, this computer's name) went in a round that did not
	// know the address yet: the next round sends it (achado 4 das telas da
	// v0.5.0-rc.11).
	if a.send != nil {
		a.send.syncSoon()
	}
	fmt.Fprintf(out, "Repositório do cofre: %s\n", url)
	if before != "" {
		fmt.Fprintln(out, "O repositório antigo continua com as versões cifradas que já recebeu.")
	}
	fmt.Fprintln(out, "Mesmo privado, o repositório mostra quais projetos você tem e os nomes das variáveis; os valores continuam cifrados.")
	return 0
}

// errNotThisVault refuses a repository with content that is not this vault
// (doc 06 §32.4).
var errNotThisVault = errors.New("esse repositório já tem conteúdo e não é este cofre. Use um repositório vazio e privado, só para o cofre")

// vaultRemoteKind asks what url holds and refuses a repository with content
// that is not a vault: refs without main, or a main that is neither in this
// vault's history nor a vault's tree (doc 06 §32.4). Nothing is sent to url.
func (a *App) vaultRemoteKind(ctx context.Context, dev *keystore.Device, url string) (vault.RemoteState, error) {
	local := ""
	if repo := a.vaultRepo(dev); repo.Exists() {
		local = repo.Dir
	}
	kind, err := vault.RemoteKindFor(ctx, url, local)
	if err != nil {
		return kind, plainGitError(err)
	}
	if kind == vault.RemoteContent {
		return kind, errNotThisVault
	}
	return kind, nil
}

// projectRemote refuses the address of a known project (doc 06 §32.4): the
// remote of a folder of the index, or a project of the registry. SSH and
// HTTPS of the same repository, with or without .git, are the same address.
// scan are the folders searched in the home (Procurar projetos em…), whose
// projects are in the index too. In the home, a folder's remote is asked
// through the local lane of the git queue when the pages never asked it, so
// a project is never missed for lack of an answer (doc 06 §25.8, §32.6).
func (a *App) projectRemote(url string, scan []string) error {
	want := strings.ToLower(vault.NormalizeRemote(url))
	if want == "" {
		return nil
	}
	refuse := func(name string) error {
		return fmt.Errorf("esse é o repositório do projeto %s. Use um repositório só para o cofre.", name)
	}
	if reg, _, err := a.loadRegistry(); err == nil && reg != nil {
		for _, id := range reg.IDs() {
			if _, p := reg.Resolve(id); p != nil && strings.ToLower(p.Entry) == want {
				return refuse(p.Name)
			}
		}
	}
	src := a
	if a.send != nil && a.send.wake != nil && !a.gitLive {
		src = a.sure()
	}
	for root, entry := range src.knownRoots(scan) {
		if entry != "" && strings.ToLower(entry) == want {
			return refuse(filepath.Base(root))
		}
	}
	return nil
}

// vaultRemoteGit is the part of vaultRemote that runs git after the approval.
func (a *App) vaultRemoteGit(ctx context.Context, dev *keystore.Device, url string, empty bool) int {
	stderr, out := a.stderr(), a.stdout()
	repo := a.vaultRepo(dev)
	if !repo.Exists() {
		// Device configured before the vault existed: start it from the
		// remote, or create it and send it there.
		if !empty {
			if err := vault.Clone(ctx, url, repo.Dir); err != nil {
				fmt.Fprintf(stderr, "erro: %v\n", plainGitError(err))
				return 1
			}
			files := repo.Files()
			fmt.Fprintf(out, "Cofre trazido do repositório privado para %s (%s).\n", repo.Dir, count(len(files), "arquivo", "arquivos"))
			a.printAccessHint(dev, files)
			return 0
		}
		if err := repo.Ensure(); err != nil {
			fmt.Fprintf(stderr, "erro: %v\n", err)
			return 1
		}
		fmt.Fprintf(out, "Cofre criado em %s.\n", repo.Dir)
	}
	if !empty {
		fmt.Fprintln(out, "O repositório já tem um cofre; sincronizando.")
	}
	// A vault without files takes the repository's history, and with it the
	// repository's computadores.json: the name given in this computer's
	// setup is written again (B5 do manual).
	ownName := loadComputerNames(repo.Dir)[dev.Recipient()]
	if _, err := repo.Sync(ctx); err != nil {
		fmt.Fprintf(stderr, "aviso: %v\n", err)
		return 1
	}
	if ownName != "" && loadComputerNames(repo.Dir)[dev.Recipient()] == "" {
		a.setComputerName(repo, dev.Recipient(), ownName)
	}
	// The recovery key goes to the repository now, not only when the home
	// opens again: a second computer set up right after knows it (B9 do manual).
	a.publishRecovery(dev)
	fmt.Fprintln(out, "Cofre sincronizado.")
	return 0
}

// authorizeConfig asks for a full authentication, then applies change and
// saves the device. change returns the audit fields.
func (a *App) authorizeConfig(dev *keystore.Device, argv []string, change func() map[string]any) int {
	return a.authorizeConfigAfter(dev, argv, change, nil, nil)
}

// authorizeConfigAfter is authorizeConfig with a step between the change and
// saving the device: apply runs after the approval, with the change made in
// memory; if it fails, undo puts the device back and nothing is saved.
func (a *App) authorizeConfigAfter(dev *keystore.Device, argv []string, change func() map[string]any, apply func() int, undo func()) int {
	stderr := a.stderr()
	req, err := a.pageReq(request.NewNoFile("config", argv))
	if err != nil {
		fmt.Fprintf(stderr, "erro ao preparar pedido: %v\n", err)
		return 1
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	ctx, stop := signal.NotifyContext(a.baseCtx(), os.Interrupt)
	defer stop()
	grant, err := a.releaser(dev.Config).Release(ctx, req)
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	fields := change()
	if apply != nil {
		if code := apply(); code != 0 {
			if undo != nil {
				undo()
			}
			return code
		}
	}
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar a configuração deste computador: %v\n", err)
		return 1
	}
	if err := log.Append("config", req.ID, fields); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	return 0
}

// vaultClone creates the vault from the remote on a new machine (doc 05 §7),
// then saves the remote in the device (authenticated).
func (a *App) vaultClone(url string) int {
	stderr, out := a.stderr(), a.stdout()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	repo := a.vaultRepo(dev)
	if repo.Exists() {
		fmt.Fprintf(stderr, "erro: o cofre já existe em %s; para sincronizar: envguard vault sync\n", repo.Dir)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := vault.Clone(ctx, url, repo.Dir); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	files := (&vault.Repo{Dir: repo.Dir}).Files()
	fmt.Fprintf(out, "Cofre clonado em %s (%d arquivos).\n", repo.Dir, len(files))
	if dev.Config.VaultRemote != url {
		fmt.Fprintln(out, "Gravando o endereço do repositório neste computador (pede aprovação).")
		if code := a.authorizeConfig(dev, []string{"vault", "remote", url}, func() map[string]any {
			before := dev.Config.VaultRemote
			dev.Config.VaultRemote = url
			return map[string]any{"vault_remote": url, "previous_vault_remote": before}
		}); code != 0 {
			fmt.Fprintln(stderr, "O cofre foi trazido, mas o endereço do repositório não foi gravado; depois: envguard vault remote "+url)
			return code
		}
	}
	a.printAccessHint(dev, files)
	return 0
}

// printAccessHint tells how to give this device access to the vault files.
func (a *App) printAccessHint(dev *keystore.Device, files []string) {
	if len(files) == 0 {
		return
	}
	out := a.stdout()
	fmt.Fprintln(out, "\nOs arquivos ainda não estão cifrados para este computador. Chave pública deste computador:")
	fmt.Fprintf(out, "  %s\n", dev.Recipient())
	fmt.Fprintln(out, "Num computador que já lê o cofre (recomendado):")
	fmt.Fprintf(out, "  envguard recipients add %s --cofre\n", dev.Recipient())
	fmt.Fprintln(out, "Sem outro computador, aqui, com a chave de recuperação:")
	fmt.Fprintf(out, "  envguard recipients add %s --cofre --identity recuperacao.txt\n", dev.Recipient())
	fmt.Fprintln(out, "Depois, sincronize: envguard vault sync")
}

// vaultMove migrates a project .env.enc to the vault (doc 05 §8).
func (a *App) vaultMove(args []string) int {
	stderr, out := a.stderr(), a.stdout()
	fs := a.flagSet("vault move")
	yes := fs.Bool("yes", false, "tira o arquivo do projeto sem perguntar")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	name := ".env.enc"
	if fs.NArg() == 1 {
		name = fs.Arg(0)
	} else if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "erro: argumentos em excesso")
		return 2
	}
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	src := name
	if !filepath.IsAbs(src) {
		src = filepath.Join(a.cwd(), src)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s\n", readErr(name, err))
		return 1
	}
	vt, ok := a.vaultTarget(src)
	if !ok {
		fmt.Fprintln(stderr, "erro: este projeto não está num repositório git com endereço (GitHub, GitLab…); escolha a pasta dele no EnvGuard: Segredos → Projetos → Escolher a pasta")
		return 1
	}
	if existing, err := os.ReadFile(vt.Path); err == nil && string(existing) != string(data) {
		fmt.Fprintf(stderr, "erro: o cofre já tem uma versão diferente de %s (%s); use envguard edit no cofre ou apague uma das versões\n", name, a.fileLabel(vt, a.projectLabel(vt.ProjectDir)))
		return 1
	}
	repo := a.vaultRepo(dev)
	if err := repo.Ensure(); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(vt.Path), 0o700); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if err := writeFileAtomic(vt.Path, data, 0o600); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar no cofre: %v\n", err)
		return 1
	}
	if err := audit.Open(a.auditPath()).Append("vault", "", map[string]any{"action": "move", "file": src, "vault": vt.VaultRel}); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	a.commitVault(dev, "move", vt.Path)
	fmt.Fprintf(out, "Copiado para o cofre: %s\n", a.fileLabel(vt, a.projectLabel(vt.ProjectDir)))
	if *yes || a.askYes(fmt.Sprintf("Tirar %s do projeto? O cofre passa a valer.", name)) {
		root := gitRoot(filepath.Dir(src))
		removed := false
		if root != "" {
			if _, err := runGit(root, "rm", "-q", "--", src); err == nil {
				removed = true
				fmt.Fprintf(out, "Removido com git rm; faça o commit no projeto.\n")
			}
		}
		if !removed {
			if err := os.Remove(src); err != nil {
				fmt.Fprintf(stderr, "erro ao remover %s: %v\n", name, err)
				return 1
			}
			fmt.Fprintf(out, "Removido %s.\n", name)
		}
		if root != "" {
			if log, err := runGit(root, "log", "--all", "--format=%h", "-1", "--", src); err == nil && log != "" {
				fmt.Fprintln(out, "O arquivo continua no histórico do repositório do projeto: se o repositório não é só seu, trate os segredos como expostos e troque-os quando puder.")
			}
		}
	} else {
		fmt.Fprintln(out, "O arquivo do projeto continua e tem precedência sobre o cofre.")
	}
	return 0
}

// vaultLink links an entry without remote to a folder on this machine
// (doc 05 §7). Linking decrypts nothing and needs no approval.
func (a *App) vaultLink(args []string) int {
	stderr, out := a.stderr(), a.stdout()
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(stderr, "erro: uso: envguard vault link local/<nome> [pasta]")
		return 2
	}
	entry := args[0]
	if !strings.HasPrefix(entry, "local/") || !vault.ValidEntry(entry) {
		fmt.Fprintln(stderr, "erro: só entradas local/<nome> precisam de ligação; as outras vêm do endereço do repositório git do projeto")
		return 2
	}
	folder := a.cwd()
	if len(args) == 2 {
		folder = args[1]
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "erro: %s não é uma pasta\n", folder)
		return 2
	}
	before := a.loadLinks()[entry]
	if other, f := a.loadLinks().EntryFor(abs); other != "" && other != entry && f == abs {
		fmt.Fprintf(stderr, "erro: %s já é a pasta de %s\n", abs, other)
		return 1
	}
	if lk := a.regFind(abs); lk.Project != nil && lk.Project.Entry != entry && samePath(lk.Folder, abs) {
		fmt.Fprintf(stderr, "erro: %s já é a pasta de %s\n", abs, lk.Project.Entry)
		return 1
	}
	if _, err := a.registerFolder(nil, entry, abs, ""); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar a ligação: %v\n", err)
		return 1
	}
	_ = audit.Open(a.auditPath()).Append("vault", "", map[string]any{"action": "link", "entry": entry, "folder": abs, "previous_folder": before})
	fmt.Fprintf(out, "Pasta escolhida: %s → %s\n", a.projectLabel(abs), abs)
	if _, err := os.Stat(filepath.Join(a.vaultDir(), filepath.FromSlash(entry))); err != nil {
		fmt.Fprintln(out, "aviso: essa entrada ainda não tem arquivos no cofre.")
	}
	return 0
}
