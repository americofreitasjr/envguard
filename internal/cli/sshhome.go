package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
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
			return id, "Chave " + registry.CleanName(name) + " criada.", nil
		},
		SetProjects: a.sshProjects,
		Bring:       a.sshBring,
		BringData:   a.sshBringData,
		Rename:      a.sshRename,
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
		Test: func(w *homepage.Window, id, key string) (string, error) {
			return win(w, "a conexão não foi testada", func(b *App) int { return b.sshTest(id, key) })
		},
		CancelChange: a.sshCancelChange,
		PlanCarry:    a.sshPlanCarry,
		ReadHosts: func(w *homepage.Window, c homepage.SSHCarry, pass map[string]string) (out homepage.SSHCarry, msg string, err error) {
			out = c
			msg, err = win(w, "as identificações não foram lidas", func(b *App) int { return b.sshReadHosts(&out, pass) })
			return out, msg, err
		},
		Carry: func(w *homepage.Window, c homepage.SSHCarry, pass map[string]string) (out homepage.SSHOutcome, msg string, err error) {
			msg, err = win(w, "a chave não foi instalada", func(b *App) int { return b.sshCarry(c, pass, &out) })
			return out, msg, err
		},
		RemoveKeys: func(w *homepage.Window, drops []homepage.SSHDrop) (out homepage.SSHOutcome, msg string, err error) {
			msg, err = win(w, "nenhuma chave foi tirada", func(b *App) int { return b.sshRemoveKeys(drops, &out) })
			return out, msg, err
		},
		Delete: func(w *homepage.Window, key string) (string, error) {
			return win(w, "a chave não foi excluída", func(b *App) int { return b.sshDelete(key) })
		},
		DeleteFile: func(w *homepage.Window, file, pass, name string) (string, error) {
			return win(w, "o arquivo não foi apagado", func(b *App) int { return b.sshDeleteFile(file, pass, name) })
		},
	}
}

func (a *App) sshView() homepage.SSHView {
	var v homepage.SSHView
	cfg := sshkeys.ReadConfig(sshkeys.UserDir())
	local := sshLocalKeys(cfg)
	byPublic := map[string]string{}
	st, me, err := a.sshStore()
	if err != nil {
		v.Error = err.Error()
		return v
	}
	dev := a.loadDeviceQuiet()
	hist := a.sshHistory()
	v.Partial = cfg.Opaque
	v.Suggest = sshSuggest(st, cfg, local)
	servers := map[string]homepage.SSHServer{}
	for _, id := range st.ServerIDs("") {
		servers[id] = a.sshViewServer(st, me, hist, v.Suggest, id)
	}
	for _, id := range st.KeyIDs() {
		k := st.Keys[id]
		byPublic[k.Public] = k.Name
		enc := filepath.Join(a.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
		out := homepage.SSHKey{ID: id, Name: k.Name, Type: sshkeys.TypeName(k.Public), Public: k.Public, Fingerprint: sshkeys.Fingerprint(k.Public),
			Mark: sshkeys.Mark(id), Brought: k.Brought, EncPath: enc, NoAccess: dev == nil || !hasRecipient(enc, dev.Recipient())}
		switch t, by := st.KeyTrust(id, me); t {
		case sshkeys.Untrusted:
			out.Bad = true
		case sshkeys.Foreign:
			out.From = a.computerName(by)
		}
		for _, l := range local {
			if l.Public == k.Public && !sshOutside(l.Name) {
				out.File, out.FileLocked = l.Name, l.Encrypted
				break
			}
		}
		for _, sid := range st.Uses(id) {
			out.Servers = append(out.Servers, servers[sid])
		}
		for _, sid := range st.ServerIDs("") {
			if v := st.Servers[sid]; v.Key == id || v.Enters(k.Public) {
				out.EntersIn = append(out.EntersIn, homepage.SSHRef{ID: sid, Name: registry.CleanName(v.Name)})
			}
		}
		v.Keys = append(v.Keys, out)
	}
	for _, sid := range st.ServerIDs("") {
		if x := st.Servers[sid]; st.Keys[x.Key] == nil && st.Keys[x.Next] == nil {
			v.Lost = append(v.Lost, servers[sid])
		}
	}
	for _, k := range local {
		v.Local = append(v.Local, homepage.SSHLocal{Name: k.Name, Encrypted: k.Encrypted, InVault: byPublic[k.Public], Outside: sshOutside(k.Name)})
	}
	return v
}

// sshViewServer is a server as the page shows it.
func (a *App) sshViewServer(st *sshkeys.Store, me registry.Signer, hist sshHistory, sugs []homepage.SSHSuggestion, id string) homepage.SSHServer {
	s := st.Servers[id]
	out := homepage.SSHServer{ID: id, Name: s.Name, Addr: s.Addr, Port: s.Port, User: s.User, Fingerprint: sshkeys.Fingerprint(s.HostKey),
		Options: sshFormOptions(s.Options), State: a.sshState(st, me, hist, id)}
	if via := st.Servers[s.Via]; via != nil {
		out.ViaName = registry.CleanName(via.Name)
	}
	if _, err := st.Route(id); err != nil {
		out.Broken = sentence(err.Error())
	}
	if t, by := st.ServerTrust(id, me); t == sshkeys.Untrusted {
		out.Bad = true
	} else if t == sshkeys.Foreign {
		out.From = a.computerName(by)
	}
	k := st.Keys[s.Key]
	if k != nil {
		out.Key, out.KeyName = s.Key, k.Name
	}
	if n := st.Keys[s.Next]; n != nil {
		out.NewID, out.NewName, out.Installed = s.Next, n.Name, s.Enters(n.Public)
	}
	// Who may leave: a key leaves when another one of the vault already
	// entered here (§69.5).
	enter := func(name, public string, own bool) {
		kid := st.KeyOf(public)
		if kid != "" {
			if kid == s.Next {
				return // the change comes first
			}
			name = st.Keys[kid].Name
		}
		e := homepage.SSHEnter{Name: name, Public: public, Fingerprint: sshkeys.Fingerprint(public), Own: own}
		e.Can = sshStays(st, hist, id, map[string]bool{public: true}) != ""
		if kid != "" {
			e.Mark = sshkeys.Mark(kid)
		}
		out.Enter = append(out.Enter, e)
	}
	if k != nil {
		enter(k.Name, k.Public, true)
	}
	for _, e := range s.Still {
		enter(registry.CleanName(e.Name), e.Public, false)
	}
	// The key that enters today, when it is known (§69.2).
	switch {
	case out.State == homepage.SSHReady || out.State == homepage.SSHStopped && hist.tried(id, k.Public) != sshRefused:
		out.Entry = "cofre:" + s.Key
	default:
		if k != nil && k.Brought && s.Next == "" {
			out.Entry = "cofre:" + s.Key // it already entered somewhere
		}
		for _, g := range sugs {
			if strings.EqualFold(g.Addr, s.Addr) && g.Port == s.Port && g.User == s.User && g.Entry != "" {
				out.Entry = g.Entry
			}
		}
		for _, e := range s.Still {
			if kid := st.KeyOf(e.Public); out.Entry == "" && kid != "" && kid != s.Next {
				out.Entry = "cofre:" + kid
			}
		}
	}
	return out
}

// sshStays is the key of the vault that already entered the server id and is
// not in leave: the one that enters to take the others off. The server's own
// comes first; "" without one.
func sshStays(st *sshkeys.Store, hist sshHistory, id string, leave map[string]bool) string {
	v := st.Servers[id]
	ok := func(kid string) bool {
		k := st.Keys[kid]
		return k != nil && !leave[k.Public] && hist.tried(id, k.Public) == sshOK
	}
	if ok(v.Key) {
		return v.Key
	}
	for _, e := range v.Still {
		if kid := st.KeyOf(e.Public); ok(kid) {
			return kid
		}
	}
	return ""
}

// sshLocalKeys are the private keys of ~/.ssh and the ones its config names
// elsewhere (doc 06 §69.7).
func sshLocalKeys(cfg *sshkeys.Config) []sshkeys.LocalKey {
	dir := sshkeys.UserDir()
	return append(sshkeys.LocalKeys(dir), cfg.NamedKeys(dir)...)
}

// sshOutside: the name of a key out of ~/.ssh is its path.
func sshOutside(name string) bool { return strings.ContainsAny(name, `/\`) }

// sshFormOptions are the options as the page shows them.
func sshFormOptions(o sshkeys.Options) homepage.SSHOptions {
	out := homepage.SSHOptions{Via: o.Via, Socks: o.Socks, Alive: o.Alive}
	for _, f := range o.Forwards {
		out.Ports = append(out.Ports, homepage.SSHPort{Local: strconv.Itoa(f.Local), Dest: f.Dest()})
	}
	return out
}

// gitHosts are services where the key goes in their page, not in a server.
var gitHosts = map[string]bool{"github.com": true, "ssh.github.com": true, "gitlab.com": true, "altssh.gitlab.com": true, "bitbucket.org": true, "altssh.bitbucket.org": true,
	"ssh.dev.azure.com": true, "vs-ssh.visualstudio.com": true, "codeberg.org": true, "git.sr.ht": true}

// sshUserName is who ssh enters as when the config does not say.
func sshUserName() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username[strings.LastIndex(u.Username, `\`)+1:]
}

// sshSuggest are the servers of ~/.ssh/config, with the server in the way of
// each: one of the list, or one to record first (doc 06 §63.1).
func sshSuggest(st *sshkeys.Store, cfg *sshkeys.Config, local []sshkeys.LocalKey) []homepage.SSHSuggestion {
	list := cfg.Suggestions()
	named := map[string]bool{}
	for _, g := range list {
		named[g.Name] = true
	}
	// The copy in the vault needs no password.
	entryOf := func(k sshkeys.LocalKey) string {
		if id := st.KeyOf(k.Public); id != "" && k.Public != "" {
			return "cofre:" + id
		}
		return "arquivo:" + k.Name
	}
	// The key ssh tries when the config names none, if there is only one.
	usual := ""
	for _, k := range local {
		if k.Name == "id_rsa" || k.Name == "id_ecdsa" || k.Name == "id_ed25519" {
			if usual != "" {
				usual = ""
				break
			}
			usual = entryOf(k)
		}
	}
	me := sshUserName()
	var out []homepage.SSHSuggestion
	for i := 0; i < len(list); i++ {
		g := list[i]
		s := homepage.SSHSuggestion{Name: g.Name, Addr: g.Addr, User: g.User, Port: g.Port, Options: sshFormOptions(g.Options)}
		if g.IdentityFile != "" {
			s.Key = filepath.Base(g.IdentityFile)
			for _, k := range local {
				if k.Path == g.IdentityFile {
					s.Entry = entryOf(k)
				}
			}
		} else {
			s.Entry = usual
		}
		s.Git = gitHosts[strings.ToLower(g.Addr)] || g.User == "git"
		if s.User == "" {
			s.User = me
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
		if s.NeedsJump == "" {
			v := &sshkeys.Server{Addr: s.Addr, Port: s.Port, User: s.User}
			v.Via = s.Options.Via
			if id := st.SameTarget(v, ""); id != "" {
				s.InVault, s.InVaultName = id, registry.CleanName(st.Servers[id].Name)
			}
		}
		out = append(out, s)
	}
	return out
}

// sshLocal opens a private key of the list by its name.
func sshLocal(name, passphrase string) (*sshkeys.Private, sshkeys.LocalKey, error) {
	for _, k := range sshLocalKeys(sshkeys.ReadConfig(sshkeys.UserDir())) {
		if k.Name != name {
			continue
		}
		data, err := sshkeys.ReadKeyFile(k.Path)
		if err != nil {
			return nil, k, err
		}
		defer clear(data)
		p, err := sshkeys.ParsePrivate(data, []byte(passphrase))
		return p, k, err
	}
	return nil, sshkeys.LocalKey{}, errors.New("escolha uma das chaves da lista")
}

func (a *App) sshBring(file, passphrase, name string) (id, msg string, err error) {
	p, _, err := sshLocal(file, passphrase)
	if err != nil {
		return "", "", err
	}
	if registry.CleanName(name) == "" {
		name = filepath.Base(file)
	}
	if id, err = a.sshAddKey(p, name, true); err != nil {
		return "", "", err
	}
	return id, "Chave " + registry.CleanName(name) + " guardada no cofre. O arquivo " + file + " continua onde está; você pode apagá-lo em Ainda em arquivo.", nil
}

// sshBringData is sshBring of a file chosen in the browser (Outro arquivo…).
func (a *App) sshBringData(file string, data []byte, passphrase, name string) (id, msg string, err error) {
	p, err := sshkeys.ParsePrivate(data, []byte(passphrase))
	if err != nil {
		return "", "", err
	}
	if registry.CleanName(name) == "" {
		name = file
	}
	if id, err = a.sshAddKey(p, name, true); err != nil {
		return "", "", err
	}
	return id, "Chave " + registry.CleanName(name) + " guardada no cofre. O arquivo que você escolheu continua onde está.", nil
}

// sshRename changes the name of a key, only in EnvGuard.
func (a *App) sshRename(id, name string) (string, error) {
	if name = registry.CleanName(name); name == "" {
		return "", errors.New("dê um nome para a chave")
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	was := ""
	err = a.sshUpdate(dev, "ssh: chave renomeada", nil, func(st *sshkeys.Store, me registry.Signer) error {
		k := st.Keys[id]
		if k == nil {
			return errors.New("esta chave não está mais no cofre")
		}
		if t, _ := st.KeyTrust(id, me); t != sshkeys.Own {
			return errors.New("esta chave foi guardada por outro computador; conecte uma vez com ela neste antes de renomear")
		}
		for x, o := range st.Keys {
			if x != id && strings.EqualFold(o.Name, name) {
				return fmt.Errorf("já existe uma chave com o nome %s", name)
			}
		}
		was = k.Name
		if err := a.sshAudit("", "ssh_renamed", map[string]any{"ssh_key": name, "old_key": was, "key_id": id}); err != nil {
			return fmt.Errorf("%v; nada mudou", err)
		}
		k.Name = name
		st.SignKey(id, me)
		return nil
	})
	if err != nil {
		return "", err
	}
	return "A chave " + was + " agora se chama " + name + ".", nil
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
	old := st.Servers[f.ID]
	keyless := f.Key == "" && old != nil && st.Keys[old.Key] == nil
	if t, _ := st.KeyTrust(f.Key, me); t == sshkeys.Untrusted && !keyless {
		return nil, errors.New("esta chave não está mais no cofre")
	}
	if f.ID == "" {
		if id := st.SameTarget(v, ""); id != "" {
			return nil, fmt.Errorf("já está no cofre como %s", st.Servers[id].Name)
		}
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
	if f.ID == "" {
		// The same server again leads to the one that is there (§69.7).
		if st, _, err := a.sshStore(); err == nil {
			v := &sshkeys.Server{Addr: f.Addr, Port: f.Port, User: f.User}
			v.Via = f.Options.Via
			if id := st.SameTarget(v, ""); id != "" {
				return homepage.SSHCheck{SSHForm: f, DupID: id, DupName: registry.CleanName(st.Servers[id].Name)}, nil
			}
		}
	}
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
		v, err := a.sshLoadHost(f.ID)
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
	change := ""
	err = a.sshUpdate(dev, "ssh: servidor", nil, func(st *sshkeys.Store, me registry.Signer) error {
		if f.ID != "" && st.Servers[f.ID] == nil {
			return errors.New("este servidor não está mais na lista")
		}
		// A new address keeps the identity only when it is the same server:
		// changing the identity of a saved server asks an approval.
		if old := st.Servers[id]; old != nil && old.HostKey != v.HostKey && old.Addr == v.Addr && old.Port == v.Port && old.Via == v.Via {
			return errHostChanged(v.Name)
		}
		keyName := ""
		if k := st.Keys[v.Key]; k != nil {
			keyName = k.Name
		}
		// Another key only starts a change: it takes a test to become the
		// server's (doc 06 §69.4).
		if old := st.Servers[id]; old != nil {
			if old.HostKey == v.HostKey {
				v.Still, v.Next = old.Still, old.Next
			}
			if st.Keys[old.Key] != nil && old.Key != v.Key {
				v.Key, v.Next = old.Key, v.Key
				change = keyName
			} else if v.Next == v.Key {
				v.Next = ""
			}
			if k := st.Keys[v.Key]; k != nil {
				v.DropStill(k.Public)
			}
		}
		if err := a.sshAudit("", "ssh_server", map[string]any{"server": v.Name, "server_id": id, "address": fmt.Sprintf("%s:%d", v.Addr, v.Port),
			"ssh_user": v.User, "key_id": f.Key, "ssh_key": keyName, "host_key": ssh.FingerprintSHA256(shown)}); err != nil {
			return fmt.Errorf("%v; nada foi salvo", err)
		}
		st.Servers[id] = v
		st.SignServer(id, me)
		return nil
	})
	if err != nil {
		return "", err
	}
	if change != "" {
		return "Servidor " + v.Name + " salvo. A troca para " + change + " começou: use Continuar para instalar e testar a chave. Até lá, vale a de hoje.", nil
	}
	if f.ID != "" {
		return "Servidor " + v.Name + " salvo.", nil
	}
	return "Servidor " + v.Name + " salvo. Se ele ainda não tem esta chave, use Levar aos servidores; se já tem, use Testar.", nil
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

// sshLoadHost is sshLoad for what looks only at the identity: the server may
// have no key.
func (a *App) sshLoadHost(id string) (*sshServer, error) {
	st, me, err := a.sshStore()
	if err != nil {
		return nil, err
	}
	key := ""
	if v := st.Servers[id]; v != nil && st.Keys[v.Key] != nil {
		key = v.Key
	}
	return a.sshResolveAs(st, me, id, key)
}

func (a *App) sshCheckSaved(id string) (homepage.SSHCheck, error) {
	var c homepage.SSHCheck
	v, err := a.sshLoadHost(id)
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
	v, err := a.sshLoadHost(id)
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
			if err := sshUnchanged(st, me, id, &v.Server); err != nil {
				return fmt.Errorf("%v; nada foi salvo", err)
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

// sshUnchanged says whether the server id is still the one approved.
func sshUnchanged(st *sshkeys.Store, me registry.Signer, id string, was *sshkeys.Server) error {
	v := st.Servers[id]
	if v == nil {
		return errServerGone
	}
	if t, _ := st.ServerTrust(id, me); t == sshkeys.Untrusted || !v.Same(was) {
		return fmt.Errorf("os dados de %s mudaram depois da aprovação", was.Name)
	}
	return nil
}

// sshTest enters the server with the key keyID or, without one, with the key
// of the change in progress or its own. The key that enters becomes the
// server's (doc 06 §69.3): it is also Já incluí a chave no servidor.
func (a *App) sshTest(id, keyID string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	s := st.Servers[id]
	if s == nil {
		return a.sshFail(errServerGone)
	}
	if keyID == "" {
		if keyID = s.Key; st.Keys[s.Next] != nil {
			keyID = s.Next
		}
	}
	if st.Keys[keyID] == nil {
		return a.sshFail(noKeyErr(st, s))
	}
	swap := keyID != s.Key
	v, err := a.sshResolveAs(st, me, id, keyID)
	if err != nil {
		return a.sshFail(err)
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
		if err := a.sshTry(dev, req, v, keyID, file); err != nil {
			if errors.Is(err, sshkeys.ErrLogin) {
				return "", fmt.Errorf("%s respondeu, mas não aceitou a chave %s para o usuário %s. Use Levar aos servidores ou inclua a chave pública lá", v.Server.Name, v.Key.Name, v.Server.User)
			}
			return "", err
		}
		if !swap {
			a.sshAdopt(dev, v)
			return "Conectou em " + v.Server.Name + " como " + v.Server.User + ". No terminal: " + instance.Command() + " ssh " + v.Server.Name, nil
		}
		still := 0
		err := a.sshSettle(dev, id, &v.Server, func(st *sshkeys.Store, s *sshkeys.Server) {
			a.sshSwap(st, id, s, keyID)
			still = len(s.Still)
		})
		msg := "Conectou em " + v.Server.Name + " com a chave " + v.Key.Name + ", que passa a ser a deste servidor."
		if still > 0 {
			msg += " Se quiser, tire a antiga de lá."
		}
		return msg, err
	})
}

// sshTry enters v with the key keyID, stored in file, and leaves; the event
// says how it ended.
func (a *App) sshTry(dev *keystore.Device, req *request.Request, v *sshServer, keyID, file string) error {
	path, err := a.sshReach(a.baseCtx(), dev, req, v)
	if err != nil {
		return err
	}
	defer path.Close()
	key, err := a.sshOpenOf(dev, req, file, v.Key.Public)
	if err != nil {
		return err
	}
	defer key.Wipe()
	fields := map[string]any{"server": v.Server.Name, "server_id": v.ID, "ssh_key": v.Key.Name, "key_id": keyID, "public": v.Key.Public, "ok": true}
	c, err := sshkeys.Login(a.baseCtx(), path, v.target(), key)
	if err != nil {
		fields["ok"] = false
		if errors.Is(err, sshkeys.ErrLogin) {
			fields["refused"] = true
		}
		_ = a.sshAudit(req.ID, "ssh_tested", fields)
		return err
	}
	_ = c.Close()
	return a.sshAudit(req.ID, "ssh_tested", fields)
}

// sshSettle writes what changed in a server after an approval, if it is still
// the one approved.
func (a *App) sshSettle(dev *keystore.Device, id string, was *sshkeys.Server, change func(*sshkeys.Store, *sshkeys.Server)) error {
	return a.sshUpdate(dev, "ssh: chave do servidor", nil, func(st *sshkeys.Store, me registry.Signer) error {
		if err := sshUnchanged(st, me, id, was); err != nil {
			return err
		}
		v := st.Servers[id]
		change(st, v)
		if k := st.Keys[v.Key]; k != nil {
			v.DropStill(k.Public)
		}
		st.SignServer(id, me)
		st.AdoptServer(id, me) // the key too, approved here
		return nil
	})
}

// sshSwap makes keyID, which just entered, the key of the server; the one
// before stays among the ones that still enter, unless the server had already
// refused it.
func (a *App) sshSwap(st *sshkeys.Store, id string, v *sshkeys.Server, keyID string) {
	if k := st.Keys[v.Key]; k != nil && v.Key != keyID && a.sshHistory().tried(id, k.Public) != sshRefused {
		v.AddStill(k.Name, k.Public)
	}
	v.Key = keyID
	if v.Next == keyID {
		v.Next = ""
	}
}

// sshCancelChange gives up the change in progress: the server stays with the
// key it had. Nothing changes in the server.
func (a *App) sshCancelChange(id string) (string, error) {
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	msg := ""
	err = a.sshUpdate(dev, "ssh: troca cancelada", nil, func(st *sshkeys.Store, me registry.Signer) error {
		v := st.Servers[id]
		if v == nil {
			return errServerGone
		}
		if t, _ := st.ServerTrust(id, me); t != sshkeys.Own {
			return errors.New("este servidor foi mudado por outro computador; conecte uma vez neste antes de cancelar a troca")
		}
		n := st.Keys[v.Next]
		if n == nil {
			return errors.New("não há troca de chave para cancelar neste servidor")
		}
		if err := a.sshAudit("", "ssh_change_cancelled", map[string]any{"server": v.Name, "server_id": id, "ssh_key": n.Name, "key_id": v.Next}); err != nil {
			return fmt.Errorf("%v; nada mudou", err)
		}
		v.Next = ""
		if k := st.Keys[v.Key]; k != nil {
			msg = "Troca cancelada: " + v.Name + " continua com a chave " + k.Name + "."
		} else {
			msg = "Troca cancelada: " + v.Name + " ficou sem chave."
		}
		if v.Enters(n.Public) {
			msg += " A chave " + n.Name + " já foi incluída lá e continua entrando; para tirar, use Tirar uma chave deste servidor."
		}
		st.SignServer(id, me)
		return nil
	})
	return msg, err
}

// sshDelete deletes a key. Its servers stay: without a key, or back with
// another one they have (doc 06 §69.5).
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
	hist := a.sshHistory()
	info := &request.SSH{Key: k.Name, KeyFP: sshkeys.Fingerprint(k.Public)}
	info.Servers, info.Back = sshWithout(st, hist, keyID)
	return a.sshAuthorized("ssh-delete", files, []string{"ssh", "excluir", k.Name}, info, func(req *request.Request) (string, error) {
		err := a.sshUpdate(dev, "ssh: chave excluída", files2rels(files, rel), func(st *sshkeys.Store, me registry.Signer) error {
			none, back := sshWithout(st, hist, keyID)
			if !slices.Equal(none, info.Servers) || !slices.Equal(back, info.Back) || st.Keys[keyID] == nil {
				return errors.New("os servidores desta chave mudaram depois da aprovação; nada foi excluído")
			}
			if err := a.sshAudit(req.ID, "ssh_deleted", map[string]any{"ssh_key": k.Name, "key_id": keyID, "servers": append(slices.Clone(none), back...)}); err != nil {
				return fmt.Errorf("%v; nada foi excluído", err)
			}
			if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("não foi possível excluir a chave: %v", err)
			}
			for _, id := range st.Uses(keyID) {
				v := st.Servers[id]
				if t, _ := st.ServerTrust(id, me); t == sshkeys.Untrusted {
					continue // it stays refused: signing would hide the change
				}
				if v.Next == keyID {
					v.Next = ""
				}
				if v.Key == keyID {
					v.Key = sshStays(st, hist, id, map[string]bool{k.Public: true})
					v.AddStill(k.Name, k.Public) // until it is taken off there
					if b := st.Keys[v.Key]; b != nil {
						v.DropStill(b.Public)
					}
				}
				st.SignServer(id, me)
			}
			delete(st.Keys, keyID)
			return nil
		})
		return "Chave " + k.Name + " excluída do cofre. Os servidores continuam na lista, e ela continua valendo neles até ser tirada de lá.", err
	})
}

// sshWithout are the servers that lose the key keyID: the ones left without a
// key and the ones that go back to another.
func sshWithout(st *sshkeys.Store, hist sshHistory, keyID string) (none, back []string) {
	k := st.Keys[keyID]
	if k == nil {
		return nil, nil
	}
	for _, id := range st.ServerIDs(keyID) {
		if sshStays(st, hist, id, map[string]bool{k.Public: true}) != "" {
			back = append(back, st.Servers[id].Name)
		} else {
			none = append(none, st.Servers[id].Name)
		}
	}
	return none, back
}

func files2rels(files []string, rel string) []string {
	if len(files) == 0 {
		return nil
	}
	return []string{rel}
}
