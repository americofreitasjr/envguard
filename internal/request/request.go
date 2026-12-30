// Package request builds the canonical, immutable description of an operation.
// Its hash is the OIDC nonce, binding the human approval to this exact request.
package request

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/winmode"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

type Request struct {
	ID              string    `json:"id"`
	Op              string    `json:"op"`
	Created         time.Time `json:"created"`
	Host            string    `json:"host"`
	User            string    `json:"user"`
	File            string    `json:"file"`
	FileSHA256      string    `json:"file_sha256"`
	Argv            []string  `json:"argv,omitempty"`
	Cwd             string    `json:"cwd"`
	ProjectRoot     string    `json:"project_root,omitempty"`
	GitRemote       string    `json:"git_remote,omitempty"`
	GitHead         string    `json:"git_head,omitempty"`
	GitDirty        bool      `json:"git_dirty"`
	DirtyFiles      []string  `json:"dirty_files,omitempty"`
	ChangedVars     []string  `json:"changed_vars,omitempty"`
	EncUncommitted  bool      `json:"enc_uncommitted"`
	PlainEnvPresent bool      `json:"plain_env_present"`
	Origin          []string  `json:"origin,omitempty"`
	// Files lists every file of a batch operation (e.g. recipients over many projects).
	Files []FileRef `json:"files,omitempty"`
	// Vault is the file's path inside the vault (doc 05), when it lives there.
	// Then EncUncommitted and ChangedVars compare with the vault's last commit:
	// a difference is a change made outside EnvGuard.
	Vault string `json:"vault,omitempty"`
	// Twin is set when the project and the vault both hold this file.
	Twin string `json:"twin,omitempty"`
	// Tag is the file's tag, read from the file itself when the request is
	// made (doc 06 §15.4, R28): the page shows the tag actually used.
	Tag string `json:"tag,omitempty"`
	// Default is set when the file is the default of the folder where the
	// command runs (doc 06 §22.2): the page shows the "padrão" badge.
	// ByDefault says the file was chosen as that default (run or edit without
	// a tag). DefaultWas is the file used the last time without a tag in this
	// folder, when it was another one (§22.4, R32).
	Default    bool   `json:"default,omitempty"`
	ByDefault  bool   `json:"by_default,omitempty"`
	DefaultWas string `json:"default_was,omitempty"`
	// ByName: the project came by its name (doc 06 §59), not by the folder.
	ByName bool `json:"by_name,omitempty"`
	// Project is the name of the project in the registry of the vault (doc 06
	// §24.4): the page shows project, folder and file.
	Project string `json:"project,omitempty"`
	// SystemVars are the variables of the file that replace one of the
	// system's, as PATH or NODE_OPTIONS (doc 06 §37): the command gets the
	// file's value, not the terminal's, and the page says so.
	SystemVars []string `json:"system_vars,omitempty"`
	// Inherits are the files whose variables this one also receives (doc 06
	// §54): all of them are opened by the approval. Label is the project's
	// name. InheritNew and InheritLost ("comuns · dev") are what changed
	// since the last approved use of the file in this computer (R57).
	Inherits    []FileRef `json:"inherits,omitempty"`
	InheritNew  []string  `json:"inherit_new,omitempty"`
	InheritLost []string  `json:"inherit_lost,omitempty"`
	// SSH is what an SSH request does (doc 06 §41.5).
	SSH *SSH `json:"ssh,omitempty"`
	// Access is who opens the files after the approval (doc 06 §58).
	Access *Access `json:"access,omitempty"`
}

// Access says, key by key, what the request does to who opens the files: the
// page shows all of it, and only a key that is here may receive what is
// encrypted, besides the ones approved before.
type Access struct {
	Add   []Holder `json:"add,omitempty"`
	Leave []Holder `json:"leave,omitempty"`
	Stay  []Holder `json:"stay,omitempty"`
}

// Holder is a key and the name to show with it. The name is not proof of
// anything: only the key is.
type Holder struct {
	Name string `json:"name,omitempty"`
	Key  string `json:"key"`
}

// Granted are the keys the approval lets in or keeps.
func (x *Access) Granted() []string {
	if x == nil {
		return nil
	}
	var out []string
	for _, h := range append(append([]Holder(nil), x.Add...), x.Stay...) {
		out = append(out, h.Key)
	}
	return out
}

// SSH are the details of a request that uses or changes an SSH key: all of it
// is in the hash the person approves.
type SSH struct {
	Server string `json:"server,omitempty"`
	User   string `json:"user,omitempty"`
	Addr   string `json:"addr,omitempty"`
	Port   int    `json:"port,omitempty"`
	// HostKey is the server's identity (SHA256:…); NewHostKey, the one to
	// accept in its place.
	HostKey    string `json:"host_key,omitempty"`
	NewHostKey string `json:"new_host_key,omitempty"`
	Key        string `json:"key,omitempty"`    // the key's name
	KeyFP      string `json:"key_fp,omitempty"` // SHA256:…
	OldKey     string `json:"old_key,omitempty"`
	OldKeyFP   string `json:"old_key_fp,omitempty"`
	// Command is the exact command; empty in "ssh" is an open session.
	Command string `json:"command,omitempty"`
	// From is the computer that recorded the server, when it was another one
	// and this is its first use here (R45).
	From string `json:"from,omitempty"`
	// Servers stay without a key when this one is deleted; Back go back to
	// another key they already have (doc 06 §69.5).
	Servers []string `json:"servers,omitempty"`
	Back    []string `json:"back,omitempty"`
	// Targets are the servers of one approval for several (doc 06 §69.2):
	// everything that will be done to each is here.
	Targets []SSHTarget `json:"targets,omitempty"`
	// KeyFile is the file of ~/.ssh to delete; Keep: the key goes to the
	// vault before.
	KeyFile string `json:"key_file,omitempty"`
	Keep    bool   `json:"keep,omitempty"`
	// Via are the servers the connection goes through, in order (doc 06
	// §63); each one is entered with its own key.
	Via []SSHHop `json:"via,omitempty"`
	// Ports open on 127.0.0.1 while the connection lasts; Socks is the one
	// that takes any address the server sees. Tunnel: only they open.
	Ports  []SSHPort `json:"ports,omitempty"`
	Socks  int       `json:"socks,omitempty"`
	Tunnel bool      `json:"tunnel,omitempty"`
}

// SSHTarget is a server of a request for several: Key is the one that enters
// it now, and Drops, the ones that leave it.
type SSHTarget struct {
	SSHHop
	From  string       `json:"from,omitempty"`
	Via   []SSHHop     `json:"via,omitempty"`
	Drops []SSHKeyName `json:"drops,omitempty"`
}

// Way is SSH.Way for the target.
func (t SSHTarget) Way() string { return (&SSH{Server: t.Server, Via: t.Via}).Way() }

// SSHKeyName is a key by its name and SHA256:….
type SSHKeyName struct {
	Name string `json:"name"`
	FP   string `json:"fp"`
}

// TargetNames are the servers of a request for several.
func (s *SSH) TargetNames() []string {
	var out []string
	for _, t := range s.Targets {
		out = append(out, t.Server)
	}
	return out
}

// SSHHop is a server in the way to another.
type SSHHop struct {
	Server  string `json:"server"`
	User    string `json:"user"`
	Addr    string `json:"addr"`
	Port    int    `json:"port"`
	HostKey string `json:"host_key"`
	Key     string `json:"key"`
	KeyFP   string `json:"key_fp"`
}

// SSHPort is a port of this computer and where it leads, from the server.
type SSHPort struct {
	Local int    `json:"local"`
	Dest  string `json:"dest"`
}

// Way is "bastion → banco"; "" when the server is reached directly.
func (s *SSH) Way() string {
	if len(s.Via) == 0 {
		return ""
	}
	return strings.Join(s.ViaNames(), " → ") + " → " + s.Server
}

// ViaNames are the servers in the way.
func (s *SSH) ViaNames() []string {
	var out []string
	for _, h := range s.Via {
		out = append(out, h.Server)
	}
	return out
}

// Opens reports whether a port of this computer opens.
func (s *SSH) Opens() bool { return len(s.Ports) > 0 || s.Socks != 0 }

// Locals are the ports that open here: "5433 e 6380".
func (s *SSH) Locals() string {
	var out []string
	for _, p := range s.Ports {
		out = append(out, strconv.Itoa(p.Local))
	}
	if s.Socks != 0 {
		out = append(out, strconv.Itoa(s.Socks))
	}
	if n := len(out); n > 1 {
		return strings.Join(out[:n-1], ", ") + " e " + out[n-1]
	}
	return strings.Join(out, "")
}

// Many reports whether more than one port opens.
func (s *SSH) Many() bool {
	n := len(s.Ports)
	if s.Socks != 0 {
		n++
	}
	return n > 1
}

// systemVars change how programs are found or loaded: a file that sets them
// changes which program runs, not only its configuration (doc 06 §37).
var systemVars = map[string]bool{
	"PATH": true, "PATHEXT": true, "COMSPEC": true, "HOME": true, "SHELL": true, "BASH_ENV": true, "ENV": true,
	"NODE_OPTIONS": true, "NODE_PATH": true, "PYTHONPATH": true, "PYTHONHOME": true, "PYTHONSTARTUP": true,
	"RUBYOPT": true, "RUBYLIB": true, "PERL5OPT": true, "PERL5LIB": true, "JAVA_TOOL_OPTIONS": true, "_JAVA_OPTIONS": true,
}

// SystemVarNames returns, in order, the names among names that replace a
// variable of the system (PATH, NODE_OPTIONS, LD_*, DYLD_*…). On Windows the
// names are compared without case, as the system does.
func SystemVarNames(names []string) []string {
	var out []string
	for _, n := range names {
		k := n
		if runtime.GOOS == "windows" {
			k = strings.ToUpper(n)
		}
		if systemVars[k] || strings.HasPrefix(k, "LD_") || strings.HasPrefix(k, "DYLD_") {
			out = append(out, n)
		}
	}
	return out
}

// SetProject fills the project details (root, remote, head, dirty files) for a
// file that lives in the vault, keeping the comparison with the vault's last
// commit (EncUncommitted, ChangedVars). projectFile is where the file would be
// in the project, to look for a plain .env next to it. Git is asked now.
func (r *Request) SetProject(dir, projectFile, vaultRel string) {
	r.SetProjectWith(dir, projectFile, vaultRel, LiveGit)
}

// SetProjectWith is SetProject with the git details answered by g.
func (r *Request) SetProjectWith(dir, projectFile, vaultRel string, g Git) {
	r.Vault = vaultRel
	r.ProjectRoot, r.GitRemote, r.GitHead, r.GitDirty, r.DirtyFiles = dir, "", "", false, nil
	r.PlainEnvPresent = false
	if projectFile != "" && strings.HasSuffix(projectFile, ".enc") {
		if _, err := os.Stat(strings.TrimSuffix(projectFile, ".enc")); err == nil {
			r.PlainEnvPresent = true
		}
	}
	if dir == "" {
		return
	}
	repo, ok := g.Repo(dir)
	if !ok {
		return
	}
	r.setRepo(repo)
}

func (r *Request) setRepo(repo GitRepo) {
	r.ProjectRoot = repo.Root
	r.GitRemote = repo.Remote
	r.GitHead = repo.Head
	dirty := repo.Dirty
	r.GitDirty = len(dirty) > 0
	if len(dirty) > 20 {
		dirty = dirty[:20]
	}
	r.DirtyFiles = dirty
}

// GitRepo is what a request says about a git repository.
type GitRepo struct {
	Root   string   // the root of the work tree
	Remote string   // the URL of the remote "origin"
	Head   string   // the last commit
	Dirty  []string // the files not committed, as git status names them
}

// Git answers the git questions of a request. LiveGit asks git now (the
// terminal); the home answers from what its git queue asked before, so that
// making a request there never waits for git (doc 06 §25.8, teste da rc.11).
type Git interface {
	// Repo is the repository of dir; ok false outside git, or when the
	// answer is not known: the request goes without the git details.
	Repo(dir string) (repo GitRepo, ok bool)
	// HeadFile is the content of rel (slash-separated, relative to root) in
	// root's last commit. known false: not known, and the request makes no
	// comparison; data nil with known true: rel is not in the last commit.
	HeadFile(root, rel string) (data []byte, known bool)
}

// LiveGit asks git at each question (through Around, when it is set).
var LiveGit Git = liveGit{}

// DirectGit asks git at each question, never through Around: for the worker
// of the home, which fills what the home's requests read.
var DirectGit Git = liveGit{direct: true}

type liveGit struct {
	direct bool // never through Around
}

func (l liveGit) run(dir string, args ...string) ([]byte, error) {
	if l.direct {
		return runGitBytes(dir, args...)
	}
	return gitBytes(dir, args...)
}

func (l liveGit) str(dir string, args ...string) string {
	b, err := l.run(dir, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (l liveGit) Repo(dir string) (GitRepo, bool) {
	root := l.str(dir, "rev-parse", "--show-toplevel")
	if root == "" {
		return GitRepo{}, false
	}
	return GitRepo{
		Root:   root,
		Remote: l.str(root, "remote", "get-url", "origin"),
		Head:   l.str(root, "rev-parse", "HEAD"),
		Dirty:  parseDirty(l.run(root, "status", "--porcelain")),
	}, true
}

func (l liveGit) HeadFile(root, rel string) ([]byte, bool) {
	b, err := l.run(root, "show", "HEAD:"+rel)
	if err != nil {
		return nil, true
	}
	if b == nil {
		b = []byte{}
	}
	return b, true
}

type FileRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	// Tag is read from the file when the request is made (doc 06 §15).
	Tag string `json:"tag,omitempty"`
	// Label names the file for the person, "Projeto · arquivo" for a file
	// of the vault (B3 do manual); empty: the page names it by the path.
	Label string `json:"label,omitempty"`
	// Changed, in Inherits: the file differs from the vault's last commit, a
	// change made outside EnvGuard.
	Changed bool `json:"changed,omitempty"`
}

// NewBatch describes one operation over several files; git details come from the first.
func NewBatch(op string, files []string, argv []string) (*Request, error) {
	return NewBatchWith(op, files, argv, LiveGit)
}

// NewBatchWith is NewBatch with the git details answered by g.
func NewBatchWith(op string, files []string, argv []string, g Git) (*Request, error) {
	if len(files) == 0 {
		return nil, os.ErrNotExist
	}
	r, err := NewWith(op, files[0], argv, g)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		abs, err := filepath.Abs(f)
		if err != nil {
			return nil, err
		}
		h, err := FileHash(abs)
		if err != nil {
			return nil, err
		}
		ref := FileRef{Path: abs, SHA256: h}
		if data, err := os.ReadFile(abs); err == nil && envfile.IsEnc(data) {
			if f, err := envfile.ParseEnc(data); err == nil {
				ref.Tag = f.Tag()
			}
		}
		r.Files = append(r.Files, ref)
	}
	return r, nil
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func FileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// Around, when set, runs each git call of this package: the home sets it so
// that only its git queue runs git (doc 06 §25.8).
var Around func(run func())

var aroundMu sync.Mutex

// SetAround sets Around; it returns a function that puts the previous back.
func SetAround(fn func(run func())) (restore func()) {
	aroundMu.Lock()
	prev := Around
	Around = fn
	aroundMu.Unlock()
	return func() {
		aroundMu.Lock()
		Around = prev
		aroundMu.Unlock()
	}
}

func gitBytes(dir string, args ...string) (out []byte, err error) {
	aroundMu.Lock()
	around := Around
	aroundMu.Unlock()
	if around != nil {
		around(func() { out, err = runGitBytes(dir, args...) })
		return out, err
	}
	return runGitBytes(dir, args...)
}

func runGitBytes(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	winmode.HideConsole(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func gitString(dir string, args ...string) string { return LiveGit.(liveGit).str(dir, args...) }

// parseDirty is the files of the output of git status --porcelain.
func parseDirty(b []byte, err error) []string {
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if len(line) > 3 {
			files = append(files, line[3:])
		}
	}
	return files
}

func currentUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	for _, k := range []string{"USER", "USERNAME"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "desconhecido"
}

func diffVars(head, current *envfile.File) []string {
	h, c := map[string]string{}, map[string]string{}
	keys := map[string]bool{}
	for _, l := range head.Vars() {
		h[l.Key] = l.Value
		keys[l.Key] = true
	}
	for _, l := range current.Vars() {
		c[l.Key] = l.Value
		keys[l.Key] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	var out []string
	for _, k := range sorted {
		hv, hOK := h[k]
		cv, cOK := c[k]
		switch {
		case hOK && !cOK:
			out = append(out, "-"+k)
		case !hOK && cOK:
			out = append(out, "+"+k)
		case hv != cv:
			out = append(out, "~"+k)
		}
	}
	return out
}

// New describes an operation on file. Git information is best effort.
// NewNoFile builds a request that touches no .env.enc, such as a device
// configuration change.
func NewNoFile(op string, argv []string) (*Request, error) {
	id, err := newID()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	cwd, _ := os.Getwd()
	return &Request{
		ID:      id,
		Op:      op,
		Created: time.Now().UTC().Truncate(time.Millisecond),
		Host:    host,
		User:    currentUser(),
		Argv:    argv,
		Cwd:     cwd,
		Origin:  currentOrigin(),
	}, nil
}

func New(op, file string, argv []string) (*Request, error) {
	return NewWith(op, file, argv, LiveGit)
}

// NewWith is New with the git details answered by g.
func NewWith(op, file string, argv []string, g Git) (*Request, error) {
	absFile, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(absFile)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(content)
	id, err := newID()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	cwd, _ := os.Getwd()
	r := &Request{
		ID:         id,
		Op:         op,
		Created:    time.Now().UTC().Truncate(time.Millisecond),
		Host:       host,
		User:       currentUser(),
		File:       absFile,
		FileSHA256: hex.EncodeToString(sum[:]),
		Argv:       argv,
		Cwd:        cwd,
		Origin:     currentOrigin(),
	}
	if envfile.IsEnc(content) {
		if f, err := envfile.ParseEnc(content); err == nil {
			r.Tag = f.Tag()
		}
	}
	if _, err := os.Stat(strings.TrimSuffix(absFile, ".enc")); err == nil && strings.HasSuffix(absFile, ".enc") {
		r.PlainEnvPresent = true
	}

	repo, ok := g.Repo(filepath.Dir(absFile))
	if !ok {
		return r, nil
	}
	r.setRepo(repo)
	root := repo.Root

	// git returns the real path (/private/var on macOS, long names on
	// Windows); resolve links on both sides before comparing.
	realRoot, realFile := root, absFile
	if p, err := filepath.EvalSymlinks(root); err == nil {
		realRoot = p
	}
	if p, err := filepath.EvalSymlinks(absFile); err == nil {
		realFile = p
	}
	rel, err := filepath.Rel(realRoot, realFile)
	if err != nil || strings.HasPrefix(rel, "..") {
		return r, nil
	}
	headBytes, known := g.HeadFile(root, filepath.ToSlash(rel))
	if !known {
		return r, nil
	}
	if headBytes == nil {
		r.EncUncommitted = true
		return r, nil
	}
	r.EncUncommitted = !bytes.Equal(headBytes, content)
	if r.EncUncommitted {
		headFile, err1 := envfile.ParseEnc(headBytes)
		curFile, err2 := envfile.ParseEnc(content)
		if err1 == nil && err2 == nil {
			r.ChangedVars = diffVars(headFile, curFile)
		}
	}
	return r, nil
}

// Hash is the hex SHA-256 of the canonical JSON of the request.
func (r *Request) Hash() string {
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (r *Request) AuditFields() map[string]any {
	f := map[string]any{
		"op":                r.Op,
		"file":              r.File,
		"file_sha256":       r.FileSHA256,
		"argv":              r.Argv,
		"cwd":               r.Cwd,
		"project_root":      r.ProjectRoot,
		"git_remote":        r.GitRemote,
		"git_head":          r.GitHead,
		"git_dirty":         r.GitDirty,
		"enc_uncommitted":   r.EncUncommitted,
		"changed_vars":      r.ChangedVars,
		"origin_heuristic":  r.Origin,
		"plain_env_present": r.PlainEnvPresent,
		"request_hash":      r.Hash(),
		"files":             r.Files,
		"vault":             r.Vault,
		"twin":              r.Twin,
	}
	if r.Access != nil {
		f["access"] = r.Access
	}
	if r.ByName {
		f["by_name"] = true
	}
	if r.ByDefault {
		f["by_default"] = true
	}
	if r.DefaultWas != "" {
		f["default_was"] = r.DefaultWas
	}
	if r.Project != "" {
		f["project_name"] = r.Project
	}
	if len(r.SystemVars) > 0 {
		f["system_vars"] = r.SystemVars
	}
	if len(r.Inherits) > 0 {
		f["inherits"] = r.Inherits
	}
	if len(r.InheritNew) > 0 {
		f["inherit_new"] = r.InheritNew
	}
	if len(r.InheritLost) > 0 {
		f["inherit_lost"] = r.InheritLost
	}
	if s := r.SSH; s != nil {
		for k, v := range map[string]string{"server": s.Server, "ssh_user": s.User, "ssh_key": s.Key, "host_key": s.HostKey, "new_host_key": s.NewHostKey, "old_key": s.OldKey} {
			if v != "" {
				f[k] = v
			}
		}
		if s.Addr != "" {
			f["address"] = net.JoinHostPort(s.Addr, strconv.Itoa(s.Port))
		}
		if len(s.Via) > 0 {
			f["via"] = s.ViaNames()
		}
		if len(s.Targets) > 0 {
			f["servers"] = s.TargetNames()
		}
		if s.KeyFile != "" {
			f["filename"] = s.KeyFile
		}
		if s.Opens() {
			var ports []string
			for _, p := range s.Ports {
				ports = append(ports, fmt.Sprintf("%d → %s", p.Local, p.Dest))
			}
			if s.Socks != 0 {
				ports = append(ports, fmt.Sprintf("%d → proxy", s.Socks))
			}
			f["ports"] = ports
		}
		if s.Tunnel {
			f["tunnel_only"] = true
		}
	}
	return f
}
