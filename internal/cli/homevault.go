package cli

import (
	"bytes"
	"context"
	"errors"
	"filippo.io/age"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// homeVault wires the Cofre page of envguard home (doc 05 §6) to the vault.
type homeVault struct {
	a        *App
	srv      *homepage.Server // for the result of a Sincronizar that took long
	mu       sync.Mutex
	syncNote string
}

// startSync brings the vault up to date when the home opens (doc 05 §5, C9),
// without holding the page: the first round of the git queue (doc 06 §25.8).
// Without a repository, the first round only asks what the pages show.
func (h *homeVault) startSync() {
	dev, err := keystore.Load(h.a.devicePath())
	if err != nil || dev.Config.VaultRemote == "" || !h.a.vaultRepo(dev).Exists() {
		h.a.send.add(gitEvent{kind: evRefresh})
		return
	}
	done := h.a.send.requestSync("")
	go func() {
		o := <-done
		err := o.err
		if err == nil {
			h.a.publishRecovery(dev)
		}
		note := ""
		var ce *vault.ConflictError
		switch {
		case errors.As(err, &ce):
			note = "A sincronização ao abrir a home parou num conflito. Clique em Tentar de novo, no topo, para ver as variáveis e escolher o lado."
		case err != nil:
			note = "Não foi possível sincronizar ao abrir a home: " + plainGitError(err).Error()
		}
		h.mu.Lock()
		h.syncNote = note
		h.mu.Unlock()
	}()
}

func (h *homeVault) device() *keystore.Device {
	dev, err := keystore.Load(h.a.devicePath())
	if err != nil {
		return nil
	}
	h.a.adoptVaultRecovery(dev)
	return dev
}

// view builds the Cofre page: vault state, one row per vault folder, and the
// project files still outside the vault. Only names and states.
// index is the index of the home for the same scan, if the page has it.
func (h *homeVault) view(scan []string, index []projects.Project) homepage.VaultView {
	a := h.a
	dev := h.device()
	repo := a.vaultRepo(dev)
	st := a.vaultState(repo)
	v := homepage.VaultView{
		Dir: st.Dir, Remote: st.Remote, Exists: st.Exists,
		LastCommit: st.LastCommit, Pending: st.Pending, Behind: st.Behind, Dirty: st.Dirty,
	}
	if !st.LastTime.IsZero() {
		v.LastTime = st.LastTime.Format("02/01 15:04")
	}
	h.mu.Lock()
	v.SyncNote = h.syncNote
	h.mu.Unlock()
	if !st.Exists {
		return v
	}
	if q := a.send; q != nil && q.wake != nil && st.Remote != "" {
		v.Sending = q.sendingNow()
		if snap := q.snap.Load(); !v.Sending && v.Pending > 0 && snap != nil && time.Since(snap.at) < checkingFor {
			v.Checking = true
		}
	}

	roots := a.knownRoots(scan)
	entries := map[string]string{} // entry -> folder on this machine
	for root, entry := range roots {
		if entry != "" {
			entries[entry] = root
		}
	}
	for e, f := range a.loadLinks() {
		entries[e] = f
	}
	// "Pasta neste computador" and the project name come from the registry
	// (doc 06 §24.6).
	names := map[string]string{}
	reg, mine := a.myRegistry()
	if reg != nil {
		for _, id := range reg.IDs() {
			if _, p := reg.Resolve(id); p != nil && names[p.Entry] == "" {
				names[p.Entry] = p.Name
			}
		}
	}
	if mine != nil {
		for _, f := range sortedKeys(mine.Folders) {
			if _, p := reg.Resolve(mine.Folders[f]); p != nil {
				entries[p.Entry] = f
			}
		}
	}
	dirty := map[string]bool{}
	for _, d := range st.Dirty {
		dirty[d] = true
	}
	self := ""
	if dev != nil {
		self = dev.Recipient()
	}
	v.Device = self

	groups := map[string][]string{}
	var order []string
	for _, f := range st.Files {
		dir := path.Dir(f)
		if _, ok := groups[dir]; !ok {
			order = append(order, dir)
		}
		groups[dir] = append(groups[dir], path.Base(f))
	}
	for _, dir := range order {
		if dir == projects.OrganizeDir {
			continue // listed in Projetos, under "A organizar"
		}
		row := homepage.VaultRow{Entry: dir, Files: groups[dir]}
		best := ""
		for e, folder := range entries {
			if (dir == e || strings.HasPrefix(dir, e+"/")) && len(e) > len(best) {
				best = e
				row.Folder = filepath.Join(folder, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(dir, e), "/")))
			}
		}
		named := ""
		for e, n := range names {
			if (dir == e || strings.HasPrefix(dir, e+"/")) && len(e) > len(named) {
				named, row.Name = e, n
			}
		}
		row.State, row.Class = "ligado pelo git do projeto", "ok"
		if strings.HasPrefix(dir, "local/") {
			row.State = "ligação manual"
		}
		changed, noAccess := false, false
		for _, name := range groups[dir] {
			rel := dir + "/" + name
			if dirty[rel] {
				changed = true
			}
			if self != "" && !hasRecipient(filepath.Join(st.Dir, filepath.FromSlash(rel)), self) {
				noAccess = true
				v.NoAccess++
			} else if self != "" {
				v.Readable++
			}
		}
		switch {
		case changed:
			row.State, row.Class = "alterado fora do EnvGuard", "bad"
		case noAccess:
			row.State, row.Class = "sem acesso deste computador", "warn"
		case row.Folder == "":
			row.State, row.Class = "não encontrado aqui", "warn"
			row.Search = true
			if strings.HasPrefix(dir, "local/") {
				row.Link = strings.Join(strings.SplitN(dir, "/", 3)[:2], "/")
			}
		}
		v.Rows = append(v.Rows, row)
	}

	recovery := ""
	if dev != nil {
		recovery = dev.Config.RecoveryRecipient
	}
	// A computer that has not received access yet does not know the
	// recovery key: the one the vault records counts when it opens every
	// file, as in adoptVaultRecovery (B4 do manual, regressão do A3).
	// Not when this computer's own recovery key opens the files: the
	// repository's computadores.json is not signed (see revoke).
	vr := vaultRecovery(repo.Dir)
	if vr == "" || vr == recovery || !opensAll(repo, vr) || (recovery != "" && opensAll(repo, recovery)) {
		vr = ""
	}
	v.Computers = computers(repo, st.Files, self, recovery, vr)

	// Project files outside the vault (doc 04 model): offered to move.
	list := index
	if list == nil {
		// With the vault folder, the index does not ask git about the
		// vault files, which are skipped below.
		list, _ = projects.Build(projects.Options{AuditPath: a.auditPath(), Scan: scan, ScanDir: scanEnc, VaultDir: a.vaultDir(), Git: a.gitSource()})
	}
	for _, p := range list {
		if p.Missing || p.Problem != "" {
			continue
		}
		if _, in := repo.Contains(p.File); in {
			continue
		}
		vt, ok := a.vaultTarget(p.File)
		if !ok {
			continue
		}
		row := homepage.VaultRow{Entry: path.Dir(vt.VaultRel), Files: []string{filepath.Base(p.File) + " (no projeto)"}, Folder: p.Root, State: "modelo antigo", Class: "warn"}
		if _, err := os.Stat(vt.Path); err == nil {
			row.State = "duas versões; vale a do projeto"
		} else {
			row.Move = p.File
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

func hasRecipient(file, recipient string) bool {
	data, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		return false
	}
	for _, r := range enc.Recipients {
		if r == recipient {
			return true
		}
	}
	return false
}

// knownRoots finds project folders: from the audit and from the scanned
// folders (git repositories up to a few levels deep). The value is the
// project's vault entry from its remote, "" without one.
// vaultMap is the vault folder and its entries (entry -> project folder here),
// for the index to show vault files under their project.
func (a *App) vaultMap(scan []string) (string, map[string][]string) {
	entries := map[string][]string{}
	for root, entry := range a.knownRoots(scan) {
		if entry != "" {
			entries[entry] = append(entries[entry], root)
		}
	}
	for e := range entries {
		sort.Strings(entries[e])
	}
	for e, f := range a.loadLinks() {
		entries[e] = []string{f}
	}
	// The folders of this machine in the registry (doc 06 §24) win.
	if reg, mine := a.myRegistry(); mine != nil {
		reged := map[string][]string{}
		for f, id := range mine.Folders {
			if p := reg.Projects[id]; p != nil {
				reged[p.Entry] = append(reged[p.Entry], f)
			}
		}
		for e, fs := range reged {
			sort.Strings(fs)
			entries[e] = fs
		}
	}
	return a.vaultDir(), entries
}

func (a *App) knownRoots(scan []string) map[string]string {
	roots := map[string]string{}
	add := func(dir string) {
		if dir == "" {
			return
		}
		if _, ok := roots[dir]; ok || len(roots) >= 500 {
			return
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return
		}
		// The remote is kept between pages while the repository's
		// configuration does not change: one git call per folder on every
		// page made the home slow on Windows.
		// In the home, the answer comes from the git queue (doc 06 §25.8).
		roots[dir] = vault.NormalizeRemote(a.gitSource().Origin(dir))
	}
	if events, err := audit.ReadAll(a.auditPath()); err == nil {
		for _, ev := range events {
			for _, k := range []string{"project_root", "project"} {
				if s, ok := ev.Fields[k].(string); ok {
					add(s)
				}
			}
		}
	}
	// One time budget for every folder searched: the vault page is drawn
	// again on each visit (achado 75 da bateria de QA).
	deadline := time.Now().Add(findRootsBudget)
	for _, dir := range scan {
		for _, r := range scanCache.roots(dir, deadline) {
			add(r)
		}
	}
	return roots
}

// scanCache keeps what the search of a folder found for scanTTL: the folders
// searched stay on the Cofre page, which is drawn again on each visit, and
// walking them every time made it slow (achado 75 da bateria de QA). Only
// folder paths are kept, in memory. encCache does the same for the walk that
// looks for protected files in those folders (reteste do achado 75: the git
// folders were kept, but the .env.enc files were looked for on each visit).
var (
	scanCache = &rootsCache{found: map[string]cachedRoots{}}
	encCache  = &rootsCache{found: map[string]cachedRoots{}}
)

var scanTTL = 5 * time.Minute

type cachedRoots struct {
	roots []string
	err   error
	at    time.Time
}

type rootsCache struct {
	mu    sync.Mutex
	found map[string]cachedRoots
}

func (c *rootsCache) roots(dir string, deadline time.Time) []string {
	out, _ := c.get(dir, func(d string) ([]string, error) {
		return findGitRootsUntil(d, 4, deadline), nil
	})
	return out
}

// get returns what load found in dir, walking it only when nothing was kept
// for it in the last scanTTL.
func (c *rootsCache) get(dir string, load func(string) ([]string, error)) ([]string, error) {
	key := filepath.Clean(dir)
	c.mu.Lock()
	hit, ok := c.found[key]
	c.mu.Unlock()
	if ok && time.Since(hit.at) < scanTTL {
		return hit.roots, hit.err
	}
	roots, err := load(dir)
	c.mu.Lock()
	if len(c.found) > 100 {
		c.found = map[string]cachedRoots{}
	}
	c.found[key] = cachedRoots{roots: roots, err: err, at: time.Now()}
	c.mu.Unlock()
	return roots, err
}

// scanEnc is projects.Scan through encCache, for the Cofre page.
func scanEnc(dir string) ([]string, error) {
	return encCache.get(dir, func(d string) ([]string, error) {
		return projects.ScanUntil(d, time.Now().Add(findRootsBudget))
	})
}

// Limits of the search for project folders (achado 75 da bateria de QA): a
// big folder never holds the page.
var (
	findRootsBudget  = 3 * time.Second
	findRootsMaxDirs = 20000
)

// findGitRoots walks dir up to depth levels for folders holding a .git.
// The walk stops at findRootsMaxDirs folders or at deadline, keeping what it
// found.
func findGitRoots(dir string, depth int) []string {
	return findGitRootsUntil(dir, depth, time.Now().Add(findRootsBudget))
}

func findGitRootsUntil(dir string, depth int, deadline time.Time) []string {
	var out []string
	base := strings.Count(filepath.Clean(dir), string(filepath.Separator))
	seen := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		seen++
		if seen > findRootsMaxDirs || (seen%64 == 0 && time.Now().After(deadline)) {
			return filepath.SkipAll
		}
		switch d.Name() {
		case "node_modules", "vendor", ".venv", "venv", "dist", "build", ".cache":
			return filepath.SkipDir
		}
		if strings.Count(filepath.Clean(p), string(filepath.Separator))-base > depth {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
			out = append(out, p)
			return filepath.SkipDir
		}
		if d.Name() != "." && strings.HasPrefix(d.Name(), ".") && p != dir {
			return filepath.SkipDir
		}
		return nil
	})
	return out
}

// linkCandidates offers folders for an entry without remote: scanned git
// projects without remote, and folders with the entry's name.
func (h *homeVault) linkCandidates(entry string, scan []string) []homepage.LinkCandidate {
	name := path.Base(entry)
	seen := map[string]bool{}
	var out []homepage.LinkCandidate
	vaultDir := h.a.vaultDir()
	for root, e := range h.a.knownRoots(scan) {
		if e != "" || seen[root] || samePath(root, vaultDir) {
			continue // the vault itself is never a project folder
		}
		seen[root] = true
		note := "sem repositório remoto no git"
		if _, err := os.Stat(filepath.Join(root, ".env.example")); err == nil {
			note += " · tem .env.example"
		}
		if filepath.Base(root) == name {
			note += " · mesmo nome da entrada"
		}
		out = append(out, homepage.LinkCandidate{Path: root, Note: note})
	}
	sort.Slice(out, func(i, j int) bool {
		bi, bj := filepath.Base(out[i].Path) == name, filepath.Base(out[j].Path) == name
		if bi != bj {
			return bi
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

// captured runs fn with the App's output in a buffer, for actions started from
// the page; returns what fn printed.
func (a *App) captured(fn func(*App) int) (string, int) {
	var buf bytes.Buffer
	sub := *a
	sub.Stdout, sub.Stderr = &buf, &buf
	sub.Stdin = strings.NewReader("")
	code := fn(&sub)
	return strings.TrimSpace(buf.String()), code
}

func (h *homeVault) sync(prefer string) (string, []homepage.VaultConflict, error) {
	dev := h.device()
	if dev == nil {
		return "", nil, errors.New("este computador ainda não foi configurado: rode envguard num terminal fora do agente de IA")
	}
	if h.a.send == nil || h.a.send.wake == nil {
		repo := h.a.vaultRepo(dev)
		res, err := repo.SyncPrefer(context.Background(), prefer)
		h.a.regInvalidate()
		return h.syncResult(syncOutcome{res: res, err: err}, prefer)
	}
	// The git queue syncs (doc 06 §25.8); past homeJobWait, the result shows
	// on a next page.
	done := h.a.send.requestSync(prefer)
	select {
	case o := <-done:
		return h.syncResult(o, prefer)
	case <-time.After(homeJobWait):
	}
	go func() {
		msg, conflicts, err := h.syncResult(<-done, prefer)
		if h.srv != nil {
			h.srv.SyncDone(msg, conflicts, err)
		}
	}()
	return "", nil, homepage.ErrLater
}

// syncResult is what the page says of a sync asked by Sincronizar.
func (h *homeVault) syncResult(o syncOutcome, prefer string) (string, []homepage.VaultConflict, error) {
	res, err := o.res, o.err
	var ce *vault.ConflictError
	if errors.As(err, &ce) {
		var out []homepage.VaultConflict
		for _, c := range ce.Conflicts {
			what := strings.Join(c.Vars, ", ")
			if what == "" {
				what = c.Why
			} else if c.Why != "" {
				what += " (" + c.Why + ")"
			}
			out = append(out, homepage.VaultConflict{File: h.a.vaultLabel(c.File), What: what})
		}
		_ = audit.Open(h.a.auditPath()).Append("vault", "", map[string]any{"action": "sync", "result": "conflito", "files": len(ce.Conflicts)})
		return "", out, errors.New("a sincronização parou num conflito; nada foi alterado")
	}
	if err != nil {
		return "", nil, plainGitError(err)
	}
	h.mu.Lock()
	h.syncNote = ""
	h.mu.Unlock()
	fields := map[string]any{"action": "sync", "pulled": res.Pulled, "merged": res.Merged, "pushed": res.Pushed}
	if prefer != "" {
		fields["prefer"] = prefer
	}
	_ = audit.Open(h.a.auditPath()).Append("vault", "", fields)
	switch {
	case res.UpToDate:
		return "Cofre em dia com o repositório privado.", nil, nil
	case res.Merged:
		return "Alterações daqui e do repositório privado juntadas e enviadas.", nil, nil
	case res.Pulled:
		return "Alterações do repositório privado trazidas.", nil, nil
	default:
		return "Alterações enviadas ao repositório privado.", nil, nil
	}
}

func (h *homeVault) test(url string) error {
	// The same checks as the connection itself, so a refusal shows here and
	// not only in the terminal (achado A5 do manual).
	if vault.NormalizeRemote(url) == "" && !filepath.IsAbs(url) {
		return errors.New("endereço inválido; use o do repositório privado, ex.: git@github.com:voce/envguard-cofre.git")
	}
	if dev := h.device(); dev != nil && dev.Config.VaultRemote == url && h.a.vaultRepo(dev).Exists() {
		return errors.New("o cofre já usa esse repositório")
	}
	if h.a.send != nil && h.a.send.wake != nil {
		// In the home, the address is tried by the git queue, before the
		// approval, in connect (doc 06 §25.8): the page runs no git.
		return nil
	}
	_, err := vault.LsRemote(context.Background(), url)
	return plainGitError(err)
}

// tryRemote tries the address in the git queue; its refusal shows on the
// page before any approval (achado A5 do manual).
func (h *homeVault) tryRemote(url string) error {
	var err error
	h.a.inGit(func(*App) { _, err = vault.LsRemote(context.Background(), url) })
	return plainGitError(err)
}

// connect saves the remote after a full authentication, approved in the
// home's window (doc 06 §27.3); the result goes back to the home.
func (h *homeVault) connect(w *homepage.Window, url string) (string, error) {
	if h.a.send != nil && h.a.send.wake != nil {
		if err := h.tryRemote(url); err != nil {
			return "", err
		}
	}
	return h.a.withHomeWindow(w, "Repositório conectado ao cofre.", "o repositório não foi conectado", func(b *App) int {
		code := b.vaultRemote(url)
		if code != 0 {
			fmt.Fprintln(h.a.stderr(), "EnvGuard: o repositório do cofre não foi gravado.")
		}
		return code
	})
}

// checkKey validates a public key pasted in the home.
func (h *homeVault) checkKey(pub string) error {
	if _, err := age.ParseX25519Recipient(pub); err != nil {
		return errors.New("chave pública inválida: ela começa com age1 e aparece em Configuração no outro computador")
	}
	dev := h.device()
	if dev != nil && dev.Recipient() == pub {
		return errors.New("essa é a chave deste computador; cole a do outro")
	}
	if dev != nil && dev.Config.RecoveryRecipient == pub {
		return errRecoveryKey
	}
	if files := h.vaultFiles(); len(files) > 0 && countWith(files, pub) == len(files) {
		return errors.New("essa chave já tem acesso ao cofre; nada foi feito")
	}
	return nil
}

// errRecoveryKey refuses the recovery key in Dar acesso and Tirar acesso: it
// is not a computer, and it changes only by Criar outra.
var errRecoveryKey = errors.New("essa é a chave de recuperação, não a de um computador; para trocá-la, use Configuração → Recuperação → Criar outra chave de recuperação.")

// vaultFiles are the vault's files, full paths.
func (h *homeVault) vaultFiles() []string {
	repo := &vault.Repo{Dir: h.a.vaultDir()}
	var out []string
	for _, rel := range repo.Files() {
		out = append(out, filepath.Join(repo.Dir, filepath.FromSlash(rel)))
	}
	return out
}

// countWith counts the files that open with the key pub.
func countWith(files []string, pub string) int {
	n := 0
	for _, f := range files {
		if hasRecipient(f, pub) {
			n++
		}
	}
	return n
}

// grant gives another device access to every vault file (recipients add
// --cofre): approval in the home's window (doc 06 §27.3), re-encryption, one
// commit and the push.
func (h *homeVault) grant(w *homepage.Window, pub, name string) (string, error) {
	// The same checks as the form: nothing is written without an approval.
	if err := h.checkKey(pub); err != nil {
		return "", err
	}
	return h.a.withHomeWindow(w, "Acesso dado. No outro computador, clique em Sincronizar.", "o acesso não foi dado", func(b *App) int {
		if code := b.cmdRecipients([]string{"add", pub, "--cofre"}); code != 0 {
			fmt.Fprintln(h.a.stderr(), "EnvGuard: o acesso não foi dado.")
			return code
		}
		if dev := h.device(); dev != nil {
			repo := h.a.vaultRepo(dev)
			if cleanComputerName(name) != "" {
				h.a.setComputerName(repo, pub, name)
			}
			// The new computer takes the vault's recovery key (achado A2).
			h.a.setVaultRecovery(repo, dev.Config.RecoveryRecipient)
		}
		return 0
	})
}

// create makes an empty vault from the home, for a device configured before
// the vault existed. Nothing secret and no configuration change: no approval.
func (h *homeVault) create() (string, error) {
	dev := h.device()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado: rode envguard num terminal fora do agente de IA")
	}
	repo := h.a.vaultRepo(dev)
	if repo.Exists() {
		return "O cofre já existe.", nil
	}
	// git init: in the home, by the git queue (doc 06 §25.8).
	if _, err := h.a.pageGit(func(*App) (string, error) { return "", repo.Ensure() }); err != nil {
		return "", err
	}
	return "Cofre criado em " + repo.Dir + ". Conecte um repositório privado abaixo para não perder os arquivos se perder este computador.", nil
}

func (h *homeVault) link(entry, folder string) error {
	msg, code := h.a.captured(func(a *App) int { return a.vaultLink([]string{entry, folder}) })
	if code != 0 {
		return errors.New(strings.TrimPrefix(msg, "erro: "))
	}
	return nil
}

// homeVault is a homeVault on a.
func (a *App) homeVault() *homeVault { return &homeVault{a: a} }

// moveInGit is move run by the git queue: it asks git about the project and
// removes the file from the project's git (doc 06 §25.8).
func (h *homeVault) moveInGit(file string) (string, error) {
	return h.a.pageGit(func(b *App) (string, error) { return b.homeVault().move(file) })
}

func (h *homeVault) move(file string) (string, error) {
	msg, code := h.a.captured(func(a *App) int {
		a.Getwd = func() (string, error) { return filepath.Dir(file), nil }
		return a.vaultMove([]string{"--yes", file})
	})
	if code != 0 {
		return "", errors.New(strings.TrimPrefix(msg, "erro: "))
	}
	return strings.ReplaceAll(msg, "\n", " "), nil
}

// samePath compares two folders after resolving links.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if p, err := filepath.EvalSymlinks(a); err == nil {
		a = p
	}
	if p, err := filepath.EvalSymlinks(b); err == nil {
		b = p
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// vaultLabel names a file of the vault (its path inside the vault, with
// forward slashes) as the tables do: "Projeto · arquivo", or "A organizar ·
// arquivo", never the vault's folder (novo 34 da terceira rodada de QA; B3
// e B6 do manual).
func (a *App) vaultLabel(rel string) string {
	if name, ok := strings.CutPrefix(rel, projects.OrganizeDir+"/"); ok && name != "" {
		return "A organizar · " + name
	}
	if vf, ok := a.vaultFileOf(filepath.Join(a.vaultDir(), filepath.FromSlash(rel))); ok && vf.Name != "" {
		return vf.Name + " · " + vf.Rel
	}
	return rel
}

// pathLabel is vaultLabel for a whole path: "" for a file outside the vault.
func (a *App) pathLabel(file string) string {
	rel, ok := (&vault.Repo{Dir: a.vaultDir()}).Contains(file)
	if !ok {
		return ""
	}
	return a.vaultLabel(rel)
}
