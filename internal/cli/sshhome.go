package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"golang.org/x/crypto/ssh"
)

// Segredos → Chaves SSH (doc 06 §41.6): what the page shows and does.

// sshActions wires the page.
func (a *App) sshActions() *homepage.SSHActions {
	win := func(w *homepage.Window, failed string, fn func(b *App) int) (string, error) {
		return a.withHomeWindow(w, "", failed, fn)
	}
	return &homepage.SSHActions{
		View: a.sshView,
		Create: func(name string) (string, error) {
			p, err := sshkeys.Generate()
			if err != nil {
				return "", errors.New("não foi possível criar a chave")
			}
			if _, err := a.sshAddKey(p, name, false); err != nil {
				return "", err
			}
			return "Chave " + registry.CleanName(name) + " criada. Agora adicione o servidor onde ela vai entrar.", nil
		},
		Bring:       a.sshBring,
		CheckServer: a.sshCheckServer,
		SaveServer:  a.sshSaveServer,
		DropServer:  a.sshDropServer,
		CheckHost:   a.sshCheckSaved,
		AcceptHost: func(w *homepage.Window, id, hk string) (string, error) {
			return win(w, "a nova identificação não foi aceita", func(b *App) int { return b.sshAcceptHost(id, hk) })
		},
		Test: func(w *homepage.Window, id string) (string, error) {
			return win(w, "a conexão não foi testada", func(b *App) int { return b.sshTest(id) })
		},
		Install: func(w *homepage.Window, id, neu, old, pass string) (string, error) {
			return win(w, "a chave não foi instalada", func(b *App) int { return b.sshInstall(id, neu, old, pass) })
		},
		RemoveOld: func(w *homepage.Window, id string) (string, error) {
			return win(w, "a chave antiga não foi tirada", func(b *App) int { return b.sshRemoveOld(id) })
		},
		Delete: func(w *homepage.Window, key string) (string, error) {
			return win(w, "a chave não foi excluída", func(b *App) int { return b.sshDelete(key) })
		},
		DeleteFile: a.sshDeleteFile,
	}
}

func (a *App) sshView() homepage.SSHView {
	var v homepage.SSHView
	copies, local := localCopies()
	byPublic := map[string]string{}
	st, me, err := a.sshStore()
	if err != nil {
		v.Error = err.Error()
		return v
	}
	dev := a.loadDeviceQuiet()
	hist := a.sshHistory()
	server := func(id string) homepage.SSHServer {
		s := st.Servers[id]
		out := homepage.SSHServer{ID: id, Name: s.Name, Addr: s.Addr, Port: s.Port, User: s.User, Key: s.Key, Fingerprint: sshkeys.Fingerprint(s.HostKey)}
		switch t, by := st.ServerTrust(id, me); t {
		case sshkeys.Untrusted:
			out.Bad = true
		case sshkeys.Foreign:
			out.From = a.computerName(by)
		}
		k := st.Keys[s.Key]
		if k != nil && hist.okAt[id] == k.Public {
			out.Tested = true
		}
		if p := hist.pending[id]; p != nil && st.Keys[p.NewID] != nil {
			if p.Tested {
				if k != nil && k.Public != p.OldPublic {
					out.OldName = p.OldName
				}
			} else {
				out.NewID, out.NewName = p.NewID, st.Keys[p.NewID].Name
			}
		}
		return out
	}
	for _, id := range st.KeyIDs() {
		k := st.Keys[id]
		byPublic[k.Public] = k.Name
		enc := filepath.Join(a.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
		out := homepage.SSHKey{ID: id, Name: k.Name, Type: sshkeys.TypeName(k.Public), Public: k.Public, Fingerprint: sshkeys.Fingerprint(k.Public),
			Brought: k.Brought, EncPath: enc, NoAccess: dev == nil || !hasRecipient(enc, dev.Recipient())}
		switch t, by := st.KeyTrust(id, me); t {
		case sshkeys.Untrusted:
			out.Bad = true
		case sshkeys.Foreign:
			out.From = a.computerName(by)
		}
		if c, ok := copies[k.Public]; ok {
			out.File, out.CanDelete = c.Name, hist.tested[k.Public]
			if !out.CanDelete {
				out.WhyNot = "Teste a conexão com um servidor antes de apagar o arquivo."
			}
		}
		for _, sid := range st.ServerIDs(id) {
			out.Servers = append(out.Servers, server(sid))
		}
		v.Keys = append(v.Keys, out)
	}
	for _, sid := range st.ServerIDs("") {
		if st.Keys[st.Servers[sid].Key] == nil {
			v.Lost = append(v.Lost, server(sid))
		}
	}
	for _, k := range local {
		v.Local = append(v.Local, homepage.SSHLocal{Name: k.Name, Encrypted: k.Encrypted, InVault: byPublic[k.Public]})
	}
	for _, g := range sshkeys.ReadConfig(sshkeys.UserDir()).Suggestions() {
		s := homepage.SSHSuggestion{Name: g.Name, Addr: g.Addr, User: g.User, Port: g.Port}
		if g.IdentityFile != "" {
			s.Key = filepath.Base(g.IdentityFile)
		}
		v.Suggest = append(v.Suggest, s)
	}
	return v
}

// sshLocal opens a private key of ~/.ssh by its name in the list.
func sshLocal(name, passphrase string) (*sshkeys.Private, error) {
	for _, k := range sshkeys.LocalKeys(sshkeys.UserDir()) {
		if k.Name != name {
			continue
		}
		data, err := sshkeys.ReadKeyFile(k.Path)
		if err != nil {
			return nil, err
		}
		defer clear(data)
		return sshkeys.ParsePrivate(data, []byte(passphrase))
	}
	return nil, errors.New("escolha uma das chaves da lista")
}

func (a *App) sshBring(file, passphrase, name string) (string, error) {
	p, err := sshLocal(file, passphrase)
	if err != nil {
		return "", err
	}
	if registry.CleanName(name) == "" {
		name = file
	}
	if _, err := a.sshAddKey(p, name, true); err != nil {
		return "", err
	}
	return "Chave " + registry.CleanName(name) + " guardada no cofre. O arquivo " + file + " continua na pasta .ssh: depois de testar uma conexão, você pode apagá-lo aqui.", nil
}

// ---------------------------------------------------------------- servers

func (a *App) sshCheckForm(f homepage.SSHForm) (*sshkeys.Server, error) {
	v := &sshkeys.Server{Name: f.Name, Addr: f.Addr, Port: f.Port, User: f.User, Key: f.Key}
	if err := sshkeys.CheckServer(v); err != nil {
		return nil, err
	}
	st, me, err := a.sshStore()
	if err != nil {
		return nil, err
	}
	if t, _ := st.KeyTrust(f.Key, me); t == sshkeys.Untrusted {
		return nil, errors.New("esta chave não está mais no cofre")
	}
	if f.ID != "" {
		if t, _ := st.ServerTrust(f.ID, me); t == sshkeys.Untrusted {
			return nil, errors.New("os dados deste servidor foram alterados fora do EnvGuard; exclua e cadastre de novo")
		}
	}
	for id, o := range st.Servers {
		if id != f.ID && strings.EqualFold(o.Name, f.Name) {
			return nil, fmt.Errorf("já existe um servidor com o nome %s", f.Name)
		}
	}
	return v, nil
}

// sshCheckServer reads the server's identity, without a login, and compares
// it with what this computer knows (§41.3).
func (a *App) sshCheckServer(f homepage.SSHForm) (homepage.SSHCheck, error) {
	var c homepage.SSHCheck
	if _, err := a.sshCheckForm(f); err != nil {
		return c, err
	}
	ctx := context.Background()
	key, err := sshkeys.Probe(ctx, f.Addr, f.Port)
	if err != nil {
		return c, err
	}
	key, known := sshkeys.CheckKnown(ctx, sshkeys.UserDir(), f.Addr, f.Port, key)
	if known == sshkeys.KnownOther {
		return c, errors.New("a identificação deste servidor é diferente da que este computador já conhece (known_hosts); ele não foi salvo. Se o servidor foi reinstalado, atualize o known_hosts antes")
	}
	f.HostKey = sshkeys.PublicLine(key)
	return homepage.SSHCheck{SSHForm: f, Fingerprint: ssh.FingerprintSHA256(key), Known: known == sshkeys.KnownSame}, nil
}

func (a *App) sshSaveServer(f homepage.SSHForm) (string, error) {
	v, err := a.sshCheckForm(f)
	if err != nil {
		return "", err
	}
	shown, err := validHostKey(f.HostKey)
	if err != nil {
		return "", err
	}
	now, err := sshkeys.ProbeType(context.Background(), f.Addr, f.Port, shown)
	if err != nil {
		return "", err
	}
	if sshkeys.PublicLine(now) != sshkeys.PublicLine(shown) {
		return "", errors.New("a identificação do servidor mudou enquanto você conferia; nada foi salvo")
	}
	v.HostKey = sshkeys.PublicLine(shown)
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	id := f.ID
	if id == "" {
		id = registry.NewID()
	}
	err = a.sshUpdate(dev, "ssh: servidor", nil, func(st *sshkeys.Store, me registry.Signer) error {
		if f.ID != "" && st.Servers[f.ID] == nil {
			return errors.New("este servidor não está mais na lista")
		}
		// A new address keeps the identity only when it is the same server:
		// changing the identity of a saved server asks an approval.
		if old := st.Servers[id]; old != nil && old.HostKey != v.HostKey && old.Addr == v.Addr && old.Port == v.Port {
			return errHostChanged(v.Name)
		}
		if err := a.sshAudit("", "ssh_server", map[string]any{"server": v.Name, "server_id": id, "address": fmt.Sprintf("%s:%d", v.Addr, v.Port),
			"ssh_user": v.User, "key_id": v.Key, "ssh_key": st.Keys[v.Key].Name, "host_key": ssh.FingerprintSHA256(shown)}); err != nil {
			return fmt.Errorf("%v; nada foi salvo", err)
		}
		st.Servers[id] = v
		st.SignServer(id, me)
		return nil
	})
	if err != nil {
		return "", err
	}
	return "Servidor " + v.Name + " salvo. Se ele ainda não tem esta chave, use Instalar no servidor; depois, Testar a conexão.", nil
}

func (a *App) sshDropServer(id string) (string, error) {
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	name := ""
	err = a.sshUpdate(dev, "ssh: servidor removido", nil, func(st *sshkeys.Store, _ registry.Signer) error {
		v := st.Servers[id]
		if v == nil {
			return errors.New("este servidor não está mais na lista")
		}
		name = v.Name
		if err := a.sshAudit("", "ssh_server_removed", map[string]any{"server": name, "server_id": id}); err != nil {
			return fmt.Errorf("%v; nada mudou", err)
		}
		delete(st.Servers, id)
		return nil
	})
	if err != nil {
		return "", err
	}
	return "Servidor " + name + " removido da lista. Nada mudou no servidor.", nil
}

// sshLoad is a saved server ready to use.
func (a *App) sshLoad(id string) (*sshServer, error) {
	st, me, err := a.sshStore()
	if err != nil {
		return nil, err
	}
	return a.sshResolve(st, me, id)
}

func (a *App) sshCheckSaved(id string) (homepage.SSHCheck, error) {
	var c homepage.SSHCheck
	v, err := a.sshLoad(id)
	if err != nil {
		return c, err
	}
	now, err := sshkeys.ProbeType(context.Background(), v.Server.Addr, v.Server.Port, v.Host)
	if err != nil {
		return c, err
	}
	c.SSHForm = homepage.SSHForm{ID: id, Key: v.Server.Key, Name: v.Server.Name, Addr: v.Server.Addr, User: v.Server.User, Port: v.Server.Port, HostKey: sshkeys.PublicLine(now)}
	c.Fingerprint = ssh.FingerprintSHA256(now)
	if sshkeys.PublicLine(now) == sshkeys.PublicLine(v.Host) {
		c.Saved = true
	} else {
		c.Old = ssh.FingerprintSHA256(v.Host)
	}
	return c, nil
}

// ---------------------------------------------------------------- approved

// sshFail prints an error of an action of the page.
func (a *App) sshFail(err error) int {
	fmt.Fprintf(a.stderr(), "erro: %v\n", err)
	return 1
}

// sshAuthorized asks the approval of an operation and runs fn with the
// request; fn writes its own event.
func (a *App) sshAuthorized(op string, files, argv []string, info *request.SSH, fn func(req *request.Request) (string, error)) int {
	req, err := a.sshRequest(op, files, argv, info)
	if err != nil {
		return a.sshFail(err)
	}
	return a.sshRelease(req, fn)
}

func (a *App) sshAcceptHost(id, hostKey string) int {
	v, err := a.sshLoad(id)
	if err != nil {
		return a.sshFail(err)
	}
	neu, err := validHostKey(hostKey)
	if err != nil {
		return a.sshFail(err)
	}
	info := v.info()
	info.Key, info.KeyFP, info.NewHostKey = "", "", ssh.FingerprintSHA256(neu)
	return a.sshAuthorized("ssh-host", nil, []string{"ssh", "identificacao", v.Server.Name}, info, func(req *request.Request) (string, error) {
		dev, err := a.homeDevice()
		if err != nil {
			return "", err
		}
		err = a.sshUpdate(dev, "ssh: nova identificação", nil, func(st *sshkeys.Store, me registry.Signer) error {
			cur, err := a.sshResolve(st, me, id)
			if err != nil {
				return err
			}
			if cur.Server.HostKey != v.Server.HostKey || cur.Server.Addr != v.Server.Addr || cur.Server.Port != v.Server.Port || cur.Server.User != v.Server.User {
				return errors.New("os dados do servidor mudaram depois da aprovação; nada foi salvo")
			}
			if err := a.sshAudit(req.ID, "ssh_host", map[string]any{"server": v.Server.Name, "server_id": id, "host_key": info.HostKey, "new_host_key": info.NewHostKey}); err != nil {
				return err
			}
			st.Servers[id].HostKey = sshkeys.PublicLine(neu)
			st.SignServer(id, me)
			return nil
		})
		return "Nova identificação de " + v.Server.Name + " salva.", err
	})
}

// sshTest enters the server with its key; with a key just installed, tries
// that one and, if it works, makes it the server's key (§41.2.1).
func (a *App) sshTest(id string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	v, err := a.sshResolve(st, me, id)
	if err != nil {
		return a.sshFail(err)
	}
	keyID, swap := v.Server.Key, false
	if p := a.sshHistory().pending[id]; p != nil && !p.Tested && p.NewID != keyID {
		if t, _ := st.KeyTrust(p.NewID, me); t != sshkeys.Untrusted {
			keyID, swap, v.Key = p.NewID, true, *st.Keys[p.NewID]
		}
	}
	file, err := a.sshEnc(dev, keyID, v.Key.Name)
	if err == nil {
		err = a.sshCheckHost(a.baseCtx(), v)
	}
	if err != nil {
		return a.sshFail(err)
	}
	return a.sshAuthorized("ssh-test", []string{file}, []string{"ssh", "testar", v.Server.Name}, v.info(), func(req *request.Request) (string, error) {
		key, err := a.sshOpenKey(dev, file, req.Files[0].SHA256, v.Key.Public)
		if err != nil {
			return "", err
		}
		defer key.Wipe()
		fields := map[string]any{"server": v.Server.Name, "server_id": id, "ssh_key": v.Key.Name, "key_id": keyID, "public": v.Key.Public, "ok": true}
		c, err := sshkeys.Login(a.baseCtx(), v.target(), key)
		if err != nil {
			fields["ok"] = false
			_ = a.sshAudit(req.ID, "ssh_tested", fields)
			if errors.Is(err, sshkeys.ErrLogin) {
				return "", fmt.Errorf("%s respondeu, mas não aceitou a chave %s para o usuário %s. Use Instalar no servidor ou copie a chave pública para lá", v.Server.Name, v.Key.Name, v.Server.User)
			}
			return "", err
		}
		_ = c.Close()
		if err := a.sshAudit(req.ID, "ssh_tested", fields); err != nil {
			return "", err
		}
		if !swap {
			a.sshAdopt(dev, v)
			return "Conectou em " + v.Server.Name + " como " + v.Server.User + ". No terminal: " + instance.Command() + " ssh " + v.Server.Name, nil
		}
		err = a.sshUpdate(dev, "ssh: chave do servidor", nil, func(st *sshkeys.Store, me registry.Signer) error {
			cur, err := a.sshResolve(st, me, id)
			if err != nil {
				return err
			}
			if cur.Server.Addr != v.Server.Addr || cur.Server.HostKey != v.Server.HostKey || cur.Server.Port != v.Server.Port || cur.Server.User != v.Server.User {
				return errors.New("os dados do servidor mudaram depois da aprovação")
			}
			st.Servers[id].Key = keyID
			st.SignServer(id, me)
			st.AdoptServer(id, me) // the key too, approved here
			return nil
		})
		return "Conectou em " + v.Server.Name + " com a chave " + v.Key.Name + ", que passa a ser a deste servidor. Se quiser, tire a antiga de lá.", err
	})
}

// sshInstall enters with the old key and adds the public part of newKey.
func (a *App) sshInstall(id, newKey, old, passphrase string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	v, err := a.sshResolve(st, me, id)
	if err != nil {
		return a.sshFail(err)
	}
	if newKey == "" {
		newKey = v.Server.Key
	}
	neu := st.Keys[newKey]
	if t, _ := st.KeyTrust(newKey, me); neu == nil || t == sshkeys.Untrusted {
		return a.sshFail(errors.New("a chave a instalar não está no cofre"))
	}
	neuPub, err := sshkeys.ParsePublic(neu.Public)
	if err != nil {
		return a.sshFail(err)
	}
	// The old key: from the vault, opened only after the approval, or from
	// ~/.ssh, whose password is checked before asking.
	info := v.info()
	info.Key, info.KeyFP = neu.Name, sshkeys.Fingerprint(neu.Public)
	var files []string
	var local *sshkeys.Private
	oldPublic := ""
	if oid, ok := strings.CutPrefix(old, "cofre:"); ok {
		k := st.Keys[oid]
		if t, _ := st.KeyTrust(oid, me); k == nil || t == sshkeys.Untrusted {
			return a.sshFail(errors.New("a chave de hoje não está no cofre"))
		}
		f, err := a.sshEnc(dev, oid, k.Name)
		if err != nil {
			return a.sshFail(err)
		}
		files, oldPublic, info.OldKey = []string{f}, k.Public, k.Name
	} else {
		name := strings.TrimPrefix(old, "arquivo:")
		if local, err = sshLocal(name, passphrase); err != nil {
			return a.sshFail(err)
		}
		defer local.Wipe()
		oldPublic, info.OldKey = local.Public(), name
	}
	info.OldKeyFP = sshkeys.Fingerprint(oldPublic)
	if oldPublic == neu.Public {
		return a.sshFail(errors.New("a chave de hoje e a que vai ser instalada são a mesma; use Testar a conexão"))
	}
	if err := a.sshCheckHost(a.baseCtx(), v); err != nil {
		return a.sshFail(err)
	}
	return a.sshAuthorized("ssh-install", files, []string{"ssh", "instalar", v.Server.Name}, info, func(req *request.Request) (string, error) {
		key := local
		if key == nil {
			if key, err = a.sshOpenKey(dev, files[0], req.Files[0].SHA256, oldPublic); err != nil {
				return "", err
			}
			defer key.Wipe()
		}
		c, err := sshkeys.Login(a.baseCtx(), v.target(), key)
		if errors.Is(err, sshkeys.ErrLogin) {
			return "", fmt.Errorf("%s não aceitou a chave %s para o usuário %s; nada mudou lá", v.Server.Name, info.OldKey, v.Server.User)
		}
		if err != nil {
			return "", err
		}
		defer c.Close()
		already, err := sshkeys.InstallKey(a.baseCtx(), c, neuPub)
		if err != nil {
			return "", err
		}
		if err := a.sshAudit(req.ID, "ssh_installed", map[string]any{"server": v.Server.Name, "server_id": id, "ssh_key": neu.Name, "key_id": newKey,
			"old_key": info.OldKey, "old_public": oldPublic}); err != nil {
			return "", err
		}
		if already {
			return "A chave " + neu.Name + " já estava em " + v.Server.Name + ". Agora use Testar a conexão.", nil
		}
		return "Chave " + neu.Name + " instalada em " + v.Server.Name + ". A antiga continua valendo. Agora use Testar a conexão.", nil
	})
}

// sshRemoveOld takes the old key off the server, entering with the new one,
// already tested (T255).
func (a *App) sshRemoveOld(id string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	v, err := a.sshLoad(id)
	if err != nil {
		return a.sshFail(err)
	}
	p := a.sshHistory().pending[id]
	if p == nil || !p.Tested || p.NewID != v.Server.Key || p.OldPublic == v.Key.Public {
		return a.sshFail(errors.New("teste a conexão com a chave nova antes de tirar a antiga"))
	}
	oldPub, err := sshkeys.ParsePublic(p.OldPublic)
	if err != nil {
		return a.sshFail(err)
	}
	curPub, _ := sshkeys.ParsePublic(v.Key.Public)
	file, err := a.sshEnc(dev, v.Server.Key, v.Key.Name)
	if err == nil {
		err = a.sshCheckHost(a.baseCtx(), v)
	}
	if err != nil {
		return a.sshFail(err)
	}
	info := v.info()
	info.OldKey, info.OldKeyFP = p.OldName, sshkeys.Fingerprint(p.OldPublic)
	return a.sshAuthorized("ssh-remove-old", []string{file}, []string{"ssh", "tirar-antiga", v.Server.Name}, info, func(req *request.Request) (string, error) {
		key, err := a.sshOpenKey(dev, file, req.Files[0].SHA256, v.Key.Public)
		if err != nil {
			return "", err
		}
		defer key.Wipe()
		c, err := sshkeys.Login(a.baseCtx(), v.target(), key)
		if err != nil {
			return "", fmt.Errorf("%v; a chave antiga não foi tirada", err)
		}
		defer c.Close()
		if _, err := sshkeys.RemoveKey(a.baseCtx(), c, oldPub, curPub); err != nil {
			return "", err
		}
		if err := a.sshAudit(req.ID, "ssh_old_removed", map[string]any{"server": v.Server.Name, "server_id": id, "ssh_key": v.Key.Name, "old_key": p.OldName}); err != nil {
			return "", err
		}
		return "A chave " + p.OldName + " não entra mais em " + v.Server.Name + ".", nil
	})
}

// sshDelete deletes a key and the servers that only it opened.
func (a *App) sshDelete(keyID string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, _, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	k := st.Keys[keyID]
	if k == nil {
		return a.sshFail(errors.New("esta chave não está mais no cofre"))
	}
	rel := sshkeys.EncFile(keyID)
	file := filepath.Join(a.vaultDir(), filepath.FromSlash(rel))
	var files []string
	if _, err := os.Stat(file); err == nil {
		files = []string{file}
	}
	info := &request.SSH{Key: k.Name, KeyFP: sshkeys.Fingerprint(k.Public), Servers: sortedNames(st, st.ServerIDs(keyID))}
	return a.sshAuthorized("ssh-delete", files, []string{"ssh", "excluir", k.Name}, info, func(req *request.Request) (string, error) {
		err := a.sshUpdate(dev, "ssh: chave excluída", files2rels(files, rel), func(st *sshkeys.Store, _ registry.Signer) error {
			ids := st.ServerIDs(keyID)
			if strings.Join(sortedNames(st, ids), "\n") != strings.Join(info.Servers, "\n") {
				return errors.New("os servidores desta chave mudaram depois da aprovação; nada foi excluído")
			}
			if err := a.sshAudit(req.ID, "ssh_deleted", map[string]any{"ssh_key": k.Name, "key_id": keyID, "servers": info.Servers}); err != nil {
				return fmt.Errorf("%v; nada foi excluído", err)
			}
			if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("não foi possível excluir a chave: %v", err)
			}
			delete(st.Keys, keyID)
			for _, id := range ids {
				delete(st.Servers, id)
			}
			return nil
		})
		return "Chave " + k.Name + " excluída do cofre. Ela continua valendo nos servidores até ser tirada de lá.", err
	})
}

func files2rels(files []string, rel string) []string {
	if len(files) == 0 {
		return nil
	}
	return []string{rel}
}
