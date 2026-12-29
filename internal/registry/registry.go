// Package registry is the project registry kept in the vault (doc 06 §24):
// projetos.json, one file shared by every machine. A project has a name, the
// vault entry that holds its files and a default file; each machine has its
// own section with its folders (folder → project), signed by that machine
// with Ed25519 from the standard library. It holds names and paths, never a
// value or a key.
package registry

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
)

// File is the registry, relative to the vault.
const File = "projetos.json"

// Version of the file format. A registry where a project inherits variables
// (doc 06 §54) is written as VersionInherit, so that a version of EnvGuard
// that does not know the inheritance refuses the file instead of running
// without the inherited variables. With SSH keys attached to a project (§59),
// it is VersionKeys, or that version would write the project without them.
// With applications, folders of files (§61) or secure files (§62), it is
// VersionApps: an older version would give a command the wrong file, or leave
// the secure files out when it takes an access away.
const (
	Version        = 1
	VersionInherit = 2
	VersionKeys    = 3
	VersionApps    = 4
)

// Registry is projetos.json.
type Registry struct {
	Version  int                 `json:"versao"`
	Projects map[string]*Project `json:"projetos"`
	Machines map[string]*Machine `json:"maquinas"` // key: the machine's age recipient
	// Safe: the vault has secure files (doc 06 §62).
	Safe bool `json:"arquivos_seguros,omitempty"`
}

// Project is one project: shared by every machine.
type Project struct {
	Name    string `json:"nome"`
	Entry   string `json:"entrada"`          // vault folder of its files
	Default string `json:"padrao,omitempty"` // file name run and edit use without a tag
	// Into is the project this one was joined into ("Juntar com outro
	// projeto…"): the folders of other machines still point here and follow it.
	Into string `json:"juntado_em,omitempty"`
	// Inherit are the projects this one inherits variables from, in order:
	// with the same name in two of them, the first one counts (doc 06 §54).
	Inherit []Inherit `json:"herda,omitempty"`
	// Keys are the SSH keys attached to the project (doc 06 §59), by their id
	// in ssh.json. It only organizes: attaching gives no access.
	Keys []string `json:"chaves,omitempty"`
	// Files says the application of the files that have one (doc 06 §61), by
	// their path inside the project; Safe are the secure files attached (§62).
	Files    map[string]FileInfo `json:"arquivos,omitempty"`
	Safe     []string            `json:"arquivos_seguros,omitempty"`
	SignedBy string              `json:"assinado_por,omitempty"`
	Sig      string              `json:"assinatura,omitempty"`
}

// Inherit is one project whose variables another one reads (doc 06 §54):
// each environment inherits from the one of the same name. Only names.
type Inherit struct {
	From string `json:"projeto"` // project id
	Name string `json:"nome"`    // its name when linked, for the message once it is gone
	// App is the application of the origin that gives the variables (doc 06
	// §61.2); "" when it has none.
	App string `json:"aplicacao,omitempty"`
	// Envs are the environments that inherited when the link was saved: a
	// missing one is an error, never a command without its variables. Except
	// are the ones the person left out. An environment in neither, created
	// later in both projects, inherits.
	Envs   []string `json:"ambientes,omitempty"`
	Except []string `json:"exceto,omitempty"`
}

// Skips reports whether env was left out of the link.
func (h Inherit) Skips(env string) bool { return slices.Contains(h.Except, env) }

// Had reports whether env inherited when the link was saved.
func (h Inherit) Had(env string) bool { return slices.Contains(h.Envs, env) }

// Machine is the section of one machine: only that machine writes it.
type Machine struct {
	Name    string            `json:"nome,omitempty"`
	Key     string            `json:"chave"`  // Ed25519 public key, base64
	Folders map[string]string `json:"pastas"` // folder → project id
	// Files are the folders of the files that have one of their own, by the
	// id of the file (doc 06 §61).
	Files map[string]Place `json:"arquivos,omitempty"`
	Sig   string           `json:"assinatura"`
}

// New is an empty registry.
func New() *Registry {
	return &Registry{Version: Version, Projects: map[string]*Project{}, Machines: map[string]*Machine{}}
}

// Path is the registry inside the vault folder.
func Path(vaultDir string) string { return filepath.Join(vaultDir, File) }

// Load reads the registry of the vault; a missing file is an empty registry
// and exists is false. Malformed entries are dropped.
func Load(vaultDir string) (reg *Registry, exists bool, err error) {
	data, err := os.ReadFile(Path(vaultDir))
	if errors.Is(err, fs.ErrNotExist) {
		return New(), false, nil
	}
	if err != nil {
		return nil, false, err
	}
	reg, err = Parse(data)
	return reg, err == nil, err
}

// Parse decodes projetos.json.
func Parse(data []byte) (*Registry, error) {
	r := New()
	if err := json.Unmarshal(data, r); err != nil {
		return nil, fmt.Errorf("%s inválido: %w", File, err)
	}
	if r.Version < Version || r.Version > VersionApps {
		return nil, fmt.Errorf("%s: versão %d não suportada", File, r.Version)
	}
	if r.Projects == nil {
		r.Projects = map[string]*Project{}
	}
	if r.Machines == nil {
		r.Machines = map[string]*Machine{}
	}
	for id, p := range r.Projects {
		if p == nil || !validID(id) || strings.TrimSpace(p.Name) == "" || p.Entry == "" {
			delete(r.Projects, id)
		}
	}
	for k, m := range r.Machines {
		if m == nil {
			delete(r.Machines, k)
			continue
		}
		if m.Folders == nil {
			m.Folders = map[string]string{}
		}
	}
	return r, nil
}

// Marshal encodes the registry, indented, with sorted keys.
func (r *Registry) Marshal() ([]byte, error) {
	r.Version = Version
	for _, p := range r.Projects {
		if len(p.Inherit) > 0 {
			r.Version = max(r.Version, VersionInherit)
		}
		if len(p.Keys) > 0 {
			r.Version = max(r.Version, VersionKeys)
		}
		if len(p.Files) > 0 || len(p.Safe) > 0 {
			r.Version = VersionApps
		}
		for _, h := range p.Inherit {
			if h.App != "" {
				r.Version = VersionApps
			}
		}
	}
	for _, m := range r.Machines {
		if len(m.Files) > 0 {
			r.Version = VersionApps
		}
	}
	if r.Safe {
		r.Version = VersionApps
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Save writes the registry into the vault folder atomically.
func (r *Registry) Save(vaultDir string) error {
	data, err := r.Marshal()
	if err != nil {
		return err
	}
	p := Path(vaultDir)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func validID(id string) bool {
	if len(id) != 16 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// NewID is a random project id (never shown).
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// ---------------------------------------------------------------- signatures

func machineMessage(recipient string, m *Machine) []byte {
	c := Machine{Name: m.Name, Key: m.Key, Folders: m.Folders, Files: m.Files}
	data, _ := json.Marshal(c)
	return append([]byte("envguard-registro-maquina-v1\n"+recipient+"\n"), data...)
}

func projectMessage(id string, p *Project) []byte {
	c := Project{Name: p.Name, Entry: p.Entry, Default: p.Default, Into: p.Into, Inherit: p.Inherit, Keys: p.Keys, Files: p.Files, Safe: p.Safe, SignedBy: p.SignedBy}
	data, _ := json.Marshal(c)
	return append([]byte("envguard-registro-projeto-v1\n"+id+"\n"), data...)
}

// Signer signs this machine's writes.
type Signer struct {
	Recipient string // this machine's age recipient
	Key       ed25519.PrivateKey
}

func (s Signer) pub() string {
	return base64.StdEncoding.EncodeToString(s.Key.Public().(ed25519.PublicKey))
}

// Section is this machine's section, created when missing.
func (r *Registry) Section(s Signer) *Machine {
	m := r.Machines[s.Recipient]
	if m == nil {
		m = &Machine{Folders: map[string]string{}}
		r.Machines[s.Recipient] = m
	}
	return m
}

// Sign signs this machine's section and every project whose id is in changed.
func (r *Registry) Sign(s Signer, changed ...string) {
	m := r.Section(s)
	m.Key = s.pub()
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(s.Key, machineMessage(s.Recipient, m)))
	for _, id := range changed {
		if p := r.Projects[id]; p != nil {
			p.SignedBy = s.Recipient
			p.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(s.Key, projectMessage(id, p)))
		}
	}
}

// ErrTampered is a section of this machine that its key does not sign.
var ErrTampered = errors.New("a parte deste computador no registro de projetos do cofre foi alterada fora do EnvGuard")

// Mine returns this machine's section after checking it with this machine's
// key, never with the key written in the file: nil without a section,
// ErrTampered when the signature does not match.
func (r *Registry) Mine(s Signer) (*Machine, error) {
	m := r.Machines[s.Recipient]
	if m == nil {
		return nil, nil
	}
	sig, err := base64.StdEncoding.DecodeString(m.Sig)
	if err != nil || !ed25519.Verify(s.Key.Public().(ed25519.PublicKey), machineMessage(s.Recipient, m), sig) {
		return nil, ErrTampered
	}
	return m, nil
}

// Move hands this machine's section, and the projects it signed, from one age
// key to another (doc 06 §46.1). Only what the old signature proves moves; a
// section changed outside EnvGuard stays as it is. It reports a change.
func (r *Registry) Move(from, to Signer) bool {
	m, err := r.Mine(from)
	if err != nil || m == nil {
		return false
	}
	var signed []string
	for id, p := range r.Projects {
		if p.SignedBy == from.Recipient && r.ProjectOK(id) {
			signed = append(signed, id)
		}
	}
	delete(r.Machines, from.Recipient)
	r.Machines[to.Recipient] = m
	r.Sign(to, signed...)
	return true
}

// ProjectOK reports whether a project carries a valid signature of a machine
// of the registry (with the key that machine wrote in its section). It only
// feeds warnings: the run of this machine trusts its own section.
func (r *Registry) ProjectOK(id string) bool {
	p := r.Projects[id]
	if p == nil {
		return false
	}
	m := r.Machines[p.SignedBy]
	if m == nil {
		return false
	}
	key, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(p.Sig)
	return err == nil && ed25519.Verify(ed25519.PublicKey(key), projectMessage(id, p), sig)
}

// SignerOf is the public signing key (base64) that recipient wrote in its
// section, when the section carries its valid signature; "" otherwise. The
// file comes from the repository: the caller decides when to believe it.
func (r *Registry) SignerOf(recipient string) string {
	m := r.Machines[recipient]
	if m == nil {
		return ""
	}
	key, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ""
	}
	sig, err := base64.StdEncoding.DecodeString(m.Sig)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(key), machineMessage(recipient, m), sig) {
		return ""
	}
	return m.Key
}

// ---------------------------------------------------------------- lookups

// canon is the absolute, cleaned form of p, lowercased on Windows, for
// comparing folders.
func canon(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// FolderFor is the most specific folder of m that contains dir, of a project
// or of one of its files (doc 06 §61), with the project id; "" when none does.
func (r *Registry) FolderFor(m *Machine, dir string) (folder, id string) {
	if m == nil || dir == "" {
		return "", ""
	}
	d := canon(dir)
	best := ""
	consider := func(f, pid string) {
		cf := canon(f)
		if d == cf || strings.HasPrefix(d, strings.TrimSuffix(cf, string(filepath.Separator))+string(filepath.Separator)) {
			if len(cf) > len(best) {
				best, folder, id = cf, f, pid
			}
		}
	}
	for f, pid := range m.Folders {
		consider(f, pid)
	}
	if len(m.Files) > 0 {
		for _, pid := range r.IDs() {
			for _, f := range r.FileFolders(m, pid) {
				consider(f, pid)
			}
		}
	}
	return folder, id
}

// SameFolder compares two folders like FolderFor does.
func SameFolder(a, b string) bool { return a != "" && b != "" && canon(a) == canon(b) }

// Resolve follows the joins of id: the project the folders of id use.
func (r *Registry) Resolve(id string) (string, *Project) {
	for i := 0; i < 8; i++ {
		p := r.Projects[id]
		if p == nil {
			return "", nil
		}
		if p.Into == "" || r.Projects[p.Into] == nil {
			return id, p
		}
		id = p.Into
	}
	return "", nil
}

// HeirsOf lists the projects that inherit from id, following the joins on both
// sides, sorted by name.
func (r *Registry) HeirsOf(id string) []string {
	var out []string
	for _, pid := range r.IDs() {
		p := r.Projects[pid]
		if p.Into != "" || pid == id {
			continue
		}
		for _, h := range p.Inherit {
			if from, _ := r.Resolve(h.From); from == id {
				out = append(out, pid)
				break
			}
		}
	}
	return out
}

// ByEntry is the id of the project whose files are in entry, or "".
func (r *Registry) ByEntry(entry string) string {
	ids := r.IDs()
	for _, id := range ids {
		if p := r.Projects[id]; p.Entry == entry && p.Into == "" {
			return id
		}
	}
	return ""
}

// IDs lists the project ids sorted by name, the joined ones included.
func (r *Registry) IDs() []string {
	ids := make([]string, 0, len(r.Projects))
	for id := range r.Projects {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := r.Projects[ids[i]], r.Projects[ids[j]]
		if !strings.EqualFold(a.Name, b.Name) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return ids[i] < ids[j]
	})
	return ids
}

// Remove takes project id out of the registry, with the projects joined into
// it, and returns the ids removed ("Remover do cofre", achado 99 da bateria
// de QA). The folders of other machines that pointed there resolve to
// nothing and are ignored; m, this machine's section, loses them now.
func (r *Registry) Remove(id string, m *Machine) []string {
	if r.Projects[id] == nil {
		return nil
	}
	gone := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for pid, p := range r.Projects {
			if !gone[pid] && gone[p.Into] {
				gone[pid], changed = true, true
			}
		}
	}
	var out []string
	for pid := range gone {
		delete(r.Projects, pid)
		out = append(out, pid)
	}
	sort.Strings(out)
	if m != nil {
		for f, pid := range m.Folders {
			if gone[pid] {
				delete(m.Folders, f)
			}
		}
		for fid, pl := range m.Files {
			if gone[pl.Project] {
				m.forget(fid)
			}
		}
	}
	return out
}

// AddFolder puts folder of this machine in project id, replacing any project
// it had.
func (m *Machine) AddFolder(folder, id string) {
	for f := range m.Folders {
		if SameFolder(f, folder) {
			delete(m.Folders, f)
		}
	}
	m.Folders[filepath.Clean(folder)] = id
}

// RemoveFolder takes folder out of this machine; false if it was not there.
func (m *Machine) RemoveFolder(folder string) bool {
	found := false
	for f := range m.Folders {
		if SameFolder(f, folder) {
			delete(m.Folders, f)
			found = true
		}
	}
	return found
}

// CleanName trims a project name to something safe to show: one line, at
// most 80 characters, no control characters.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	return strings.TrimSpace(s)
}

// NameFromEntry suggests a project name from its vault entry: the last part
// (the repository or the local name).
func NameFromEntry(entry string) string {
	parts := strings.Split(entry, "/")
	return parts[len(parts)-1]
}
