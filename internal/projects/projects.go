// Package projects builds the index of .env.enc files shown by envguard home.
// The list comes from the audit log and from folders the user asks to scan; it is
// rebuilt on every call and nothing is stored. Only headers and variable names are
// read: nothing is ever decrypted here.
package projects

import (
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/safefiles"
)

// MaxFileSize caps how much of a .env.enc is read to list its names.
const MaxFileSize = 1 << 20

// MaxScanResults caps how many files one scan may add.
const MaxScanResults = 2000

// Project is one .env.enc file. It carries names and states, never values.
type Project struct {
	File     string // absolute path of the .env.enc
	Root     string // git root, or the file's folder outside git
	Name     string // last element of Root
	Rel      string // File relative to Root
	Remote   string // git remote "origin", if any
	Vars     []string
	Missing  bool   // the path came from the audit but the file is gone
	Problem  string // why the file could not be listed (link, size, format)
	NotGit   bool
	Recips   int
	Device   bool // this device's key is among the recipients
	Recovery bool // the recovery key is among the recipients
	// States that envguard check also looks at.
	PlainEnv    bool     // a plain .env sits next to the .env.enc
	PlainValues []string // names whose value is not encrypted
	Uncommitted bool
	Ignored     bool
	// Last operation recorded in the audit for this file.
	LastOp   string
	LastTime time.Time
	FromScan bool
	// Entry is the vault folder of a file kept in the vault (doc 05); Root is
	// then the project folder on this machine, or the vault folder if unknown.
	Entry string
	// Tag names the file's environment (doc 06 §15.1); "" when it has none.
	Tag string
	// Dir is the folder of this computer where envguard run finds the file
	// (doc 06 §22.1): the file's folder, or the project folder of a vault
	// file. "" for a vault file whose project has no folder here.
	Dir string
}

// Warnings lists the problems shown as badges in the index.
func (p Project) Warnings() []string {
	var w []string
	switch {
	case p.Missing:
		return []string{"não encontrado"}
	case p.Problem != "":
		return []string{p.Problem}
	}
	if p.PlainEnv {
		w = append(w, ".env em texto puro")
	}
	if len(p.PlainValues) > 0 {
		w = append(w, "valor sem cifra")
	}
	if p.Ignored {
		w = append(w, "ignorado pelo git")
	}
	if p.Uncommitted {
		w = append(w, "não commitado")
	}
	return w
}

// Options says where the index looks.
type Options struct {
	AuditPath string
	Scan      []string // folders to walk, besides the audit
	// ScanDir walks one folder of Scan; nil is Scan. The home passes one
	// that keeps what it found for a while (achado 75 da bateria de QA).
	ScanDir           func(dir string) ([]string, error)
	DeviceRecipient   string
	RecoveryRecipient string
	// VaultDir and VaultEntries show vault files under their project: entry
	// (e.g. github.com/acme/api or local/site) -> folders here (none if
	// unknown; two clones of one repository give two folders, doc 06 §22).
	VaultDir     string
	VaultEntries map[string][]string
	// Git answers the questions about git; nil asks git now (gitinfo.Live).
	// The home passes the answers its git worker keeps, so that building
	// the index runs no git (doc 06 §25.8, revisão de 20/12/2026).
	Git gitinfo.Source

	real func(string) string // set by Build
}

func (o Options) git() gitinfo.Source {
	if o.Git == nil {
		return gitinfo.Live{}
	}
	return o.Git
}

// OrganizeDir is the vault folder of files without a project yet (doc 06
// §15.2). Its files are listed apart, under "A organizar", not as projects.
const OrganizeDir = "a-organizar"

// RelPath is file relative to root, resolving links on both sides first: git
// returns the real path (/private/var on macOS, long names on Windows), which may
// differ from the path recorded. Falls back to the base name.
func RelPath(root, file string) string { return relPath(realDir, root, file) }

// realDir is dir with its links resolved, or dir itself when it does not
// resolve.
func realDir(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// realDirs is realDir asking the system once for each folder: Windows opens
// every folder of the path on each question, and the index asked four times
// for each file (doc 06 §67). It lives for one Build.
func realDirs() func(string) string {
	seen := map[string]string{}
	return func(dir string) string {
		r, ok := seen[dir]
		if !ok {
			r = realDir(dir)
			seen[dir] = r
		}
		return r
	}
}

func relPath(real func(string) string, root, file string) string {
	if root == "" {
		return filepath.Base(file)
	}
	root = real(root)
	file = filepath.Join(real(filepath.Dir(file)), filepath.Base(file))
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Base(file)
	}
	return rel
}

func IsEncName(name string) bool {
	return name == ".env.enc" || (strings.HasPrefix(name, ".env.") && strings.HasSuffix(name, ".enc") && len(name) > len(".env.enc"))
}

// sshDir is the vault's folder of SSH keys (sshkeys.Dir): not a project.
const sshDir = "ssh"

type seen struct {
	op   string
	time time.Time
	scan bool
}

// Build returns the index, sorted by project and file. Problems reading the audit
// or a scan folder become notes; the index still lists what it could.
func Build(opt Options) ([]Project, []string) {
	opt.real = realDirs()
	var notes []string
	paths := map[string]*seen{}
	add := func(p, op string, t time.Time, scan bool) {
		if p == "" || !filepath.IsAbs(p) {
			return
		}
		p = filepath.Clean(p)
		// Paths come from the audit (written by EnvGuard) or from a scan,
		// which checks the header: any *.enc name is accepted (doc 06 §15.5).
		if !strings.HasSuffix(filepath.Base(p), ".enc") {
			return
		}
		for _, dir := range []string{OrganizeDir, sshDir, safefiles.Dir} {
			if opt.VaultDir != "" && strings.HasPrefix(p, filepath.Join(opt.VaultDir, dir)+string(filepath.Separator)) {
				return
			}
		}
		s := paths[p]
		if s == nil {
			s = &seen{}
			paths[p] = s
		}
		if !t.IsZero() && !t.Before(s.time) { // the audit is in order: a later event of the same second wins
			s.time, s.op = t, op
		}
		s.scan = s.scan || scan
	}

	if opt.AuditPath != "" {
		events, err := audit.ReadAll(opt.AuditPath)
		if err != nil && !os.IsNotExist(err) {
			notes = append(notes, "não foi possível ler toda a auditoria: "+err.Error())
		}
		// Último uso (doc 06 §31.6): run and edit count only what happened.
		// The request names the file; its approval (run, edit opened) and
		// the save (edited) of the same RequestID mark the use. A request
		// denied, cancelled before the approval or expired does not count.
		reqFiles := map[string][]string{}
		reqOp := map[string]string{}
		for _, ev := range events {
			op := ev.Type
			if o, ok := ev.Fields["op"].(string); ok && o != "" {
				op = o
			}
			when := ev.Time
			if ev.RequestID != "" && reqOp[ev.RequestID] != "" {
				var use string
				switch {
				case ev.Type == "approved" && reqOp[ev.RequestID] == "run":
					use = "run"
				case ev.Type == "approved" && reqOp[ev.RequestID] == "edit":
					use = "edit-open"
				case ev.Type == "edited" && reqOp[ev.RequestID] == "edit":
					use = "edited"
				}
				if use != "" {
					for _, f := range reqFiles[ev.RequestID] {
						add(f, use, when, false)
					}
					continue
				}
			}
			if ev.Type == "original_removed" {
				continue // a file of Downloads, not of a project (doc 06 §31.5)
			}
			switch {
			case ev.Type == "requested" && (op == "run" || op == "edit"):
				// Known, but not yet a use: only the approval counts.
				when = time.Time{}
				if ev.RequestID != "" {
					reqOp[ev.RequestID] = op
					reqFiles[ev.RequestID] = eventFiles(ev.Fields)
				}
			case ev.Type == "requested" && (op == "export" || op == "export_all" || op == "rotate"):
				// Only the download marks a file as exported, never a
				// request denied or cancelled (achado 65 da bateria de QA).
				when = time.Time{}
			case ev.Type == "exported":
				op = "export"
			case ev.Type == "projects":
				// Files moved by Juntar: known under the new path, without
				// counting as a use; the old paths leave the index (achado 24).
				when = time.Time{}
				if list, ok := ev.Fields["moved_from"].([]any); ok {
					for _, item := range list {
						if s, ok := item.(string); ok {
							delete(paths, filepath.Clean(s))
						}
					}
				}
			}
			if f, ok := ev.Fields["file"].(string); ok {
				add(f, op, when, false)
			}
			if list, ok := ev.Fields["files"].([]any); ok {
				for _, item := range list {
					switch v := item.(type) {
					case string:
						add(v, op, when, false)
					case map[string]any:
						if s, ok := v["path"].(string); ok {
							add(s, op, when, false)
						}
					}
				}
			}
		}
	}

	scanDir := opt.ScanDir
	if scanDir == nil {
		scanDir = Scan
	}
	for _, dir := range opt.Scan {
		found, err := scanDir(dir)
		if err != nil {
			notes = append(notes, "varredura de "+dir+": "+err.Error())
		}
		for _, f := range found {
			add(f, "", time.Time{}, true)
		}
	}
	// The vault is always looked at: on a second computer, or after a sync
	// brought files made on another one, the audit of this computer does not
	// name them, and the Projetos page showed "0 arquivos" while the vault
	// had them (achado 1 das telas da v0.5.0-rc.11).
	if opt.VaultDir != "" && !containsPath(opt.Scan, opt.VaultDir) {
		if info, err := os.Stat(opt.VaultDir); err == nil && info.IsDir() {
			found, _ := scanDir(opt.VaultDir)
			for _, f := range found {
				add(f, "", time.Time{}, false)
			}
		}
	}

	out := make([]Project, 0, len(paths))
	for p, s := range paths {
		for _, pr := range inspect(p, opt) {
			pr.LastOp, pr.LastTime, pr.FromScan = s.op, s.time, s.scan
			out = append(out, pr)
		}
	}
	gitState(out, opt.git())
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Root != out[j].Root {
			return out[i].Root < out[j].Root
		}
		return out[i].Rel < out[j].Rel
	})
	return out, notes
}

func containsPath(list []string, p string) bool {
	for _, d := range list {
		if samePath(realDir, d, p) {
			return true
		}
	}
	return false
}

// eventFiles are the paths an audit event names, in "file" or "files".
func eventFiles(fields map[string]any) []string {
	var out []string
	if f, ok := fields["file"].(string); ok {
		out = append(out, f)
	}
	if list, ok := fields["files"].([]any); ok {
		for _, item := range list {
			switch v := item.(type) {
			case string:
				out = append(out, v)
			case map[string]any:
				if s, ok := v["path"].(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// Scan walks dir for .env.enc files. It skips dependency and VCS folders and never
// follows symbolic links.
func Scan(dir string) ([]string, error) {
	return ScanUntil(dir, time.Time{})
}

// ScanUntil is Scan that stops at deadline (zero: no deadline), keeping what
// it found: a big folder never holds the page (achado 75 da bateria de QA).
func ScanUntil(dir string, deadline time.Time) ([]string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &fs.PathError{Op: "varrer", Path: abs, Err: fs.ErrInvalid}
	}
	var out []string
	seen := 0
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; !deadline.IsZero() && seen%256 == 0 && time.Now().After(deadline) {
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", ".venv", "venv", "dist", "build":
				if p != abs {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if IsEncName(d.Name()) || (strings.HasSuffix(d.Name(), ".enc") && HasHeader(p)) {
			out = append(out, p)
			if len(out) >= MaxScanResults {
				return filepath.SkipAll
			}
		}
		return nil
	})
	return out, err
}

// inspect describes the file at path. A vault file whose project has more
// than one folder here (clones) gives one Project per folder.
func inspect(path string, opt Options) []Project {
	p := inspectFile(path, opt)
	if p.Missing || p.Problem != "" {
		return []Project{p}
	}
	return inVault(p, opt)
}

func inspectFile(path string, opt Options) Project {
	dir := filepath.Dir(path)
	p := Project{File: path, Root: dir, Dir: dir}
	info, err := os.Lstat(path)
	if err != nil {
		p.Missing = true
		p.Name = filepath.Base(dir)
		p.Rel = filepath.Base(path)
		return p
	}
	if root := opt.git().Toplevel(dir); root != "" {
		p.Root = filepath.Clean(root)
	} else {
		p.NotGit = true
	}
	p.Name = filepath.Base(p.Root)
	p.Rel = relPath(opt.real, p.Root, path)
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		p.Problem = "link simbólico ignorado"
		return p
	case !info.Mode().IsRegular():
		p.Problem = "não é um arquivo"
		return p
	case info.Size() > MaxFileSize:
		p.Problem = "arquivo grande demais"
		return p
	}
	data, err := readLimited(path)
	if err != nil {
		p.Problem = "não foi possível ler"
		return p
	}
	f, err := envfile.ParseEnc(data)
	if err != nil {
		p.Problem = "formato inválido"
		return p
	}
	for _, l := range f.Vars() {
		p.Vars = append(p.Vars, l.Key)
	}
	p.Tag = f.Tag()
	p.PlainValues = f.PlainKeys()
	p.Recips = len(f.Recipients)
	for _, r := range f.Recipients {
		if opt.DeviceRecipient != "" && r == opt.DeviceRecipient {
			p.Device = true
		}
		if opt.RecoveryRecipient != "" && r == opt.RecoveryRecipient {
			p.Recovery = true
		}
	}
	if _, err := os.Stat(strings.TrimSuffix(path, ".enc")); err == nil {
		p.PlainEnv = true
	}
	// Remote, Uncommitted and Ignored come from gitState, for all the files
	// of a repository at once.
	return p
}

// needsGit reports whether the index shows the git states of p: a file read
// in a git repository, not one of the vault shown under its project (inVault
// leaves those states empty).
func needsGit(p Project) bool {
	return !p.NotGit && !p.Missing && p.Problem == "" && p.Entry == ""
}

// gitState fills Remote, Uncommitted and Ignored: per repository, one
// question for all its files (with Live, one "git status" and one "git
// check-ignore"), and the remote kept between pages (the home asks on every
// page; achado de lentidão no Windows).
func gitState(list []Project, src gitinfo.Source) {
	byRoot := map[string][]int{}
	var roots []string
	for i, p := range list {
		if !needsGit(p) {
			continue
		}
		if _, ok := byRoot[p.Root]; !ok {
			roots = append(roots, p.Root)
		}
		byRoot[p.Root] = append(byRoot[p.Root], i)
	}
	for _, root := range roots {
		idx := byRoot[root]
		var rels []string
		seen := map[string]bool{}
		for _, i := range idx {
			if !seen[list[i].Rel] {
				seen[list[i].Rel] = true
				rels = append(rels, list[i].Rel)
			}
		}
		remote := src.Origin(root)
		st := src.FilesState(root, rels)
		for _, i := range idx {
			p := &list[i]
			p.Remote = remote
			key := gitinfo.Key(p.Rel)
			p.Uncommitted, p.Ignored = st.Uncommitted[key], st.Ignored[key]
		}
	}
}

// inVault shows a vault file as its project: the name of the project (and its
// subfolder) instead of "cofre", and the project folder when it is known here.
// A project with two folders here (two clones) shows the file under each one;
// one with none keeps the vault folder as Root and an empty Dir.
func inVault(p Project, opt Options) []Project {
	if opt.VaultDir == "" || !samePath(opt.real, p.Root, opt.VaultDir) {
		return []Project{p}
	}
	rel := filepath.ToSlash(p.Rel)
	dir := path.Dir(rel)
	if dir == "." {
		return []Project{p}
	}
	best := ""
	var folders []string
	for e, f := range opt.VaultEntries {
		if (dir == e || strings.HasPrefix(dir, e+"/")) && len(e) > len(best) {
			best, folders = e, f
		}
	}
	p.Entry = dir
	p.Remote, p.Uncommitted, p.Ignored = "", false, false
	// The plain .env that matters is the one in the project folder of this
	// computer, not one next to the copy in the vault (doc 06 §31.7).
	p.PlainEnv = false
	p.Rel = path.Base(rel)
	p.Dir = ""
	if best == "" {
		p.Name = path.Base(dir)
		p.Root = filepath.Join(opt.VaultDir, filepath.FromSlash(dir))
		return []Project{p}
	}
	sub := strings.TrimPrefix(strings.TrimPrefix(dir, best), "/")
	p.Name = path.Base(best)
	if sub != "" {
		p.Name += "/" + sub
	}
	var out []Project
	seen := map[string]bool{}
	for _, folder := range folders {
		if folder == "" || seen[folder] {
			continue
		}
		seen[folder] = true
		q := p
		q.Root = filepath.Join(folder, filepath.FromSlash(sub))
		q.Dir = q.Root
		q.PlainEnv = plainFile(filepath.Join(q.Root, strings.TrimSuffix(q.Rel, ".enc")))
		q.Name = filepath.Base(folder)
		if sub != "" {
			q.Name += "/" + sub
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		p.Root = filepath.Join(opt.VaultDir, filepath.FromSlash(dir))
		return []Project{p}
	}
	return out
}

// plainFile says whether p is a regular file, not a link: only its name is
// looked at, never its content (doc 06 §31.7).
func plainFile(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.Mode().IsRegular()
}

func samePath(real func(string) string, a, b string) bool {
	a, b = real(a), real(b)
	return filepath.Clean(a) == filepath.Clean(b) || strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) && filepath.Separator == '\\'
}

// HasHeader reads only the start of path to see whether it is a file protected
// by EnvGuard (doc 06 §15.5).
func HasHeader(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	return envfile.IsEnc(head[:n])
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, MaxFileSize))
}
