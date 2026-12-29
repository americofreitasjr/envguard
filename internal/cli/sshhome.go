package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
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
		Create: func(name string) (string, string, error) {
			p, err := sshkeys.Generate()
			if err != nil {
				return "", "", errors.New("não foi possível criar a chave")
			}
			id, err := a.sshAddKey(p, name, false)
			if err != nil {
				return "", "", err
			}
			return id, "Chave " + registry.CleanName(name) + " criada. Agora adicione o servidor onde ela vai entrar.", nil
		},
		SetProjects: a.sshProjects,
		Bring:       a.sshBring,
		CheckServer: a.sshCheckServer,
		ReadHost: func(w *homepage.Window, f homepage.SSHForm) (c homepage.SSHCheck, msg string, err error) {
			msg, err = win(w, "a identificação não foi lida", func(b *App) int { return b.sshReadHost(f, &c) })
			return c, msg, err
		},
		SaveServer: a.sshSaveServer,
		DropServer: a.sshDropServer,
		CheckHost:  a.sshCheckSaved,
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
		out := homepage.SSHServer{ID: id, Name: s.Name, Addr: s.Addr, Port: s.Port, User: s.User, Key: s.Key, Fingerprint: sshkeys.Fingerprint(s.HostKey),
			Options: sshFormOptions(s.Options)}
		if via := st.Servers[s.Via]; via != nil {
			out.ViaName = registry.CleanName(via.Name)
		}
		if _, err := st.Route(id); err != nil {
			out.Broken = sentence(err.Error())
		}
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
	v.Suggest = sshSuggest(st)
	return v
}

// sshFormOptions are the options as the page shows them.
func sshFormOptions(o sshkeys.Options) homepage.SSHOptions {
	out := homepage.SSHOptions{Via: o.Via, Socks: o.Socks, Alive: o.Alive}
	for _, f := range o.Forwards {
		out.Ports = append(out.Ports, homepage.SSHPort{Local: strconv.Itoa(f.Local), Dest: f.Dest()})
	}
	return out
}

// sshSuggest are the servers of ~/.ssh/config, with the server in the way of
// each: one of the list, or one to record first (doc 06 §63.1).
func sshSuggest(st *sshkeys.Store) []homepage.SSHSuggestion {
	cfg := sshkeys.ReadConfig(sshkeys.UserDir())
	list := cfg.Suggestions()
	named := map[string]bool{}
	for _, g := range list {
		named[g.Name] = true
	}
	var out []homepage.SSHSuggestion
	for i := 0; i < len(list); i++ {
		g := list[i]
		s := homepage.SSHSuggestion{Name: g.Name, Addr: g.Addr, User: g.User, Port: g.Port, Options: sshFormOptions(g.Options)}
		if g.IdentityFile != "" {
			s.Key = filepath.Base(g.IdentityFile)
		}
		if g.Jump != "" {
			j := cfg.JumpServer(g.Jump)
			for _, id := range st.ServerIDs("") {
				v := st.Servers[id]
				if strings.EqualFold(v.Addr, j.Addr) && v.Port == j.Port && (j.User == "" || v.User == j.User) {
					s.Options.Via = id
					break
				}
			}
			if s.Options.Via == "" {
				s.NeedsJump = j.Name
				if !named[j.Name] && len(list) < 1000 {
					// user@address:port, not a name of the file.
					named[j.Name] = true
					list = append(list, j)
				}
			}
		}
		out = append(out, s)
	}
	return out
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

func (a *App) sshBring(file, passphrase, name string) (id, msg string, err error) {
	p, err := sshLocal(file, passphrase)
	if err != nil {
		return "", "", err
	}
	if registry.CleanName(name) == "" {
		name = file
	}
	if id, err = a.sshAddKey(p, name, true); err != nil {
		return "", "", err
	}
	return id, "Chave " + registry.CleanName(name) + " guardada no cofre. O arquivo " + file + " continua na pasta .ssh: depois de testar uma conexão, você pode apagá-lo aqui.", nil
}

// sshProjects makes projects the ones of the key (doc 06 §66): it only
// organizes, and gives access to nothing.
func (a *App) sshProjects(id string, projects []string) (string, error) {
	st, _, err := a.sshStore()
	if err != nil {
		return "", err
	}
	k := st.Keys[id]
	if k == nil {
		return "", errors.New("esta chave não está mais no cofre")
	}
	var names []string
	err = a.regUpdate(nil, "projetos: chaves SSH", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		for _, p := range projects {
			if pr := reg.Projects[p]; pr == nil || pr.Into != "" {
				return nil, errors.New("projeto fora da lista")
			}
		}
		var changed []string
		for pid, p := range reg.Projects {
			had, want := slices.Contains(p.Keys, id), slices.Contains(projects, pid)
			if want {
				names = append(names, p.Name)
			}
			if had == want {
				continue
			}
			if want {
				p.Attach(id)
			} else {
				p.Detach(id)
			}
			changed = append(changed, pid)
		}
		return changed, nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(names)
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": "key_projects", "project_name": k.Name})
	if len(names) == 0 {
		return k.Name + " ficou sem projeto.", nil
	}
	return k.Name + " está em " + strings.Join(names, ", ") + ".", nil
}

// ---------------------------------------------------------------- servers

func (a *App) sshCheckForm(f homepage.SSHForm) (*sshkeys.Server, error) {
	v := &sshkeys.Server{Name: f.Name, Addr: f.Addr, Port: f.Port, User: f.User, Key: f.Key}
	v.Via, v.Socks, v.Alive = f.Options.Via, f.Options.Socks, f.Options.Alive
	for _, p := range f.Options.Ports {
		fw, err := sshkeys.ParseForward(p.Local, p.Dest)
		if err != nil {
			return nil, err
		}
		v.Forwards = append(v.Forwards, fw)
	}
	if err := sshkeys.CheckServer(v); err != nil {
		return nil, err
	}
	st, me, err := a.sshStore()
	if err != nil {
		return nil, err
	}
	if v.Via != "" {
		// The path as it would be, with every server in it trusted here.
		id := f.ID
		if id == "" {
			id = "novo"
		}
		old := st.Servers[id]
		st.Servers[id] = v
		route, err := st.Route(id)
		if delete(st.Servers, id); old != nil {
			st.Servers[id] = old
		}
		if err != nil {
			return nil, err
		}
		for _, h := range route {
			if _, err := a.sshResolveOne(st, me, h); err != nil {
				return nil, err
			}
		}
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
	if id := a.sshSameTarget(f); id != "" {
		// Only the name, the ports or the user changed: the identity is the
		// saved one, checked again on each connection.
		c.SSHForm, c.Fingerprint, c.Same = f, sshkeys.Fingerprint(id), true
		c.HostKey = id
		return c, nil
	}
	if f.Options.Via != "" {
		if k := sshkeys.KnownKey(sshkeys.UserDir(), f.Addr, f.Port); k != nil {
			f.HostKey = sshkeys.PublicLine(k)
			return homepage.SSHCheck{SSHForm: f, Fingerprint: ssh.FingerprintSHA256(k), Known: true}, nil
		}
		return homepage.SSHCheck{SSHForm: f, Ask: true}, nil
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

// sshSameTarget is the saved identity when f edits a server without changing
// where it is; "" otherwise.
func (a *App) sshSameTarget(f homepage.SSHForm) string {
	st, _, err := a.sshStore()
	if err != nil || f.ID == "" {
		return ""
	}
	if v := st.Servers[f.ID]; v != nil && v.Addr == f.Addr && v.Port == f.Port && v.Via == f.Options.Via {
		return v.HostKey
	}
	return ""
}

// sshReadHost enters the servers in the way of f, after an approval, and
// reads the identity of the one f describes (doc 06 §63.1).
func (a *App) sshReadHost(f homepage.SSHForm, c *homepage.SSHCheck) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	var saved ssh.PublicKey
	if f.ID != "" && f.Addr == "" {
		// Conferir a identificação of a saved server.
		v, err := a.sshLoad(f.ID)
		if err != nil {
			return a.sshFail(err)
		}
		f, saved = sshSavedForm(v), v.Host
	}
	want, err := a.sshCheckForm(f)
	if err != nil {
		return a.sshFail(err)
	}
	v := &sshServer{Server: *want}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	route, err := st.Route(want.Via)
	if err != nil {
		return a.sshFail(err)
	}
	for _, id := range append(route, want.Via) {
		h, err := a.sshResolveOne(st, me, id)
		if err != nil {
			return a.sshFail(err)
		}
		if v.From == "" {
			v.From = h.From
		}
		v.Via = append(v.Via, h)
	}
	files, err := a.sshFiles(dev, v, "")
	if err == nil {
		err = a.sshCheckHost(a.baseCtx(), v)
	}
	if err != nil {
		return a.sshFail(err)
	}
	info := &request.SSH{Server: want.Name, User: want.User, Addr: want.Addr, Port: want.Port, From: v.From, Via: sshHops(v.Via)}
	return a.sshAuthorized("ssh-read", files, []string{"ssh", "identificacao", want.Name}, info, func(req *request.Request) (string, error) {
		path, err := a.sshPath(a.baseCtx(), dev, req, v.Via)
		if err != nil {
			return "", err
		}
		defer path.Close()
		now, err := sshkeys.ProbeThrough(a.baseCtx(), path, want.Addr, want.Port, saved)
		if err != nil {
			return "", err
		}
		f.HostKey = sshkeys.PublicLine(now)
		*c = homepage.SSHCheck{SSHForm: f, Fingerprint: ssh.FingerprintSHA256(now)}
		if saved != nil {
			if c.Saved = f.HostKey == sshkeys.PublicLine(saved); !c.Saved {
				c.Old = ssh.FingerprintSHA256(saved)
			}
		}
		return "Identificação de " + want.Name + " lida.", nil
	})
}

// sshSavedForm is the form of a saved server.
func sshSavedForm(v *sshServer) homepage.SSHForm {
	return homepage.SSHForm{ID: v.ID, Key: v.Server.Key, Name: v.Server.Name, Addr: v.Server.Addr, User: v.Server.User, Port: v.Server.Port, Options: sshFormOptions(v.Server.Options)}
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
	// Behind another server, or with nothing new about where it is, the
	// identity is checked on the next connection.
	if f.Options.Via == "" && a.sshSameTarget(f) != sshkeys.PublicLine(shown) {
		now, err := sshkeys.ProbeType(context.Background(), f.Addr, f.Port, shown)
		if err != nil {
			return "", err
		}
		if sshkeys.PublicLine(now) != sshkeys.PublicLine(shown) {
			return "", errors.New("a identificação do servidor mudou enquanto você conferia; nada foi salvo")
		}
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
		if old := st.Servers[id]; old != nil && old.HostKey != v.HostKey && old.Addr == v.Addr && old.Port == v.Port && old.Via == v.Via {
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
	if f.ID != "" {
		return "Servidor " + v.Name + " salvo.", nil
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
		if by := st.Through(id); len(by) > 0 {
			return fmt.Errorf("%s é o caminho para %s; mude isso em Editar → Mais opções antes de remover", name, strings.Join(sortedNames(st, by), ", "))
		}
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
	c.SSHForm = sshSavedForm(v)
	if len(v.Via) > 0 {
		c.Ask = true
		return c, nil
	}
	now, err := sshkeys.ProbeType(context.Background(), v.Server.Addr, v.Server.Port, v.Host)
	if err != nil {
		return c, err
	}
	c.HostKey = sshkeys.PublicLine(now)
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
			if !cur.Server.Same(&v.Server) {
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
	var files []string
	if err == nil {
		files, err = a.sshFiles(dev, v, file)
	}
	if err == nil {
		err = a.sshCheckHost(a.baseCtx(), v)
	}
	if err != nil {
		return a.sshFail(err)
	}
	return a.sshAuthorized("ssh-test", files, []string{"ssh", "testar", v.Server.Name}, v.info(), func(req *request.Request) (string, error) {
		path, err := a.sshReach(a.baseCtx(), dev, req, v)
		if err != nil {
			return "", err
		}
		defer path.Close()
		key, err := a.sshOpenOf(dev, req, file, v.Key.Public)
		if err != nil {
			return "", err
		}
		defer key.Wipe()
		fields := map[string]any{"server": v.Server.Name, "server_id": id, "ssh_key": v.Key.Name, "key_id": keyID, "public": v.Key.Public, "ok": true}
		c, err := sshkeys.Login(a.baseCtx(), path, v.target(), key)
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
			if !cur.Server.Same(&v.Server) {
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
	oldPublic, oldFile := "", ""
	if oid, ok := strings.CutPrefix(old, "cofre:"); ok {
		k := st.Keys[oid]
		if t, _ := st.KeyTrust(oid, me); k == nil || t == sshkeys.Untrusted {
			return a.sshFail(errors.New("a chave de hoje não está no cofre"))
		}
		f, err := a.sshEnc(dev, oid, k.Name)
		if err != nil {
			return a.sshFail(err)
		}
		oldFile, oldPublic, info.OldKey = f, k.Public, k.Name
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
	files, err = a.sshFiles(dev, v, oldFile)
	if err == nil {
		err = a.sshCheckHost(a.baseCtx(), v)
	}
	if err != nil {
		return a.sshFail(err)
	}
	return a.sshAuthorized("ssh-install", files, []string{"ssh", "instalar", v.Server.Name}, info, func(req *request.Request) (string, error) {
		path, err := a.sshReach(a.baseCtx(), dev, req, v)
		if err != nil {
			return "", err
		}
		defer path.Close()
		key := local
		if key == nil {
			if key, err = a.sshOpenOf(dev, req, oldFile, oldPublic); err != nil {
				return "", err
			}
			defer key.Wipe()
		}
		c, err := sshkeys.Login(a.baseCtx(), path, v.target(), key)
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
	var files []string
	if err == nil {
		files, err = a.sshFiles(dev, v, file)
	}
	if err == nil {
		err = a.sshCheckHost(a.baseCtx(), v)
	}
	if err != nil {
		return a.sshFail(err)
	}
	info := v.info()
	info.OldKey, info.OldKeyFP = p.OldName, sshkeys.Fingerprint(p.OldPublic)
	return a.sshAuthorized("ssh-remove-old", files, []string{"ssh", "tirar-antiga", v.Server.Name}, info, func(req *request.Request) (string, error) {
		path, err := a.sshReach(a.baseCtx(), dev, req, v)
		if err != nil {
			return "", err
		}
		defer path.Close()
		key, err := a.sshOpenOf(dev, req, file, v.Key.Public)
		if err != nil {
			return "", err
		}
		defer key.Wipe()
		c, err := sshkeys.Login(a.baseCtx(), path, v.target(), key)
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
	for _, id := range st.ServerIDs(keyID) {
		for _, x := range st.Through(id) {
			if st.Servers[x].Key != keyID {
				return a.sshFail(fmt.Errorf("%s usa esta chave e é o caminho para %s; mude isso em Editar → Mais opções antes de excluir", st.Servers[id].Name, st.Servers[x].Name))
			}
		}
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
