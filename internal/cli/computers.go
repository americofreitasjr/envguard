package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Computers with access (doc 06 §7-2, option a): names live in the vault, in
// computadores.json (public key → name). No secret; it changes only inside an
// approved operation (dar acesso, tirar acesso) or in this computer's setup.
const computersFile = vault.NamesFile

// recoveryEntry is the key of computadores.json that holds the public key of
// the recovery key, so every computer knows it is not a computer (achados A2
// e A3 do manual). Computer keys start with age1, so it never collides.
const recoveryEntry = "recuperacao"

func loadComputerNames(vaultDir string) map[string]string {
	names := map[string]string{}
	data, err := os.ReadFile(filepath.Join(vaultDir, computersFile))
	if err == nil {
		_ = json.Unmarshal(data, &names)
	}
	return names
}

// isComputerKey: pub is the key of a computer named in the vault, not its
// recovery key (doc 06 §33.6).
func isComputerKey(vaultDir, pub string) bool {
	if pub == "" || pub == vaultRecovery(vaultDir) {
		return false
	}
	_, ok := loadComputerNames(vaultDir)[pub]
	return ok
}

// vaultRecovery is the recovery key the vault records, or "".
func vaultRecovery(vaultDir string) string {
	if r := loadComputerNames(vaultDir)[recoveryEntry]; strings.HasPrefix(r, "age1") {
		return r
	}
	return ""
}

// setComputerName writes (or, with an empty name, removes) one name and commits.
func (a *App) setComputerName(repo *vault.Repo, pub, name string) {
	a.updateNames(repo, func(names map[string]string) {
		name = cleanComputerName(name)
		if name == "" {
			delete(names, pub)
		} else {
			names[pub] = name
		}
	})
}

// setVaultRecovery records the recovery key in the vault (empty: nothing).
func (a *App) setVaultRecovery(repo *vault.Repo, pub string) {
	if pub == "" || vaultRecovery(repo.Dir) == pub {
		return
	}
	a.updateNames(repo, func(names map[string]string) { names[recoveryEntry] = pub })
}

// updateNames changes computadores.json, commits and pushes.
func (a *App) updateNames(repo *vault.Repo, change func(map[string]string)) {
	names := loadComputerNames(repo.Dir)
	change(names)
	data, _ := json.MarshalIndent(names, "", "  ")
	p := filepath.Join(repo.Dir, computersFile)
	if err := writeFileAtomic(p, append(data, '\n'), 0o644); err != nil {
		fmt.Fprintf(a.stderr(), "aviso: não foi possível gravar o nome do computador: %v\n", err)
		return
	}
	if a.send != nil {
		a.send.commit("computadores", computersFile) // doc 06 §25.8
		return
	}
	if err := repo.Commit("computadores", []string{computersFile}); err == nil {
		_ = repo.PushQuiet()
	}
}

func cleanComputerName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return s
}

// computers lists the keys that open vault files, with their names. The
// recovery keys are not computers and are left out.
func computers(repo *vault.Repo, files []string, self string, recovery ...string) []homepage.Computer {
	names := loadComputerNames(repo.Dir)
	count := map[string]int{}
	for _, f := range files {
		enc, err := encKeys(filepath.Join(repo.Dir, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		for _, r := range enc.Recipients {
			count[r]++
		}
	}
	var out []homepage.Computer
	for key, n := range count {
		if key == "" || slices.Contains(recovery, key) {
			continue
		}
		c := homepage.Computer{Key: key, Name: names[key], Files: n, Total: len(files), This: key == self}
		c.Short = key
		if len(key) > 16 {
			c.Short = key[:10] + "…" + key[len(key)-6:]
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].This != out[j].This {
			return out[i].This
		}
		return out[i].Name+out[i].Key < out[j].Name+out[j].Key
	})
	return out
}

// revoke takes a computer's key out of every vault file (recipients remove
// --cofre, approved in the home's window, doc 06 §27.3), then drops its name.
func (h *homeVault) revoke(w *homepage.Window, pub string) (string, error) {
	dev := h.device()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if dev.Annex != nil && !approvedKey(dev, pub) {
		return "", errors.New("resolva no EnvGuard do Windows: o que você decide lá vale aqui")
	}
	// Only the recovery key the person approved is protected from this: a key
	// that the repository calls so may be anyone's (doc 06 §58).
	reads := countWith(h.vaultFiles(), dev.Recipient()) > 0
	if approvedKey(dev, pub) && dev.Config.RecoveryRecipient == pub || !reads && vaultRecovery(h.a.vaultDir()) == pub {
		return "", errRecoveryKey
	}
	if slices.Contains(oldRecoveries(dev), pub) {
		return "", errOldRecovery
	}
	var exposed []string // what the keys that leave could open
	out := []string{pub}
	if !approvedKey(dev, pub) {
		for _, s := range h.a.strangers(dev) {
			if s.Key != pub {
				out = append(out, s.Key)
			}
			for _, f := range s.Files {
				if !slices.Contains(exposed, f) {
					exposed = append(exposed, f)
				}
			}
		}
	}
	if countWith(h.vaultFiles(), pub) == 0 && pub == dev.Config.RecoveryRecipient {
		// Made here before, never confirmed, and it opens nothing yet.
		return h.a.withHomeWindow(w, "Essa chave não recebe mais nada. Crie outra em Configuração → Recuperação.", "a chave não foi tirada", func(b *App) int {
			return b.approveAccess(dev, "recipients-remove", []string{"recipients", "remove", pub}, &request.Access{Leave: b.holders(dev, pub)}, func() error {
				closeDoor(dev, pub, time.Now().UnixMilli())
				dev.Config.RecoveryRecipient, dev.Config.RecoveryFile = "", ""
				return b.saveDoors(dev, pub)
			})
		})
	}
	if countWith(h.vaultFiles(), pub) == 0 {
		return "", errors.New("essa chave não tem acesso ao cofre; nada foi feito")
	}
	ok := "Acesso tirado. Troque também as senhas e chaves na origem."
	if len(exposed) > 0 {
		ok = "Acesso tirado. Essa chave ainda abre as versões antigas: troque na origem as senhas de " + joinAnd(exposed) + ". Confira também quem pode escrever no repositório do cofre: foi por lá, ou por um programa deste computador, que ela entrou."
	}
	return h.a.withHomeWindow(w, ok, "o acesso não foi tirado", func(b *App) int {
		if code := b.cmdRecipients([]string{"remove", pub, "--cofre"}); code != 0 {
			fmt.Fprintln(h.a.stderr(), "EnvGuard: o acesso não foi tirado.")
			return code
		}
		if dev := h.device(); dev != nil {
			repo := h.a.vaultRepo(dev)
			for _, k := range out {
				if names := loadComputerNames(repo.Dir); names[k] != "" {
					h.a.setComputerName(repo, k, "")
				}
			}
			if rec := dev.Config.RecoveryRecipient; rec != "" && slices.Contains(out, rec) {
				// It was never confirmed: this computer has no recovery key.
				dev.Config.RecoveryRecipient, dev.Config.RecoveryFile = "", ""
				_ = keystore.Update(h.a.devicePath(), dev)
			}
		}
		h.a.forgetWSL(pub)
		return 0
	})
}

// removeEntry takes a project out of the vault (doc 06 §13.2-5): approval with
// full authentication, then git rm of its files, one commit and the push. The
// copy in the remote's history stays; the files are only gone from now on.
// The approval comes in the home's window (doc 06 §27.3).
func (h *homeVault) removeEntry(w *homepage.Window, entry string) (string, error) {
	return h.a.withHomeWindow(w, h.a.entryName(entry)+" saiu do cofre.", "o projeto não foi removido do cofre", func(b *App) int {
		return h.removeFrom(b, entry)
	})
}

// entryName is the name of the project kept in entry: the registry's, else
// the last part of the entry (never local/…).
func (a *App) entryName(entry string) string {
	if reg, _, err := a.loadRegistry(); err == nil {
		if id := reg.ByEntry(entry); id != "" {
			return reg.Projects[id].Name
		}
	}
	return path.Base(entry)
}

// entryFiles are the files of a project in the vault.
func entryFiles(repo *vault.Repo, entry string) []string {
	var files []string
	for _, f := range repo.Files() {
		if path.Dir(f) == entry || strings.HasPrefix(f, entry+"/") {
			files = append(files, f)
		}
	}
	return files
}

// empty reports whether the project kept in entry has no file in the vault.
func (h *homeVault) empty(entry string) bool {
	return len(entryFiles(&vault.Repo{Dir: h.a.vaultDir()}, entry)) == 0
}

// removeEmpty takes a project without files out of the list (doc 06 §67). No
// secret goes away, so it asks no approval, like creating or renaming one;
// with any file there, it refuses. The keys and secure files attached stay in
// the vault.
func (h *homeVault) removeEmpty(entry string) (string, error) {
	name := h.a.entryName(entry)
	var removed []string
	err := h.a.regUpdate(nil, "projetos: excluir", func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
		id := reg.ByEntry(entry)
		if id == "" {
			return nil, fmt.Errorf("%s já não está na lista de projetos", name)
		}
		if !h.empty(entry) {
			return nil, fmt.Errorf("%s tem arquivos no cofre; abra Excluir o projeto de novo", name)
		}
		removed = reg.Remove(id, mine)
		return nil, nil
	})
	if err != nil {
		return "", err
	}
	_ = audit.Open(h.a.auditPath()).Append("projects", "", map[string]any{"action": "delete", "project_ids": removed, "project_name": name})
	return name + " saiu da lista de projetos.", nil
}

func (h *homeVault) removeFrom(a *App, entry string) int {
	stderr := a.stderr()
	dev := h.device()
	if dev == nil {
		fmt.Fprintln(stderr, "erro: este computador ainda não foi configurado")
		return 1
	}
	repo := a.vaultRepo(dev)
	files := entryFiles(repo, entry)
	if len(files) == 0 {
		fmt.Fprintf(stderr, "erro: %s não tem mais arquivos no cofre\n", a.entryName(entry))
		return 1
	}
	var full []string
	for _, f := range files {
		full = append(full, filepath.Join(repo.Dir, filepath.FromSlash(f)))
	}
	req, err := a.pageReq(request.NewBatchWith("vault-remove", full, []string{"vault", "remove", entry}, a.reqGit()))
	if err != nil {
		fmt.Fprintf(stderr, "erro ao preparar pedido: %v\n", err)
		return 1
	}
	code := a.authorizeRequest(req, "vault", func() (map[string]any, error) {
		for _, f := range files {
			if err := os.Remove(filepath.Join(repo.Dir, filepath.FromSlash(f))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		if a.send != nil {
			// The git queue commits and sends (doc 06 §25.8).
			a.send.commit("remove "+entry, files...)
		} else {
			if err := repo.Commit("remove "+entry, files); err != nil {
				return nil, err
			}
			_ = repo.PushQuiet()
		}
		// The project leaves the registry too: Projetos, Ligar, Juntar and the
		// folder picker stop showing it (achado 99 da bateria de QA).
		var removed []string
		if err := a.regUpdate(dev, "projetos: remover "+entry, func(reg *registry.Registry, mine *registry.Machine) ([]string, error) {
			if id := reg.ByEntry(entry); id != "" {
				removed = reg.Remove(id, mine)
			}
			return nil, nil
		}); err != nil {
			fmt.Fprintf(stderr, "aviso: os arquivos saíram do cofre, mas o projeto continua na lista de projetos (%v)\n", err)
		}
		fields := map[string]any{"action": "remove", "entry": entry, "files": len(files)}
		if len(removed) > 0 {
			fields["project_ids"] = removed
		}
		return fields, nil
	})
	if code != 0 {
		fmt.Fprintln(stderr, "EnvGuard: o projeto não foi removido do cofre.")
	}
	return code
}

// authorizeRequest asks for a full authentication for req (like a
// configuration change; the approval shows the files it lists) and then runs
// fn, recording the result in the audit.
func (a *App) authorizeRequest(req *request.Request, event string, fn func() (map[string]any, error)) int {
	stderr := a.stderr()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	grant, err := a.releaser(dev.Config).Release(a.baseCtx(), req)
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	fields, err := fn()
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if err := log.Append(event, req.ID, fields); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	return 0
}

// adoptVaultRecovery makes this computer use the recovery key the vault records
// when it has none of its own that opens the vault files: a computer set up
// with "Já uso o EnvGuard em outro computador" (and, before the fix, one with a
// key created in that setup, which opens nothing). A key of its own that opens
// the files is never replaced by what the repository says.
func (a *App) adoptVaultRecovery(dev *keystore.Device) {
	if dev == nil {
		return
	}
	repo := &vault.Repo{Dir: a.vaultDir()}
	vr := vaultRecovery(repo.Dir)
	cur := dev.Config.RecoveryRecipient
	if vr == "" || vr == cur {
		return
	}
	opens := map[string]bool{}
	files := repo.Files()
	for _, f := range files {
		if enc, err := encKeys(filepath.Join(repo.Dir, filepath.FromSlash(f))); err == nil {
			for _, r := range enc.Recipients {
				opens[r] = true
			}
		}
	}
	if len(files) == 0 || (cur != "" && opens[cur]) {
		return
	}
	// computadores.json comes from the repository: the key is taken only if it
	// already opens every vault file, which only the owner's computers can do.
	if !opensAll(repo, vr) {
		return
	}
	// The list of keys of a file can be written by others too, so nothing is
	// encrypted to vr until the person confirms it (doc 06 §58).
	dev.Config.RecoveryRecipient = vr
	_ = keystore.Update(a.devicePath(), dev)
}

// publishRecovery records this computer's recovery key in the vault when the
// vault has none (vaults from before v0.4.1) and the key opens every file, so
// the other computers can take it (achado A2).
func (a *App) publishRecovery(dev *keystore.Device) {
	if dev == nil || !approvedKey(dev, dev.Config.RecoveryRecipient) {
		return
	}
	repo := a.vaultRepo(dev)
	if vaultRecovery(repo.Dir) != "" || !opensAll(repo, dev.Config.RecoveryRecipient) {
		return
	}
	a.setVaultRecovery(repo, dev.Config.RecoveryRecipient)
}

// opensAll reports whether key is a recipient of every vault file (and there
// is at least one).
func opensAll(repo *vault.Repo, key string) bool {
	files := repo.Files()
	if len(files) == 0 {
		return false
	}
	for _, f := range files {
		enc, err := encKeys(filepath.Join(repo.Dir, filepath.FromSlash(f)))
		if err != nil {
			return false
		}
		has := false
		for _, r := range enc.Recipients {
			has = has || r == key
		}
		if !has {
			return false
		}
	}
	return true
}
