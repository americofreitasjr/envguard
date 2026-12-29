package cli

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Segundo computador e WSL (doc 06 §35, issue #26).

// accessPoll and accessLimit: while this computer does not read the vault,
// the git queue syncs every accessPoll, for up to accessLimit (§35.2).
var (
	accessPoll  = 5 * time.Second
	accessLimit = 10 * time.Minute
)

// accessWait is the wait for the access given by the other side, after the
// setup of "Usar o mesmo cofre do Windows" (doc 06 §35.2, decision 78). It
// only syncs and reads the headers of the vault's files: giving access still
// needs the click and the approval on the other side (G1, G2).
type accessWait struct {
	side, where string

	mu             sync.Mutex
	ready, expired bool
	readable       func() bool // set by run
}

// run syncs through sync every accessPoll until readable says this computer
// reads the vault, accessLimit passes or stop closes.
func (w *accessWait) run(stop <-chan struct{}, readable func() bool, sync func()) {
	w.mu.Lock()
	w.readable = readable
	w.mu.Unlock()
	deadline := time.Now().Add(accessLimit)
	for {
		if readable() {
			w.mu.Lock()
			w.ready = true
			w.mu.Unlock()
			return
		}
		if !time.Now().Before(deadline) {
			w.mu.Lock()
			w.expired = true
			w.mu.Unlock()
			return
		}
		select {
		case <-stop:
			return
		case <-time.After(accessPoll):
		}
		sync()
	}
}

// view is what the Cofre shows. After the time limit, a Sincronizar that
// brought the access counts as its arrival.
func (w *accessWait) view() homepage.AccessWaitView {
	w.mu.Lock()
	v := homepage.AccessWaitView{Side: w.side, Where: w.where, Ready: w.ready, Expired: w.expired}
	readable := w.readable
	w.mu.Unlock()
	if v.Expired && readable != nil && readable() {
		v.Ready, v.Expired = true, false
	}
	v.Waiting = !v.Ready && !v.Expired
	return v
}

// vaultReadable says whether this computer reads every file of the vault
// (only the headers are read; nothing is decrypted).
func (a *App) vaultReadable() bool {
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return false
	}
	repo := a.vaultRepo(dev)
	if !repo.Exists() {
		return false
	}
	self := dev.Recipient()
	for _, rel := range repo.Files() {
		if path.Dir(rel) == projects.OrganizeDir {
			continue
		}
		if !hasRecipient(filepath.Join(repo.Dir, filepath.FromSlash(rel)), self) {
			return false
		}
	}
	return true
}

// foundFolders are the git folders found in the folders searched, each with
// the vault entry of its remote read here ("" without one), for Ligar todas
// (doc 06 §35.3). In the home, a remote not asked yet is asked through the
// local lane of the git queue (doc 06 §32.6), never guessed: a proposal by
// the remote is never missed for lack of an answer. The vault's folder is
// never a project folder.
func (a *App) foundFolders(scan []string) map[string]string {
	src := a
	if a.send != nil && a.send.wake != nil && !a.gitLive {
		src = a.sure()
	}
	git := src.gitSource()
	out := map[string]string{}
	vaultDir := a.vaultDir()
	deadline := time.Now().Add(findRootsBudget)
	for _, dir := range scan {
		for _, r := range scanCache.roots(dir, deadline) {
			if _, ok := out[r]; ok || len(out) >= 500 || samePath(r, vaultDir) {
				continue
			}
			out[r] = vault.NormalizeRemote(git.Origin(r))
		}
	}
	return out
}

// linkAll is "Ligar N projetos" (doc 06 §35.3): every folder in one write of
// the registry (one commit, by the git queue in the home), with one audit
// event per folder. Nothing is decrypted and nothing asks for approval, as
// linking one folder.
func (a *App) linkAll(pairs []homepage.LinkPair) (string, error) {
	if len(pairs) == 0 {
		return "", errors.New("marque pelo menos um projeto")
	}
	clean := make([]homepage.LinkPair, 0, len(pairs))
	for _, p := range pairs {
		dir, err := checkFolder(p.Folder)
		if err != nil {
			return "", err
		}
		clean = append(clean, homepage.LinkPair{ID: p.ID, Folder: dir})
	}
	var names []string
	err := a.regUpdate(nil, fmt.Sprintf("projetos: %s", count(len(clean), "pasta ligada", "pastas ligadas")), func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		seen := map[string]bool{}
		for _, p := range clean {
			pr := reg.Projects[p.ID]
			if pr == nil || pr.Into != "" {
				return nil, errors.New("um dos projetos marcados não está mais na lista; procure de novo")
			}
			for f, id := range mine.Folders {
				if registry.SameFolder(f, p.Folder) && id != p.ID {
					return nil, fmt.Errorf("%s já é uma pasta de outro projeto neste computador", p.Folder)
				}
			}
			if id, _ := reg.Resolve(reg.FolderOwner(mine, p.Folder)); id != "" && id != p.ID {
				return nil, fmt.Errorf("%s já é uma pasta de outro projeto neste computador", p.Folder)
			}
			if seen[p.Folder] {
				return nil, fmt.Errorf("%s foi marcada para dois projetos; marque só um", p.Folder)
			}
			seen[p.Folder] = true
			mine.AddFolder(p.Folder, p.ID)
			names = append(names, pr.Name)
		}
		return nil, nil
	})
	if err != nil {
		return "", err
	}
	log := audit.Open(a.auditPath())
	for _, p := range clean {
		_ = log.Append("projects", "", map[string]any{"action": "add_folder", "project_id": p.ID, "folder": p.Folder})
	}
	sort.Strings(names)
	if len(names) == 1 {
		return fmt.Sprintf("%s agora tem uma pasta neste computador: envguard run usa os arquivos do projeto ali.", names[0]), nil
	}
	return fmt.Sprintf("%d projetos agora têm pasta neste computador: envguard run usa os arquivos de cada um ali.", len(names)), nil
}
