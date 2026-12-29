package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/safefiles"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Registro de projetos no cofre (doc 06 §24): projetos.json, one file shared
// by every machine. The run of this machine trusts only its own section,
// checked with its own key (§24.3); without a folder in the registry the rule
// of before applies (the remote git and ligacoes.json, §24.4 step 4).

// regCache keeps the signer (from the device) and the registry read from the
// vault, reloaded when the file changes. Shared by copies of the App.
type regCache struct {
	mu      sync.Mutex
	signer  *registry.Signer
	devMod  time.Time // of the device file the signer came from
	mod     time.Time
	size    int64
	loaded  bool
	reg     *registry.Registry // never changed after it is read
	data    []byte             // reg, for the copies
	exists  bool
	loadErr error
}

// regInvalidate drops the cached registry after a write or a sync.
func (a *App) regInvalidate() {
	c := a.regc()
	c.mu.Lock()
	c.loaded = false
	c.mu.Unlock()
}

func (a *App) regc() *regCache {
	if a.reg == nil {
		a.reg = &regCache{}
	}
	return a.reg
}

// regSigner is this machine's signer; it creates the signing key of a device
// from before doc 06 §24 (saved in the device file, no value revealed).
func (a *App) regSigner() (registry.Signer, bool) {
	c := a.regc()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.signer != nil && c.devMod.Equal(modTime(a.devicePath())) {
		return *c.signer, true
	}
	// A failure is not kept: the file may be in use for a moment, and the
	// projects would be gone from the pages until EnvGuard closed (doc 06 §64).
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return registry.Signer{}, false
	}
	return a.signerFrom(c, dev)
}

// signerError says why regSigner did not work.
func (a *App) signerError() error {
	if _, err := os.Stat(a.devicePath()); os.IsNotExist(err) {
		return errors.New("este computador ainda não foi configurado")
	}
	return errors.New("não foi possível abrir a configuração deste computador agora; nada foi perdido, tente de novo em instantes")
}

func (a *App) signerFrom(c *regCache, dev *keystore.Device) (registry.Signer, bool) {
	if dev.EnsureSignKey() {
		if err := keystore.Update(a.devicePath(), dev); err != nil {
			return registry.Signer{}, false
		}
	}
	key, ok := dev.SignPrivate()
	if !ok {
		return registry.Signer{}, false
	}
	s := registry.Signer{Recipient: dev.Recipient(), Key: key}
	c.signer, c.devMod = &s, modTime(a.devicePath())
	return s, true
}

// modTime is when the file at path was written, zero without it. Another
// process may change this computer's key (doc 06 §46.1).
func modTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// forgetSigner drops the signer cached: this computer's key changed.
func (a *App) forgetSigner() {
	c := a.regc()
	c.mu.Lock()
	c.signer = nil
	c.mu.Unlock()
}

// loadRegistry reads projetos.json from the vault (cached by modification
// time). exists is false when the vault has no registry yet.
func (a *App) loadRegistry() (reg *registry.Registry, exists bool, err error) {
	_, data, exists, err := a.sharedRegistry()
	if err != nil {
		return registry.New(), false, err
	}
	// Each caller gets its own copy: writers change it.
	cp, _ := registry.Parse(data)
	return cp, exists, nil
}

// readRegistry is the registry for those who only look at it, without a copy:
// a page names hundreds of files. Whoever changes it uses loadRegistry.
func (a *App) readRegistry() (*registry.Registry, error) {
	r, _, _, err := a.sharedRegistry()
	return r, err
}

func (a *App) sharedRegistry() (reg *registry.Registry, data []byte, exists bool, err error) {
	c := a.regc()
	c.mu.Lock()
	defer c.mu.Unlock()
	p := registry.Path(a.vaultDir())
	info, statErr := os.Stat(p)
	if statErr != nil {
		c.loaded, c.reg, c.exists, c.loadErr = true, registry.New(), false, nil
		c.mod, c.size = time.Time{}, 0
		c.data, _ = c.reg.Marshal()
		return c.reg, c.data, false, nil
	}
	if !c.loaded || !info.ModTime().Equal(c.mod) || info.Size() != c.size {
		r, ex, e := registry.Load(a.vaultDir())
		c.loaded, c.reg, c.exists, c.loadErr = true, r, ex, e
		c.mod, c.size = info.ModTime(), info.Size()
		c.data = nil
		if r != nil {
			c.data, _ = r.Marshal() // here, as it writes the version in r
		}
	}
	if c.loadErr != nil {
		return nil, nil, false, c.loadErr
	}
	return c.reg, c.data, c.exists, nil
}

// regLookup is what the registry says about dir on this machine.
type regLookup struct {
	Folder   string // registered folder that contains dir
	ID       string
	Project  *registry.Project
	Tampered bool // this machine's section is not signed by this machine
	// Wide: Folder is a folder of the project, and not only of some files.
	// Placed are the files whose own folder is dir (doc 06 §61); elsewhere,
	// the ones that do not follow the folder of the project. Signed: a
	// computer of the registry vouches for the project.
	Wide      bool
	Placed    []string
	elsewhere map[string]bool
	Signed    bool
}

func (a *App) regFind(dir string) regLookup {
	s, ok := a.regSigner()
	if !ok {
		return regLookup{}
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return regLookup{}
	}
	m, err := reg.Mine(s)
	if errors.Is(err, registry.ErrTampered) {
		return regLookup{Tampered: true}
	}
	folder, id := reg.FolderFor(m, dir)
	id, p := reg.Resolve(id)
	if folder == "" || p == nil || !vault.ValidEntry(p.Entry) {
		return regLookup{}
	}
	wide := m.HasFolder(folder)
	if !wide {
		// The folder of a file inside the folder of its project: the other
		// files of the project go on as they were.
		best := 0
		for _, f := range sortedKeys(m.Folders) {
			rid, _ := reg.Resolve(m.Folders[f])
			if _, in := relInside(f, dir); in && rid == id && len(canonDir(f)) > best {
				best, folder, wide = len(canonDir(f)), f, true
			}
		}
	}
	lk := regLookup{Folder: folder, ID: id, Project: p, Wide: wide, Signed: reg.ProjectOK(id)}
	if len(m.Files) > 0 {
		lk.Placed, lk.elsewhere = reg.PlacedAt(m, id, dir), map[string]bool{}
		for file := range p.Files {
			if _, own := reg.FileFolder(m, id, file); own {
				lk.elsewhere[file] = true
			}
		}
	}
	return lk
}

// regTampered reports whether this machine's section was changed outside
// EnvGuard: run and edit stop (doc 06 §24.3).
func (a *App) regTampered() bool {
	s, ok := a.regSigner()
	if !ok {
		return false
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return false
	}
	_, err = reg.Mine(s)
	return errors.Is(err, registry.ErrTampered)
}

func tamperedError() error {
	return fmt.Errorf("%v; nada foi liberado. Abra o EnvGuard (envguard → Projetos) para conferir as pastas deste computador e gravar de novo", registry.ErrTampered)
}

// ErrRegistryConflict is the alert of a write lost to another machine's
// (doc 06 §24.2, decision 45): the change was discarded and is made again.
var ErrRegistryConflict = errors.New("não foi possível gravar as suas alterações por um conflito com outro computador. Elas foram descartadas; faça de novo")

// regUpdate changes the registry: brings the vault up to date, applies
// change, signs this machine's section and the projects change returns,
// writes, commits and pushes. A conflict in the push discards the change
// (the remote's version is kept) and returns ErrRegistryConflict.
func (a *App) regUpdate(dev *keystore.Device, msg string, change func(reg *registry.Registry, mine *registry.Machine) ([]string, error)) error {
	c := a.regc()
	var s registry.Signer
	var ok bool
	if dev != nil {
		c.mu.Lock()
		s, ok = a.signerFrom(c, dev)
		c.mu.Unlock()
	} else {
		s, ok = a.regSigner()
		dev = a.loadDeviceQuiet()
	}
	if !ok {
		return a.signerError()
	}
	repo := a.vaultRepo(dev)
	if !repo.Exists() {
		return errors.New("o cofre ainda não existe neste computador")
	}
	// In the home, the page works on the last state brought and the sending
	// goes in the background (doc 06 §25.2); elsewhere, bring it first.
	if repo.Remote != "" && a.send == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*vault.GitTimeout)
		_, _ = repo.Sync(ctx)
		cancel()
		a.regInvalidate()
	}
	unlock := a.lockVault()
	defer unlock()
	reg, _, err := a.loadRegistry()
	if err != nil {
		return err
	}
	mine, err := reg.Mine(s)
	if errors.Is(err, registry.ErrTampered) {
		return tamperedError()
	}
	if mine == nil {
		mine = reg.Section(s)
	}
	if mine.Name == "" {
		mine.Name = a.machineName()
	}
	// Folders of a joined project move to the project it joined.
	for f, id := range mine.Folders {
		if rid, _ := reg.Resolve(id); rid != "" && rid != id {
			mine.Folders[f] = rid
		}
	}
	for fid, pl := range mine.Files {
		if rid, _ := reg.Resolve(pl.Project); rid != "" && rid != pl.Project {
			pl.Project = rid
			mine.Files[fid] = pl
		}
	}
	changed, err := change(reg, mine)
	if err != nil {
		return err
	}
	// A registry that lost the mark in a sync gets it back.
	reg.Safe = reg.Safe || len(safefiles.List(a.vaultDir())) > 0
	reg.Sign(s, changed...)
	if err := reg.Save(a.vaultDir()); err != nil {
		return fmt.Errorf("não foi possível gravar o registro de projetos: %v", err)
	}
	a.regInvalidate()
	if a.send != nil {
		// The git queue commits and sends in its next round (doc 06 §25.8).
		a.send.commit(msg, registry.File)
		return nil
	}
	if err := repo.Commit(msg, []string{registry.File}); err != nil {
		return fmt.Errorf("o registro foi gravado, mas o commit no cofre falhou: %v", err)
	}
	if repo.Remote == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*vault.GitTimeout)
	defer cancel()
	res, err := repo.Sync(ctx)
	a.regInvalidate()
	if res.RegistryDropped {
		return ErrRegistryConflict
	}
	if err != nil {
		var ce *vault.ConflictError
		if errors.As(err, &ce) {
			return fmt.Errorf("o registro foi gravado aqui, mas o cofre tem um conflito a resolver (Cofre → Sincronizar): %v", err)
		}
		fmt.Fprintf(a.stderr(), "aviso: registro gravado no cofre, mas não enviado ao repositório privado (%v); vai no próximo envio\n", err)
	}
	return nil
}

// machineName is how this machine appears to the others: the name the vault
// gives it, else the name of this machine's section of the registry (signed
// by it), else the installation name (B5 do manual).
func (a *App) machineName() string {
	if dev := a.loadDeviceQuiet(); dev != nil {
		if n := loadComputerNames(a.vaultDir())[dev.Recipient()]; n != "" {
			return n
		}
	}
	if reg, mine := a.myRegistry(); reg != nil && mine != nil && strings.TrimSpace(mine.Name) != "" {
		return strings.TrimSpace(mine.Name)
	}
	return install.Current().Name()
}

// registerFolder puts folder of this machine in the project of entry,
// creating the project (named name, or after the entry) when the vault has
// none. Used by init, the links and "Adicionar pasta…".
func (a *App) registerFolder(dev *keystore.Device, entry, folder, name string) (string, error) {
	if !vault.ValidEntry(entry) {
		return "", errors.New("entrada do cofre inválida")
	}
	folder = filepath.Clean(folder)
	var pid string
	err := a.regUpdate(dev, "projetos: pasta "+filepath.Base(folder), func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		pid = reg.ByEntry(entry)
		var changed []string
		if pid == "" {
			pid = registry.NewID()
			n := registry.CleanName(name)
			if n == "" {
				n = newProjectName(entry, folder)
			}
			reg.Projects[pid] = &registry.Project{Name: n, Entry: entry}
			changed = append(changed, pid)
		}
		mine.AddFolder(folder, pid)
		return changed, nil
	})
	if err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "add_folder", "entry": entry, "folder": folder, "project_id": pid})
	return pid, nil
}

// newProjectName names a project that enters the registry without a name: a
// project without remote takes its folder's name as it is, with spaces and
// accents ("Pasta com espaço e ação"), not the vault entry made of it
// (achado 30 da bateria de QA); the others, their repository's name.
func newProjectName(entry, folder string) string {
	if strings.HasPrefix(entry, "local/") && folder != "" {
		if n := registry.CleanName(filepath.Base(folder)); n != "" {
			return n
		}
	}
	return registry.NameFromEntry(entry)
}

// localEntryTaken reports the folder of this machine that already uses entry
// for another folder than folder ("" when free): two folders of different
// projects without remote and the same name.
func (a *App) localEntryTaken(entry, folder string) string {
	if f, taken := a.loadLinks()[entry]; taken && !samePath(f, folder) {
		return f
	}
	s, ok := a.regSigner()
	if !ok {
		return ""
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return ""
	}
	m, _ := reg.Mine(s)
	id := reg.ByEntry(entry)
	if m == nil || id == "" {
		return ""
	}
	for f, pid := range m.Folders {
		if pid == id && !registry.SameFolder(f, folder) {
			return f
		}
	}
	return ""
}

// myRegistry is the registry and this machine's section, checked; nil when
// there is none or it was changed outside EnvGuard.
func (a *App) myRegistry() (*registry.Registry, *registry.Machine) {
	s, ok := a.regSigner()
	if !ok {
		return nil, nil
	}
	reg, _, err := a.loadRegistry()
	if err != nil {
		return nil, nil
	}
	m, err := reg.Mine(s)
	if err != nil || m == nil {
		return reg, nil
	}
	return reg, m
}
