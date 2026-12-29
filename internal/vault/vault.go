// Package vault keeps the user's .env.enc files in a local git repository, the
// vault (doc 05). Each file lives at <vault>/<entry>/<path in the project>,
// where the entry is the project's normalized git remote (host/owner/repo) or
// local/<name> for projects without one.
//
// The vault only ever holds ciphertext and variable names. Commits name the
// operation and the path, never variables or values. The remote URL comes from
// the device file and is always passed explicitly to git, so a remote changed in
// .git/config does not redirect pushes or pulls (doc 05 §5, R23).
package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/winmode"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// Branch is the only branch the vault uses.
const Branch = "main"

// remoteRef records the last state known to be on the remote (after a fetch
// or a successful push). Pending and behind counts come from it.
const remoteRef = "refs/envguard/remote"

// GitTimeout bounds every network operation (push, fetch, clone, ls-remote).
var GitTimeout = 20 * time.Second

// TransferTimeout bounds what carries the files (push, fetch, clone): a secure
// file has up to 10 MB (doc 06 §62). A remote out of reach is found before, by
// ls-remote, within GitTimeout.
var TransferTimeout = 3 * time.Minute

// ErrNoGit means the git executable is not installed.
var ErrNoGit = errors.New("o cofre precisa do git instalado (https://git-scm.com); sem ele, use --no-cofre")

// ErrNoRemote means the vault has no remote configured on this device.
var ErrNoRemote = errors.New("o cofre não tem remote; conecte um no EnvGuard: Cofre")

// DefaultDir is the vault location for this OS; ENVGUARD_VAULT overrides it.
func DefaultDir() (string, error) {
	if p := os.Getenv("ENVGUARD_VAULT"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, instance.Folder("envguard"), "cofre"), nil
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", instance.Folder("envguard"), "cofre"), nil
	default:
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(data, instance.Folder("envguard"), "cofre"), nil
	}
}

// ---------------------------------------------------------------- entries

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9._~-]`)

// cleanComponent makes one path element safe for the vault; "" if unusable.
func cleanComponent(s string) string {
	s = unsafeChars.ReplaceAllString(strings.TrimSpace(s), "_")
	if s == "" || s == "." || s == ".." || strings.Trim(s, ".") == "" {
		return ""
	}
	return s
}

// NormalizeRemote turns a git remote URL into host/owner/repo: no scheme, user,
// port or ".git"; host in lower case. SSH and HTTPS forms of the same repository
// give the same entry. Returns "" for local paths and unparsable URLs.
func NormalizeRemote(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var host, path string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" {
			return ""
		}
		host, path = u.Hostname(), u.Path
	} else {
		// scp-like: [user@]host:path. A drive letter (C:\...) or a path is local.
		i := strings.Index(raw, ":")
		if i <= 1 || strings.ContainsAny(raw[:i], `/\`) {
			return ""
		}
		host, path = raw[:i], raw[i+1:]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
	}
	host = cleanComponent(strings.ToLower(host))
	if host == "" {
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := []string{host}
	for _, p := range strings.Split(path, "/") {
		if p == "" {
			continue
		}
		c := cleanComponent(p)
		if c == "" {
			return ""
		}
		parts = append(parts, c)
	}
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts, "/")
}

// LocalEntry is the entry of a project without a remote.
func LocalEntry(name string) string {
	c := cleanComponent(name)
	if c == "" {
		return ""
	}
	return "local/" + c
}

// RemoteEntry is the entry of the git project at root, from its "origin".
func RemoteEntry(root string) string {
	out, err := git(context.Background(), root, nil, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return NormalizeRemote(out)
}

// ValidEntry reports whether entry is a well-formed vault entry.
func ValidEntry(entry string) bool {
	parts := strings.Split(entry, "/")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || cleanComponent(p) != p {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- links

// Links maps a vault entry without remote to a folder on this machine (doc 05
// §7, C7). It holds no secret.
type Links map[string]string

// LinksPath is the links file next to the audit log.
func LinksPath(auditPath string) string {
	return filepath.Join(filepath.Dir(auditPath), "ligacoes.json")
}

// LoadLinks reads the links file; a missing file is an empty map.
func LoadLinks(path string) (Links, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Links{}, nil
	}
	if err != nil {
		return nil, err
	}
	l := Links{}
	if err := jsonUnmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("%s inválido: %w", path, err)
	}
	for e, d := range l {
		if !ValidEntry(e) || !filepath.IsAbs(d) {
			delete(l, e)
		}
	}
	return l, nil
}

// Save writes the links file atomically.
func (l Links) Save(path string) error {
	data, err := jsonMarshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// EntryFor finds the linked folder that contains dir; returns the entry and the
// folder, or "" when dir is not inside a linked folder.
func (l Links) EntryFor(dir string) (entry, folder string) {
	dir = canon(dir)
	best := ""
	for e, f := range l {
		cf := canon(f)
		if dir == cf || strings.HasPrefix(dir, cf+string(filepath.Separator)) {
			if len(cf) > len(best) {
				best, entry, folder = cf, e, f
			}
		}
	}
	return entry, folder
}

// canon is the absolute, link-resolved, lowercased-on-Windows form of p, for
// comparing paths.
func canon(p string) string {
	p = realPath(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// realPath is the absolute, link-resolved form of p, keeping its case.
func realPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	// A file just removed (a commit of a deletion) or not yet created no
	// longer resolves: resolve its nearest existing folder and keep the rest,
	// or /var vs /private/var (macOS) and short names (Windows) put it
	// outside the vault.
	rest := ""
	for d := p; ; d = filepath.Dir(d) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(d) == d {
			return p
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
}

// ---------------------------------------------------------------- repository

// Repo is the vault repository. Remote is the URL from the device file.
type Repo struct {
	Dir    string
	Remote string
}

// Path is where a project file lives in the vault.
func (r *Repo) Path(entry, rel string) string {
	return filepath.Join(r.Dir, filepath.FromSlash(entry), rel)
}

// Contains reports whether path is inside the vault, and its path relative to
// the vault with forward slashes.
func (r *Repo) Contains(path string) (string, bool) {
	if r.Dir == "" {
		return "", false
	}
	// filepath.Rel ignores case on Windows and keeps the case of p, which
	// goes into commit messages and the request.
	root, p := realPath(r.Dir), realPath(path)
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// Exists reports whether the vault repository was created.
func (r *Repo) Exists() bool {
	info, err := os.Stat(filepath.Join(r.Dir, ".git"))
	return err == nil && info.IsDir()
}

// Ensure creates the vault (folder 0700 and git repository) if needed.
func (r *Repo) Ensure() error {
	if _, err := exec.LookPath("git"); err != nil {
		return ErrNoGit
	}
	if r.Exists() {
		return nil
	}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return err
	}
	if _, err := git(context.Background(), r.Dir, nil, "init", "-q"); err != nil {
		return fmt.Errorf("git init do cofre: %w", err)
	}
	if _, err := git(context.Background(), r.Dir, nil, "symbolic-ref", "HEAD", "refs/heads/"+Branch); err != nil {
		return err
	}
	readme := "Cofre do EnvGuard: arquivos .env.enc com valores cifrados (age).\n" +
		"Não edite à mão: use envguard edit. Cada alteração é um commit do EnvGuard.\n"
	if err := os.WriteFile(filepath.Join(r.Dir, "LEIA-ME.txt"), []byte(readme), 0o600); err != nil {
		return err
	}
	return r.Commit("criar cofre", []string{"LEIA-ME.txt"})
}

// commitConfig keeps commits independent of the user's git configuration
// (identity, signing, hooks).
var commitConfig = []string{
	"-c", "user.name=EnvGuard", "-c", "user.email=envguard@localhost",
	"-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull,
}

// Commit records exactly files (paths relative to the vault or absolute)
// with msg. Other changes in the vault, such as a file edited outside EnvGuard,
// are left out (doc 05 §5).
func (r *Repo) Commit(msg string, files []string) error {
	if len(files) == 0 {
		return nil
	}
	rels := make([]string, 0, len(files))
	for _, f := range files {
		if filepath.IsAbs(f) {
			rel, ok := r.Contains(f)
			if !ok {
				return fmt.Errorf("%s está fora do cofre", f)
			}
			f = rel
		}
		rels = append(rels, filepath.FromSlash(f))
	}
	ctx := context.Background()
	// A file made and gone before its first commit has nothing to commit, and
	// git would refuse the others with it (doc 06 §67).
	rels = slices.DeleteFunc(rels, func(rel string) bool {
		if _, err := os.Lstat(filepath.Join(r.Dir, rel)); !errors.Is(err, os.ErrNotExist) {
			return false
		}
		out, err := git(ctx, r.Dir, nil, "ls-files", "--", rel)
		return err == nil && out == ""
	})
	if len(rels) == 0 {
		return nil
	}
	if _, err := git(ctx, r.Dir, nil, append([]string{"add", "-A", "--"}, rels...)...); err != nil {
		return fmt.Errorf("git add no cofre: %w", err)
	}
	// Nothing to commit for these paths: done.
	if _, err := git(ctx, r.Dir, nil, append([]string{"diff", "--cached", "--quiet", "--"}, rels...)...); err == nil {
		return nil
	}
	args := append(append([]string(nil), commitConfig...), "commit", "-q", "-m", msg, "--")
	if _, err := git(ctx, r.Dir, nil, append(args, rels...)...); err != nil {
		return fmt.Errorf("git commit no cofre: %w", err)
	}
	return nil
}

// Push sends HEAD to the remote URL. It never uses the remotes in .git/config.
func (r *Repo) Push(ctx context.Context) error {
	if r.Remote == "" {
		return ErrNoRemote
	}
	if !r.hasHead() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, TransferTimeout)
	defer cancel()
	if _, err := git(ctx, r.Dir, netEnv(), "push", "-q", "--", r.Remote, "HEAD:refs/heads/"+Branch); err != nil {
		return fmt.Errorf("push do cofre: %w", err)
	}
	_, _ = git(ctx, r.Dir, nil, "update-ref", remoteRef, "HEAD")
	return nil
}

// PushQuiet pushes if a remote is set; failures only leave changes pending.
func (r *Repo) PushQuiet() error {
	if r.Remote == "" {
		return nil
	}
	ctx := context.Background()
	err := r.Push(ctx)
	if err == nil {
		return nil
	}
	// Refused because another computer pushed first (its name in the setup,
	// say): join the changes, as Sincronizar does, and push again. A conflict
	// changes nothing and leaves the push pending.
	if res, serr := r.Sync(ctx); serr == nil && res.PushErr == nil && (res.Pushed || res.UpToDate) {
		return nil
	}
	return err
}

func (r *Repo) hasHead() bool {
	_, err := git(context.Background(), r.Dir, nil, "rev-parse", "-q", "--verify", "HEAD")
	return err == nil
}

func (r *Repo) rev(ref string) string {
	out, err := git(context.Background(), r.Dir, nil, "rev-parse", "-q", "--verify", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return out
}

// Head is the commit of HEAD, or "" when the vault has none.
func (r *Repo) Head() string { return r.rev("HEAD") }

// RemoteHas reports whether commit is in what the last fetch brought from the
// remote (doc 06 §34.2: the remote already took a change whose answer was
// lost).
func (r *Repo) RemoteHas(commit string) bool {
	if commit == "" || r.rev(remoteRef) == "" {
		return false
	}
	_, err := git(context.Background(), r.Dir, nil, "merge-base", "--is-ancestor", commit, remoteRef)
	return err == nil
}

// Commit is one commit of HEAD's line; Merge: it has more than one parent
// (the join of a sync).
type Commit struct {
	SHA   string
	Merge bool
}

// LineSince lists the commits of HEAD's first-parent line after base, the
// newest first: what was committed here since base, with the joins of the
// syncs (not the remote's commits they brought).
func (r *Repo) LineSince(base string) ([]Commit, error) {
	out, err := git(context.Background(), r.Dir, nil, "rev-list", "--first-parent", "--parents", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	var list []Commit
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		list = append(list, Commit{SHA: f[0], Merge: len(f) > 2})
	}
	return list, nil
}

// ResetTo moves HEAD and the files it changed back to commit, keeping the
// changes not committed of other files (git reset --keep): a change undone,
// never a page's write still waiting for its commit.
func (r *Repo) ResetTo(commit string) error {
	if _, err := git(context.Background(), r.Dir, nil, "reset", "-q", "--keep", commit); err != nil {
		return fmt.Errorf("desfazer no cofre: %w", err)
	}
	return nil
}

// Status describes the vault, without values or variable names.
type Status struct {
	Dir        string
	Exists     bool
	Remote     string
	LastCommit string
	LastTime   time.Time
	Pending    int      // commits not yet on the remote
	Behind     int      // commits on the remote (last fetch) not yet here
	Dirty      []string // vault files changed outside EnvGuard
	Files      []string // vault files (relative, forward slashes)
}

// Status reads the vault state. It does not touch the network.
func (r *Repo) Status() Status {
	st := Status{Dir: r.Dir, Remote: r.Remote, Exists: r.Exists()}
	if !st.Exists {
		return st
	}
	ctx := context.Background()
	if out, err := git(ctx, r.Dir, nil, "log", "-1", "--format=%ct%x00%s"); err == nil && out != "" {
		if ts, msg, ok := strings.Cut(out, "\x00"); ok {
			if n, err := strconv.ParseInt(ts, 10, 64); err == nil {
				st.LastTime = time.Unix(n, 0)
			}
			st.LastCommit = msg
		}
	}
	if r.hasHead() {
		known := r.rev(remoteRef)
		if known == "" {
			if r.Remote != "" {
				st.Pending = r.count("HEAD")
			}
		} else {
			st.Pending = r.count(known + "..HEAD")
			st.Behind = r.count("HEAD.." + known)
		}
	}
	if out, err := gitRaw(ctx, r.Dir, nil, "status", "--porcelain", "-z", "-uall"); err == nil {
		// -z: "XY path" entries separated by NUL, paths unquoted; a rename adds
		// its source as the next entry.
		entries := strings.Split(out, "\x00")
		for i := 0; i < len(entries); i++ {
			e := entries[i]
			if len(e) < 4 {
				continue
			}
			st.Dirty = append(st.Dirty, e[3:])
			if e[0] == 'R' || e[0] == 'C' {
				i++
			}
		}
	}
	st.Files = r.Files()
	return st
}

func (r *Repo) count(rng string) int {
	out, err := git(context.Background(), r.Dir, nil, "rev-list", "--count", rng)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(out)
	return n
}

// hasHeader reads only the start of path: any *.enc that starts with the
// EnvGuard header is a protected file (doc 06 §15.5).
func hasHeader(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	return envfile.IsEnc(head[:n])
}

// Files lists the protected files in the vault, relative, with forward slashes.
func (r *Repo) Files() []string {
	var out []string
	_ = filepath.WalkDir(r.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && (IsEncName(d.Name()) || (strings.HasSuffix(d.Name(), ".enc") && hasHeader(p))) {
			if rel, err := filepath.Rel(r.Dir, p); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// IsEncName reports whether name is .env.enc or .env.<something>.enc.
func IsEncName(name string) bool {
	return name == ".env.enc" || (strings.HasPrefix(name, ".env.") && strings.HasSuffix(name, ".enc") && len(name) > len(".env.enc"))
}

// ---------------------------------------------------------------- remote

// LsRemote tests a remote URL. empty reports a repository without the branch.
func LsRemote(ctx context.Context, remote string) (empty bool, err error) {
	if _, err := exec.LookPath("git"); err != nil {
		return false, ErrNoGit
	}
	ctx, cancel := context.WithTimeout(ctx, GitTimeout)
	defer cancel()
	out, err := git(ctx, "", netEnv(), "ls-remote", "--", remote, "refs/heads/"+Branch)
	if err != nil {
		return false, fmt.Errorf("não foi possível acessar %s: %w", redact(remote), err)
	}
	return strings.TrimSpace(out) == "", nil
}

// RemoteState is what a remote holds, for the vault's first address (doc 06
// §30.4).
type RemoteState int

const (
	RemoteEmpty   RemoteState = iota // no ref at all
	RemoteVault                      // a main whose tree is a vault's
	RemoteContent                    // anything else: a project, other branches
)

// RemoteKind tells whether remote is empty (no ref at all), holds a vault, or
// something else. Only an empty one may receive a new vault: a repository
// with only other branches is refused too. To tell a vault, it fetches the
// last commit of main (depth 1) into a temporary bare repository, removed
// after; what comes is the vault's ciphertext, never a value in plain text.
func RemoteKind(ctx context.Context, remote string) (RemoteState, error) {
	return RemoteKindFor(ctx, remote, "")
}

// RemoteKindFor is RemoteKind for a vault that already exists in local (doc
// 06 §32.4): a main whose last commit is already in the local vault is this
// vault's, without fetching anything. Otherwise the main is fetched with depth
// 1 into a temporary bare repository, never into the vault (a shallow fetch
// would cut the vault's history), and only its tree is looked at: the
// history of a project's repository is never downloaded.
func RemoteKindFor(ctx context.Context, remote, local string) (RemoteState, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return 0, ErrNoGit
	}
	ctx, cancel := context.WithTimeout(ctx, 2*GitTimeout)
	defer cancel()
	out, err := git(ctx, "", netEnv(), "ls-remote", "--", remote)
	if err != nil {
		return 0, fmt.Errorf("não foi possível acessar %s: %w", redact(remote), err)
	}
	if strings.TrimSpace(out) == "" {
		return RemoteEmpty, nil
	}
	hasMain, head := false, ""
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == "refs/heads/"+Branch {
			hasMain, head = true, f[0]
		}
	}
	if !hasMain {
		return RemoteContent, nil
	}
	if local != "" && validSHA(head) {
		if _, err := git(ctx, local, nil, "cat-file", "-e", head+"^{commit}"); err == nil {
			return RemoteVault, nil
		}
	}
	tmp, err := os.MkdirTemp("", "envguard-repo-")
	if err != nil {
		return RemoteContent, nil
	}
	defer os.RemoveAll(tmp)
	if _, err := git(ctx, tmp, nil, "init", "-q", "--bare"); err != nil {
		return RemoteContent, nil
	}
	if _, err := git(ctx, tmp, netEnv(), "fetch", "-q", "--depth", "1", "--", remote, "refs/heads/"+Branch+":refs/heads/conferir"); err != nil {
		return 0, fmt.Errorf("não foi possível acessar %s: %w", redact(remote), err)
	}
	names, err := git(ctx, tmp, nil, "ls-tree", "-r", "--name-only", "refs/heads/conferir")
	if err != nil {
		return RemoteContent, nil
	}
	if isVaultTree(strings.Split(names, "\n")) {
		return RemoteVault, nil
	}
	return RemoteContent, nil
}

// validSHA accepts a commit name as ls-remote gives it.
func validSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// isVaultTree: the files of a vault's tree: at the root only the vault's own
// files (LEIA-ME.txt, projetos.json, computadores.json, .gitattributes), at
// least one of them, and only .enc files in the folders.
func isVaultTree(names []string) bool {
	marker := false
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if !strings.Contains(n, "/") {
			switch n {
			case "LEIA-ME.txt", "projetos.json", "computadores.json", "ligacoes.json", SSHFile:
				marker = true
			case ".gitattributes":
			default:
				return false
			}
			continue
		}
		if !strings.HasSuffix(n, ".enc") {
			return false
		}
	}
	return marker
}

// Clone creates the vault from a remote (new machine, doc 05 §7). The vault
// folder must not exist or be empty.
func Clone(ctx context.Context, remote, dir string) error {
	if _, err := exec.LookPath("git"); err != nil {
		return ErrNoGit
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("o cofre %s já existe e não está vazio", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	empty, err := LsRemote(ctx, remote)
	if err != nil {
		return err
	}
	args := []string{"clone", "-q", "--origin", "envguard"}
	if !empty {
		// The remote's HEAD may point elsewhere (a bare repo defaults to master).
		args = append(args, "--branch", Branch)
	}
	cctx, cancel := context.WithTimeout(ctx, TransferTimeout)
	defer cancel()
	if _, err := git(cctx, "", netEnv(), append(args, "--", remote, dir)...); err != nil {
		return fmt.Errorf("clone do cofre: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	r := &Repo{Dir: dir}
	if !r.hasHead() {
		_, _ = git(ctx, dir, nil, "symbolic-ref", "HEAD", "refs/heads/"+Branch)
		return nil
	}
	_, _ = git(ctx, dir, nil, "update-ref", remoteRef, "HEAD")
	return nil
}

// ---------------------------------------------------------------- sync

// Conflict is one file whose variables changed on both sides.
type Conflict struct {
	File string   // relative to the vault
	Vars []string // conflicting variable names; empty when the whole file conflicts
	Why  string
}

// ConflictError stops a sync without changing anything (doc 05 §5, C10).
type ConflictError struct{ Conflicts []Conflict }

func (e *ConflictError) Error() string {
	var parts []string
	for _, c := range e.Conflicts {
		s := c.File
		if len(c.Vars) > 0 {
			s += " (" + strings.Join(c.Vars, ", ") + ")"
		} else if c.Why != "" {
			s += " (" + c.Why + ")"
		}
		parts = append(parts, s)
	}
	return "a mesma variável mudou aqui e no remote; nada foi alterado: " + strings.Join(parts, "; ")
}

// SyncResult tells what a sync did.
type SyncResult struct {
	Pulled   bool // remote changes came in
	Merged   bool // both sides changed; merged by variable
	Pushed   bool
	PushErr  error
	UpToDate bool
	// RegistryDropped: projetos.json changed here and in the remote; the
	// remote's version was kept and the local change discarded (doc 06 §24.2,
	// decision 45). The person makes the change again.
	RegistryDropped bool
}

// Sync fetches from the remote, joins changes and pushes. Changes to different
// variables are merged; the same variable changed on both sides aborts with a
// ConflictError and nothing is changed.
func (r *Repo) Sync(ctx context.Context) (SyncResult, error) {
	return r.SyncPrefer(ctx, "")
}

// SyncPrefer is Sync where variables changed on both sides take the preferred
// side (PreferOurs or PreferTheirs): the user's explicit choice after a
// conflict (doc 05 §5, C10). It is Fetch, Join and Push in a row.
func (r *Repo) SyncPrefer(ctx context.Context, prefer string) (SyncResult, error) {
	f, err := r.Fetch(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	res, push, err := r.Join(ctx, f, prefer)
	if err != nil || !push {
		return res, err
	}
	res.PushErr = r.Push(ctx)
	res.Pushed = res.PushErr == nil
	if f.Empty {
		return res, res.PushErr
	}
	return res, nil
}

// Fetched is what Fetch brought from the remote.
type Fetched struct {
	Empty bool // the remote has no vault yet
}

// Fetch is the network part of a sync before joining: it tests the remote and
// brings its branch to a local reference. The working tree and HEAD are not
// touched, so it may run while the vault's files are being written (doc 06
// §25.8, revisão de 20/12/2026).
func (r *Repo) Fetch(ctx context.Context) (Fetched, error) {
	if r.Remote == "" {
		return Fetched{}, ErrNoRemote
	}
	if !r.Exists() {
		return Fetched{}, fmt.Errorf("o cofre não existe em %s", r.Dir)
	}
	empty, err := LsRemote(ctx, r.Remote)
	if err != nil {
		return Fetched{}, err
	}
	if empty {
		return Fetched{Empty: true}, nil
	}
	fctx, cancel := context.WithTimeout(ctx, TransferTimeout)
	defer cancel()
	if _, err := git(fctx, r.Dir, netEnv(), "fetch", "-q", "--no-tags", "--", r.Remote, "+refs/heads/"+Branch+":"+remoteRef); err != nil {
		return Fetched{}, fmt.Errorf("fetch do cofre: %w", err)
	}
	return Fetched{}, nil
}

// Join is the local part of a sync: it joins what Fetch brought into HEAD and
// the working tree, without the network. push reports whether HEAD has
// commits that the remote does not.
func (r *Repo) Join(ctx context.Context, f Fetched, prefer string) (res SyncResult, push bool, err error) {
	if f.Empty {
		if !r.hasHead() {
			res.UpToDate = true
			return res, false, nil
		}
		return res, true, nil
	}
	theirs := r.rev(remoteRef)
	if !r.hasHead() {
		if _, err := git(ctx, r.Dir, nil, "checkout", "-q", "-B", Branch, remoteRef); err != nil {
			return res, false, fmt.Errorf("não foi possível trazer o cofre do remote: %w", err)
		}
		res.Pulled = true
		return res, false, nil
	}
	ours := r.rev("HEAD")
	base, err := git(ctx, r.Dir, nil, "merge-base", ours, theirs)
	if err != nil || base == "" {
		// A vault created here with nothing in it yet (envguard updated on a
		// configured device) takes the remote's history instead.
		if r.Files() == nil {
			if st := r.Status(); len(st.Dirty) == 0 {
				if _, err := git(ctx, r.Dir, nil, "reset", "-q", "--hard", remoteRef); err != nil {
					return res, false, fmt.Errorf("não foi possível trazer o cofre do remote: %w", err)
				}
				res.Pulled = true
				return res, false, nil
			}
		}
		return res, false, errors.New("o cofre local e o remote não têm histórico em comum; confira se o endereço é o do seu cofre")
	}
	switch {
	case ours == theirs:
		res.UpToDate = true
		return res, false, nil
	case base == theirs:
		// Only local commits: push.
	case base == ours:
		if err := r.checkClean(ctx, base, theirs); err != nil {
			return res, false, err
		}
		if _, err := git(ctx, r.Dir, nil, "merge", "-q", "--ff-only", remoteRef); err != nil {
			return res, false, fmt.Errorf("não foi possível avançar o cofre: %w", err)
		}
		res.Pulled = true
		return res, false, nil
	default:
		dropped, err := r.mergeByVariable(ctx, base, ours, theirs, prefer)
		if err != nil {
			return res, false, err
		}
		res.RegistryDropped = dropped
		res.Pulled, res.Merged = true, true
	}
	return res, true, nil
}

// checkClean refuses to overwrite a vault file changed outside EnvGuard.
func (r *Repo) checkClean(ctx context.Context, from, to string) error {
	changed, err := r.changedFiles(ctx, from, to)
	if err != nil {
		return err
	}
	dirty := map[string]bool{}
	for _, d := range r.Status().Dirty {
		dirty[d] = true
	}
	var hit []string
	for _, f := range changed {
		if dirty[f] {
			hit = append(hit, f)
		}
	}
	if len(hit) > 0 {
		return fmt.Errorf("arquivo do cofre alterado fora do EnvGuard (%s); desfaça a alteração antes de sincronizar", strings.Join(hit, ", "))
	}
	return nil
}

func (r *Repo) changedFiles(ctx context.Context, from, to string) ([]string, error) {
	out, err := git(ctx, r.Dir, nil, "diff", "--name-only", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}

// blob returns the file at rev, or nil if it does not exist there.
func (r *Repo) blob(ctx context.Context, rev, path string) []byte {
	cmd := exec.CommandContext(ctx, "git", "-C", r.Dir, "show", rev+":"+path)
	winmode.HideConsole(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil
	}
	return out.Bytes()
}

// RegistryFile is the project registry (doc 06 §24), kept here to merge it.
const RegistryFile = "projetos.json"

// SSHFile lists the SSH keys and servers (doc 06 §41), merged by item: each
// one carries its own signatures.
const SSHFile = "ssh.json"

// mergeSSH merges ssh.json item by item, as mergeNames does: what only the
// remote changed comes in; what this computer changed stays. A key or a
// server is never made of parts of two versions, which nobody signed.
func mergeSSH(base, ours, theirs []byte) []byte {
	parse := func(b []byte) map[string]json.RawMessage {
		m := map[string]json.RawMessage{}
		_ = json.Unmarshal(b, &m)
		return m
	}
	b, o, t := parse(base), parse(ours), parse(theirs)
	if len(o) == 0 {
		return theirs
	}
	if len(t) == 0 {
		return ours
	}
	for _, part := range []string{"chaves", "servidores"} {
		bi, oi, ti := parse(b[part]), parse(o[part]), parse(t[part])
		ids := map[string]bool{}
		for id := range bi {
			ids[id] = true
		}
		for id := range ti {
			ids[id] = true
		}
		same := func(x, y json.RawMessage) bool {
			var a, b bytes.Buffer
			return json.Compact(&a, x) == nil && json.Compact(&b, y) == nil && bytes.Equal(a.Bytes(), b.Bytes())
		}
		for id := range ids {
			bv, inB := bi[id]
			tv, inT := ti[id]
			ov, inO := oi[id]
			if inB == inT && (!inB || same(bv, tv)) || inB != inO || inB && !same(bv, ov) {
				continue // the remote did not change it, or this computer did
			}
			if inT {
				oi[id] = tv
			} else {
				delete(oi, id)
			}
		}
		o[part], _ = json.Marshal(oi)
	}
	// The newer format of the two: its items may be here now.
	var ov, tv int
	_, _ = json.Unmarshal(o["versao"], &ov), json.Unmarshal(t["versao"], &tv)
	if tv > ov {
		o["versao"] = t["versao"]
	}
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return ours
	}
	return append(data, '\n')
}

func (r *Repo) mergeByVariable(ctx context.Context, base, ours, theirs, prefer string) (registryDropped bool, err error) {
	oursChanged, err := r.changedFiles(ctx, base, ours)
	if err != nil {
		return false, err
	}
	theirsChanged, err := r.changedFiles(ctx, base, theirs)
	if err != nil {
		return false, err
	}
	if err := r.checkClean(ctx, base, theirs); err != nil {
		return false, err
	}
	inOurs := map[string]bool{}
	for _, f := range oursChanged {
		inOurs[f] = true
	}
	type write struct {
		path string
		data []byte // nil deletes
	}
	var writes []write
	var conflicts []Conflict
	for _, f := range theirsChanged {
		t := r.blob(ctx, theirs, f)
		if !inOurs[f] {
			writes = append(writes, write{f, t})
			continue
		}
		o := r.blob(ctx, ours, f)
		if bytes.Equal(o, t) {
			continue
		}
		b := r.blob(ctx, base, f)
		if f == RegistryFile {
			writes = append(writes, write{f, t})
			registryDropped = true
			continue
		}
		if f == NamesFile {
			writes = append(writes, write{f, mergeNames(b, o, t)})
			continue
		}
		if f == SSHFile {
			writes = append(writes, write{f, mergeSSH(b, o, t)})
			continue
		}
		merged, c := MergeEncPrefer(b, o, t, prefer)
		if c != nil {
			c.File = f
			conflicts = append(conflicts, *c)
			continue
		}
		writes = append(writes, write{f, merged})
	}
	if len(conflicts) > 0 {
		return false, &ConflictError{Conflicts: conflicts}
	}
	// Record the merge: a merge commit with both parents whose tree is ours plus
	// the remote's changes. Nothing is written before every file merged cleanly.
	if _, err := git(ctx, r.Dir, nil, append(append([]string(nil), commitConfig...), "merge", "-q", "--no-ff", "--no-commit", "-s", "ours", remoteRef)...); err != nil {
		return false, fmt.Errorf("merge do cofre: %w", err)
	}
	var paths []string
	for _, w := range writes {
		full := filepath.Join(r.Dir, filepath.FromSlash(w.path))
		if w.data == nil {
			_ = os.Remove(full)
		} else {
			if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
				_, _ = git(ctx, r.Dir, nil, "merge", "--abort")
				return false, err
			}
			if err := os.WriteFile(full, w.data, 0o644); err != nil {
				_, _ = git(ctx, r.Dir, nil, "merge", "--abort")
				return false, err
			}
		}
		paths = append(paths, filepath.FromSlash(w.path))
	}
	if len(paths) > 0 {
		if _, err := git(ctx, r.Dir, nil, append([]string{"add", "-A", "--"}, paths...)...); err != nil {
			_, _ = git(ctx, r.Dir, nil, "merge", "--abort")
			return false, err
		}
	}
	if _, err := git(ctx, r.Dir, nil, append(append([]string(nil), commitConfig...), "commit", "-q", "-m", "sincronizar")...); err != nil {
		_, _ = git(ctx, r.Dir, nil, "merge", "--abort")
		return false, fmt.Errorf("commit da sincronização: %w", err)
	}
	return registryDropped, nil
}

// GitAddress is the address git really uses for the vault's repository, after
// the person's url.*.insteadOf, and whether git runs an ssh command of its
// own (core.sshCommand, GIT_SSH_COMMAND, GIT_SSH).
func (r *Repo) GitAddress(ctx context.Context) (address string, ownSSH bool) {
	address = r.Remote
	if out, err := git(ctx, r.Dir, nil, "ls-remote", "--get-url", r.Remote); err == nil && out != "" {
		address = out
	}
	out, err := git(ctx, r.Dir, nil, "config", "--get", "core.sshCommand")
	return address, err == nil && out != "" || os.Getenv("GIT_SSH_COMMAND") != "" || os.Getenv("GIT_SSH") != ""
}

// ---------------------------------------------------------------- git

func netEnv() []string {
	// Never wait for a password prompt: credentials come from the user's git
	// setup (SSH key, credential helper) or the operation fails.
	return []string{"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS="}
}

func git(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	out, err := gitRaw(ctx, dir, env, args...)
	return strings.TrimSpace(out), err
}

// gitRaw runs git and returns its output untouched.
func gitRaw(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	winmode.HideConsole(cmd)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", ErrNoGit
		}
		msg := gitErrorLine(errb.String())
		if msg == "" {
			return "", err
		}
		return "", errors.New(redact(msg))
	}
	return out.String(), nil
}

// NamesFile holds the names of the computers with access and the recovery key
// (public keys only). Both computers change it (the new one in its setup, the
// other when it gives access), so a sync joins it key by key.
const NamesFile = "computadores.json"

// mergeNames joins two versions of NamesFile: what each side changed since the
// base is kept; when both changed the same key, this computer's wins (names are
// not secret and either side can rename later). Of two access notes (doc 06
// §58), the newest stays: a removal is not lost to an older grant.
func mergeNames(base, ours, theirs []byte) []byte {
	parse := func(b []byte) map[string]string {
		m := map[string]string{}
		_ = json.Unmarshal(b, &m)
		return m
	}
	b, o, t := parse(base), parse(ours), parse(theirs)
	out := map[string]string{}
	for k, v := range o {
		out[k] = v
	}
	keys := map[string]bool{}
	for k := range b {
		keys[k] = true
	}
	for k := range t {
		keys[k] = true
	}
	for k := range keys {
		bv, inB := b[k]
		tv, inT := t[k]
		ov, inO := o[k]
		theirsChanged := inB != inT || bv != tv
		oursChanged := inB != inO || bv != ov
		if !theirsChanged || oursChanged && !(inT && newerNote(k, tv, ov)) {
			continue
		}
		if inT {
			out[k] = tv
		} else {
			delete(out, k)
		}
	}
	data, _ := json.MarshalIndent(out, "", "  ")
	return append(data, '\n')
}

// newerNote reports whether a, theirs, is an access note newer than b, ours.
// Who may write one is checked where it is read (internal/cli/doors.go).
func newerNote(key, a, b string) bool {
	at := func(s string) int64 {
		var n struct {
			At int64 `json:"em"`
		}
		_ = json.Unmarshal([]byte(s), &n)
		return n.At
	}
	return strings.HasPrefix(key, "acesso:") && at(a) > at(b)
}

// gitErrorLine picks the line of git's stderr that says what failed: the first
// "fatal:", "error:" or rejected ("!") line, else the last one. Git often ends
// with advice ("and the repository exists."), which alone says nothing.
func gitErrorLine(stderr string) string {
	var last string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		last = line
		for _, p := range []string{"fatal: ", "error: ", "remote: error: "} {
			if strings.HasPrefix(line, p) {
				return strings.TrimSpace(strings.TrimPrefix(line, p))
			}
		}
		if strings.HasPrefix(line, "! ") {
			return line
		}
	}
	return last
}
