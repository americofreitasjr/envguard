package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Desinstalar with "Tirar também o acesso deste computador do cofre" is one
// request (doc 06 §34.1, decisão 76): the uninstall and the removal of this
// computer's key from the vault files are approved together, always with a
// full authentication. Order: the key leaves the files, the computer's name
// leaves computadores.json, both go to the repository, and only then is
// anything removed. If the sending fails, the removal here is undone (§34.2,
// decisão 77).

// revokePlan is what taking this computer's access changes: the vault files
// that open with its key, with their new key lists.
type revokePlan struct {
	repo  *vault.Repo
	dev   *keystore.Device
	pub   string
	plans []recipientPlan
}

func (p *revokePlan) paths() []string {
	out := make([]string, len(p.plans))
	for i, pl := range p.plans {
		out[i] = pl.path
	}
	return out
}

// planRevoke reads the vault files that open with this computer's key. Nil
// when none does and computadores.json no longer names it (the access was
// already taken): the uninstall is then a request of its own. With no file
// but the name still there, the plan only takes the name out (doc 06 §34.1).
// lose is the WSL that leaves with its Windows, which already checked that
// another key opens the vault.
func (a *App) planRevoke(dev *keystore.Device, lose bool) (*revokePlan, error) {
	repo := a.vaultRepo(dev)
	pub := dev.Recipient()
	p := &revokePlan{repo: repo, dev: dev, pub: pub}
	for _, rel := range repo.Files() {
		path := filepath.Join(repo.Dir, filepath.FromSlash(rel))
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New(readErr(path, err))
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			return nil, fmt.Errorf("não foi possível ler %s: %v", a.labelOf(path), err)
		}
		var keep []string
		has := false
		for _, r := range enc.Recipients {
			if r == pub {
				has = true
				continue
			}
			keep = append(keep, r)
		}
		if !has {
			continue
		}
		if len(keep) == 0 {
			return nil, fmt.Errorf("%s só abre com a chave deste computador; dê acesso a outro computador ou crie a chave de recuperação antes de tirar o acesso daqui", a.labelOf(path))
		}
		if err := a.checkDoors(dev, keep); err != nil {
			return nil, fmt.Errorf("%s: %w", a.labelOf(path), err)
		}
		p.plans = append(p.plans, recipientPlan{path: path, data: data, newList: keep})
	}
	if len(p.plans) > 0 && !lose && a.lastDoor(dev) {
		return nil, errLastDoor
	}
	if len(p.plans) == 0 && loadComputerNames(repo.Dir)[pub] == "" {
		return nil, nil
	}
	return p, nil
}

// labelOf is how a vault file is named for the person: "Projeto · arquivo",
// never the vault's folder.
func (a *App) labelOf(path string) string {
	if l := a.pathLabel(path); l != "" {
		return l
	}
	return filepath.Base(path)
}

// revokeOutcome is how the removal of the access ended.
type revokeOutcome int

const (
	revokeSent     revokeOutcome = iota // in the repository: the uninstall goes on
	revokeKept                          // the send failed, but the repository has it
	revokeReverted                      // not in the repository: undone here
	revokeStuck                         // not in the repository, and another commit came in between
)

// Messages of §34.2.
const (
	msgRevokeKept     = "O acesso deste computador foi tirado, mas o EnvGuard não foi removido; desinstale de novo para terminar."
	msgRevokeReverted = "O acesso deste computador não foi tirado e nada foi removido: o repositório do cofre não respondeu. Confira a conexão e desinstale de novo."
	msgRevokeStuck    = "O EnvGuard não foi removido, e a retirada do acesso deste computador ficou só neste computador: o repositório do cofre não respondeu, e outra alteração entrou no cofre no meio, por isso nada foi desfeito. Confira a conexão, use Sincronizar no Cofre e desinstale de novo."
)

// revokeAndSend takes the key out of the files and the name out of
// computadores.json, commits and sends, all in the git queue (doc 06 §25.8):
// the HEAD of the vault is kept first, and a sending that fails either keeps
// the removal (the repository has it) or goes back to that HEAD, only when
// every commit since then is the removal's own or a sync's join.
func (a *App) revokeAndSend(id age.Identity, rv *revokePlan, req *request.Request, log *audit.Log) (revokeOutcome, error) {
	var out revokeOutcome
	var err error
	a.inGit(func(b *App) { out, err = b.revokeInGit(id, rv, req, log) })
	return out, err
}

func (a *App) revokeInGit(id age.Identity, rv *revokePlan, req *request.Request, log *audit.Log) (revokeOutcome, error) {
	repo := rv.repo
	unlock := a.lockVault()
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	if q := a.send; q != nil && q.wake != nil {
		// What the pages wrote and still waits for its commit goes before the
		// HEAD kept: going back never takes it.
		q.commitAll(repo, q.take(func(e gitEvent) bool { return e.kind == evCommit }))
	}
	base := repo.Head()
	if base == "" {
		return revokeReverted, errors.New("o cofre não tem nenhum commit; nada foi feito")
	}

	// The files as they were approved (G2), encrypted again in memory first.
	outputs := make([][]byte, len(rv.plans))
	for i, pl := range rv.plans {
		cur, err := os.ReadFile(pl.path)
		if err != nil || sha256Hex(cur) != req.Files[i].SHA256 {
			_ = log.Append("denied", req.ID, map[string]any{"reason": "arquivo alterado após a aprovação", "file": pl.path})
			return revokeReverted, fmt.Errorf("%s foi alterado após a aprovação; nada foi feito", a.labelOf(pl.path))
		}
		enc, err := envfile.ParseEnc(cur)
		if err != nil {
			return revokeReverted, fmt.Errorf("não foi possível ler %s: %v", a.labelOf(pl.path), err)
		}
		if err := a.reencryptTo(rv.dev, enc, id, pl.newList); err != nil {
			_ = log.Append("error", req.ID, map[string]any{"error": "não foi possível decifrar", "file": pl.path})
			return revokeReverted, fmt.Errorf("não foi possível decifrar %s com esta chave; nada foi feito", a.labelOf(pl.path))
		}
		outputs[i] = enc.MarshalEnc()
	}
	paths := rv.paths()
	if len(paths) > 0 {
		if err := log.Append("reencrypted", req.ID, map[string]any{"files": paths, "action": "remove", "recipient": rv.pub}); err != nil {
			return revokeReverted, fmt.Errorf("não foi possível gravar a auditoria (%v); nada foi feito", err)
		}
	}
	var ours []string
	namesPath := filepath.Join(repo.Dir, computersFile)
	var namesWas []byte // computadores.json before the name left it
	undo := func(cause error) (revokeOutcome, error) {
		// A write or a commit that failed: the files go back to how they were
		// approved, by the commit kept when there is one of ours.
		if len(ours) > 0 {
			_ = repo.ResetTo(base)
		}
		for _, pl := range rv.plans {
			_ = writeFileAtomic(pl.path, pl.data, 0o644)
		}
		if namesWas != nil {
			_ = writeFileAtomic(namesPath, namesWas, 0o644)
		}
		_ = log.Append("reverted", req.ID, map[string]any{"files": paths, "error": cause.Error()})
		return revokeReverted, fmt.Errorf("o acesso deste computador não foi tirado e nada foi removido (%v)", cause)
	}
	for i, pl := range rv.plans {
		if err := writeFileAtomic(pl.path, outputs[i], 0o644); err != nil {
			return undo(err)
		}
	}
	if len(paths) > 0 {
		msg := "recipients-remove " + fmt.Sprint(len(paths)) + " arquivos"
		if rel, ok := repo.Contains(paths[0]); ok && len(paths) == 1 {
			msg = "recipients-remove " + rel
		}
		if err := repo.Commit(msg, paths); err != nil {
			return undo(err)
		}
		ours = append(ours, repo.Head())
	}
	if names := loadComputerNames(repo.Dir); names[rv.pub] != "" {
		was, err := os.ReadFile(namesPath)
		if err != nil {
			return undo(err)
		}
		namesWas = was
		delete(names, rv.pub)
		if s, ok := signNote(rv.dev, doorNote{Act: noteClose, Key: rv.pub, At: time.Now().UnixMilli()}); ok {
			names[doorEntry+rv.pub] = s // the others stop trusting this key
		}
		data, _ := json.MarshalIndent(names, "", "  ")
		if err := writeFileAtomic(namesPath, append(data, '\n'), 0o644); err != nil {
			return undo(err)
		}
		if err := repo.Commit("computadores", []string{computersFile}); err != nil {
			return undo(err)
		}
		ours = append(ours, repo.Head())
	}
	if len(ours) == 0 {
		return revokeSent, nil // nothing of this computer was left to take
	}
	unlock()
	locked = false

	// The network, without the lock of the pages.
	ctx, cancel := context.WithTimeout(context.Background(), 2*vault.GitTimeout)
	defer cancel()
	res, serr := repo.Sync(ctx)
	a.regInvalidate()
	if serr == nil && res.PushErr != nil {
		serr = res.PushErr
	}
	if serr == nil && repo.Status().Pending > 0 {
		serr = errors.New("ainda há alterações não enviadas")
	}
	if serr == nil {
		return revokeSent, nil
	}
	cause := plainGitError(serr)

	// The answer may have been lost after the repository took it: ask again.
	fctx, fcancel := context.WithTimeout(context.Background(), vault.GitTimeout)
	_, ferr := repo.Fetch(fctx)
	fcancel()
	if ferr == nil && repo.RemoteHas(ours[0]) {
		_ = log.Append("error", req.ID, map[string]any{"error": "o envio falhou, mas o repositório do cofre já tem a retirada; o EnvGuard não foi removido"})
		return revokeKept, errors.New(msgRevokeKept)
	}

	unlock = a.lockVault()
	locked = true
	line, lerr := repo.LineSince(base)
	mine := map[string]bool{}
	for _, c := range ours {
		mine[c] = true
	}
	foreign := lerr != nil
	for _, c := range line {
		if !mine[c.SHA] && !c.Merge {
			foreign = true
		}
	}
	if foreign {
		_ = log.Append("error", req.ID, map[string]any{"error": "o envio falhou e outra alteração entrou no cofre no meio; a retirada não foi desfeita"})
		return revokeStuck, errors.New(msgRevokeStuck)
	}
	if err := repo.ResetTo(base); err != nil {
		_ = log.Append("error", req.ID, map[string]any{"error": err.Error()})
		return revokeStuck, errors.New(msgRevokeStuck)
	}
	_ = log.Append("reverted", req.ID, map[string]any{"files": paths, "error": cause.Error()})
	return revokeReverted, errors.New(msgRevokeReverted)
}
