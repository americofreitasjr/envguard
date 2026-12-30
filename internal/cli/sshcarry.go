package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"golang.org/x/crypto/ssh"
)

// Levar aos servidores (doc 06 §69.2): one approval installs and tests a key
// in several servers; another takes the old ones off. Nothing here removes
// access without a key of the vault that already entered.

// maxCarry is how many servers fit in one approval: the person reads them all.
const maxCarry = 20

// sshEntry is a key that enters a server today: one of the vault, or a file
// of this computer, read once and kept only in memory.
type sshEntry struct {
	ref, name, public string
	file              string // in the vault
	path, sha         string // on this computer
	local             *sshkeys.Private
}

func (e *sshEntry) wipe() {
	if e != nil && e.local != nil {
		e.local.Wipe()
	}
}

// sshEntryOf is the key "cofre:<id>" or "arquivo:<nome>", checked before the
// approval.
func (a *App) sshEntryOf(st *sshkeys.Store, me registry.Signer, dev *keystore.Device, ref, pass string) (*sshEntry, error) {
	if id, ok := strings.CutPrefix(ref, "cofre:"); ok {
		k := st.Keys[id]
		if t, _ := st.KeyTrust(id, me); k == nil || t == sshkeys.Untrusted {
			return nil, errors.New("a chave com que você entra hoje não está mais no cofre")
		}
		file, err := a.sshEnc(dev, id, k.Name)
		return &sshEntry{ref: ref, name: k.Name, public: k.Public, file: file}, err
	}
	name, ok := strings.CutPrefix(ref, "arquivo:")
	if !ok {
		return nil, errors.New("escolha a chave com que você entra hoje")
	}
	p, k, err := sshLocal(name, pass)
	if err != nil {
		return nil, fmt.Errorf("a chave %s: %w", name, err)
	}
	data, err := sshkeys.ReadKeyFile(k.Path)
	if err != nil {
		p.Wipe()
		return nil, err
	}
	defer clear(data)
	return &sshEntry{ref: ref, name: name, public: p.Public(), path: k.Path, sha: sha256Hex(data), local: p}, nil
}

// sshOpenEntry is a copy of the key, after the approval; the caller wipes it.
func (a *App) sshOpenEntry(dev *keystore.Device, req *request.Request, e *sshEntry) (*sshkeys.Private, error) {
	if e.local == nil {
		return a.sshOpenOf(dev, req, e.file, e.public)
	}
	data, err := sshkeys.ReadKeyFile(e.path)
	defer clear(data)
	if err != nil || sha256Hex(data) != e.sha {
		return nil, fmt.Errorf("o arquivo %s mudou depois da aprovação; nada foi usado", e.name)
	}
	return e.local.Clone()
}

// ---------------------------------------------------------------- the plan

// sshPlanCarry fills the servers marked, puts the ones in their way first and
// reads their identities, without entering any.
func (a *App) sshPlanCarry(c homepage.SSHCarry) (homepage.SSHCarry, error) {
	st, me, err := a.sshStore()
	if err != nil {
		return c, err
	}
	key := st.Keys[c.Key]
	if t, _ := st.KeyTrust(c.Key, me); key == nil || t == sshkeys.Untrusted {
		return c, errors.New("esta chave não está mais no cofre")
	}
	dev, err := a.homeDevice()
	if err != nil {
		return c, err
	}
	if _, err := a.sshEnc(dev, c.Key, key.Name); err != nil {
		return c, err
	}
	c.KeyName = registry.CleanName(key.Name)
	cfg := sshkeys.ReadConfig(sshkeys.UserDir())
	local := sshLocalKeys(cfg)
	sugs := sshSuggest(st, cfg, local)
	chosen := map[string]string{} // the key of today, by pick
	for _, i := range c.Items {
		chosen[i.Pick] = i.Entry
	}
	var items []homepage.SSHCarryItem
	byPick := map[string]string{} // pick -> server id
	var add func(pick, why string, depth int) (string, error)
	add = func(pick, why string, depth int) (string, error) {
		if id, ok := byPick[pick]; ok {
			return id, nil
		}
		if depth > sshkeys.MaxVia {
			return "", errors.New("o caminho deste servidor no ~/.ssh/config é longo demais")
		}
		it := homepage.SSHCarryItem{Pick: pick, Entry: chosen[pick], For: why}
		if id, ok := strings.CutPrefix(pick, "id:"); ok {
			v := st.Servers[id]
			if v == nil {
				return "", errServerGone
			}
			it.SSHForm = homepage.SSHForm{ID: id, Name: registry.CleanName(v.Name), Addr: v.Addr, Port: v.Port, User: v.User, HostKey: v.HostKey, Options: sshFormOptions(v.Options)}
			byPick[pick] = id
			items = append(items, it)
			return id, nil
		}
		name := strings.TrimPrefix(pick, "config:")
		i := slices.IndexFunc(sugs, func(g homepage.SSHSuggestion) bool { return g.Name == name })
		if i < 0 || name == pick {
			return "", fmt.Errorf("%s não está mais no seu ~/.ssh/config", name)
		}
		g := sugs[i]
		if g.InVault != "" {
			if e := chosen[pick]; e != "" {
				chosen["id:"+g.InVault] = e
			}
			return add("id:"+g.InVault, why, depth)
		}
		if g.Git {
			return "", fmt.Errorf("%s é um serviço de git: a chave pública é incluída no site dele", name)
		}
		if g.NeedsJump != "" {
			via, err := add("config:"+g.NeedsJump, name, depth+1)
			if err != nil {
				return "", err
			}
			g.Options.Via = via
		}
		if it.Entry == "" {
			it.Entry = g.Entry
		}
		it.New = true
		it.SSHForm = homepage.SSHForm{ID: registry.NewID(), Name: g.Name, Addr: g.Addr, Port: g.Port, User: g.User, Options: g.Options}
		byPick[pick] = it.ID
		items = append(items, it)
		return it.ID, nil
	}
	for _, i := range c.Items {
		if _, err := add(i.Pick, "", 0); err != nil {
			return c, err
		}
	}
	c.Items = items
	if len(items) > maxCarry {
		return c, fmt.Errorf("são %d servidores; escolha até %d por vez, para caberem na leitura da aprovação", len(items), maxCarry)
	}
	missing := []string{}
	for i := range c.Items {
		it := &c.Items[i]
		if ref, ok := strings.CutPrefix(it.Entry, "cofre:"); ok {
			if k := st.Keys[ref]; k != nil {
				it.EntryName = registry.CleanName(k.Name)
			}
		} else if name, ok := strings.CutPrefix(it.Entry, "arquivo:"); ok {
			for _, k := range local {
				if k.Name == name {
					it.EntryName, it.Pass = k.Name, k.Encrypted
				}
			}
		}
		if it.EntryName == "" {
			it.Entry = ""
			missing = append(missing, it.Name)
		}
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("escolha a chave com que você entra hoje em %s", strings.Join(missing, ", "))
	}
	a.sshPlanCheck(st, me, &c)
	sshPlanProbe(&c)
	sshPlanWays(st, &c)
	return c, nil
}

// sshPlanCheck checks what does not need the network, and puts who is in the
// way of others before them.
func (a *App) sshPlanCheck(st *sshkeys.Store, me registry.Signer, c *homepage.SSHCarry) {
	names := map[string]int{}
	for _, i := range c.Items {
		names[strings.ToLower(i.Name)]++
	}
	via := map[string]string{}
	for _, i := range c.Items {
		via[i.ID] = i.Options.Via
	}
	for id, v := range st.Servers {
		via[id] = v.Via
	}
	depth := func(id string) int {
		n := 0
		for x := via[id]; x != "" && n <= len(via); x = via[x] {
			n++
		}
		return n
	}
	slices.SortStableFunc(c.Items, func(x, y homepage.SSHCarryItem) int { return depth(x.ID) - depth(y.ID) })
	for i := range c.Items {
		it := &c.Items[i]
		if !it.New {
			t, by := st.ServerTrust(it.ID, me)
			switch {
			case t == sshkeys.Untrusted:
				it.Out = "Os dados dele foram alterados fora do EnvGuard. Remova e cadastre de novo."
			case t == sshkeys.Foreign:
				it.From = a.computerName(by)
			}
			if _, err := st.Route(it.ID); err != nil && it.Out == "" {
				it.Out = sentence(err.Error())
			}
			continue
		}
		v, err := a.sshCarryServer(*it)
		if err == nil {
			err = sshkeys.CheckServer(v)
		}
		if err != nil {
			it.Out = sentence(err.Error())
			continue
		}
		id, ferr := st.FindServer(it.Name)
		it.NameTaken = id != "" || ferr != nil || names[strings.ToLower(it.Name)] > 1
	}
}

// sshCarryServer is the record of a new server of the path.
func (a *App) sshCarryServer(i homepage.SSHCarryItem) (*sshkeys.Server, error) {
	v := &sshkeys.Server{Name: i.Name, Addr: i.Addr, Port: i.Port, User: i.User, HostKey: i.HostKey}
	v.Via, v.Socks, v.Alive = i.Options.Via, i.Options.Socks, i.Options.Alive
	for _, p := range i.Options.Ports {
		f, err := sshkeys.ParseForward(p.Local, p.Dest)
		if err != nil {
			return nil, err
		}
		v.Forwards = append(v.Forwards, f)
	}
	return v, nil
}

// sshPlanProbe reads the identities, all at once: no server is entered.
func sshPlanProbe(c *homepage.SSHCarry) {
	var wg sync.WaitGroup
	for i := range c.Items {
		it := &c.Items[i]
		if it.Out != "" {
			continue
		}
		if it.Options.Via != "" {
			// Only seen from another server: known here, or read later.
			if it.New {
				if k := sshkeys.KnownKey(sshkeys.UserDir(), it.Addr, it.Port); k != nil {
					it.HostKey, it.Known = sshkeys.PublicLine(k), true
				} else {
					it.Ask = true
				}
			} else {
				it.Known = true
			}
			it.Fingerprint = sshkeys.Fingerprint(it.HostKey)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sshPlanOne(it)
		}()
	}
	wg.Wait()
}

func sshPlanOne(it *homepage.SSHCarryItem) {
	ctx := context.Background()
	if !it.New {
		saved, err := sshkeys.ParsePublic(it.HostKey)
		if err != nil {
			it.Out = "A identificação salva é inválida. Use Conferir a identificação."
			return
		}
		now, err := sshkeys.ProbeType(ctx, it.Addr, it.Port, saved)
		switch {
		case err != nil:
			it.Out = sentence(err.Error())
		case sshkeys.PublicLine(now) != it.HostKey:
			it.Out = "A identificação dele mudou desde que foi cadastrado. Use Conferir a identificação."
		}
		it.Known, it.Fingerprint = true, sshkeys.Fingerprint(it.HostKey)
		return
	}
	key, err := sshkeys.Probe(ctx, it.Addr, it.Port)
	if err != nil {
		it.Out = sentence(err.Error())
		return
	}
	key, known := sshkeys.CheckKnown(ctx, sshkeys.UserDir(), it.Addr, it.Port, key)
	if known == sshkeys.KnownOther {
		it.Out = "A identificação dele é diferente da que este computador já conhece (known_hosts)."
		return
	}
	it.HostKey, it.Known = sshkeys.PublicLine(key), known == sshkeys.KnownSame
	it.Fingerprint = ssh.FingerprintSHA256(key)
}

// sshPlanWays leaves out who depends on a server that is out, or that has no
// key and does not go in this request.
func sshPlanWays(st *sshkeys.Store, c *homepage.SSHCarry) {
	at := map[string]*homepage.SSHCarryItem{}
	for i := range c.Items {
		at[c.Items[i].ID] = &c.Items[i]
	}
	for i := range c.Items { // the ones in the way come first
		it := &c.Items[i]
		via := it.Options.Via
		if via == "" {
			continue
		}
		if h := at[via]; h != nil {
			it.ViaName = h.Name
			if h.Out != "" && it.Out == "" {
				it.Out = "Passa por " + h.Name + ", que ficou de fora."
			}
			continue
		}
		if v := st.Servers[via]; v != nil {
			it.ViaName = registry.CleanName(v.Name)
			if st.Keys[v.Key] == nil && it.Out == "" {
				it.Out = "Passa por " + it.ViaName + ", que está sem chave. Marque também " + it.ViaName + "."
			}
		}
	}
}

// ---------------------------------------------------------------- ready

// sshCarried is a server of the request, ready to enter.
type sshCarried struct {
	item  homepage.SSHCarryItem
	v     *sshServer
	entry *sshEntry
	files []string
}

// sshCarryReady makes the servers of items ready, with the key keyID to
// install ("" to only read identities), entering the ones of the same request
// with their key of today. The new ones enter st, only in memory.
func (a *App) sshCarryReady(st *sshkeys.Store, me registry.Signer, dev *keystore.Device, all, items []homepage.SSHCarryItem, keyID string, pass map[string]string) (list []*sshCarried, wipe func(), err error) {
	entries := map[string]*sshEntry{}
	wipe = func() {
		for _, e := range entries {
			e.wipe()
		}
	}
	entry := func(ref string) (*sshEntry, error) {
		if e := entries[ref]; e != nil {
			return e, nil
		}
		e, err := a.sshEntryOf(st, me, dev, ref, pass[ref])
		if err != nil {
			e.wipe()
			return nil, err
		}
		entries[ref] = e
		return e, nil
	}
	at := map[string]homepage.SSHCarryItem{}
	for _, i := range all {
		at[i.ID] = i
		if !i.New {
			continue
		}
		v, err := a.sshCarryServer(i)
		if err == nil {
			err = sshkeys.CheckServer(v)
		}
		if err != nil {
			return nil, wipe, fmt.Errorf("%s: %w", i.Name, err)
		}
		st.Servers[i.ID] = v
		st.SignServer(i.ID, me)
	}
	hop := func(id string) (*sshServer, error) {
		i, ok := at[id]
		if !ok || i.Out != "" {
			return a.sshResolveOne(st, me, id)
		}
		if !i.Known && !i.Checked || i.HostKey == "" {
			return nil, fmt.Errorf("confira antes a identificação de %s e marque Conferi", i.Name)
		}
		h, err := a.sshResolveKey(st, me, id, "")
		if err != nil {
			return nil, err
		}
		if h.Entry, err = entry(i.Entry); err != nil {
			return nil, err
		}
		h.Key = sshkeys.Key{Name: h.Entry.name, Public: h.Entry.public}
		return h, nil
	}
	for _, i := range items {
		x := &sshCarried{item: i}
		if keyID == "" {
			x.v = &sshServer{ID: i.ID, Server: *st.Servers[i.ID]} // its identity is what is asked
		} else {
			if x.v, err = a.sshResolveKey(st, me, i.ID, keyID); err == nil {
				x.entry, err = entry(i.Entry)
			}
			if err != nil {
				return nil, wipe, err
			}
		}
		route, err := st.Route(i.ID)
		if err != nil {
			return nil, wipe, err
		}
		for _, id := range route {
			h, err := hop(id)
			if err != nil {
				return nil, wipe, err
			}
			if x.v.From == "" {
				x.v.From = h.From
			}
			x.v.Via = append(x.v.Via, h)
		}
		file := ""
		if x.entry != nil {
			file = x.entry.file
		}
		if x.files, err = a.sshFiles(dev, x.v, file); err != nil {
			return nil, wipe, err
		}
		list = append(list, x)
	}
	return list, wipe, nil
}

// sshCarryFiles are the files of the request: first and the ones of list.
func sshCarryFiles(first string, list []*sshCarried) []string {
	var out []string
	add := func(f string) {
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	add(first)
	for _, x := range list {
		for _, f := range x.files {
			add(f)
		}
	}
	return out
}

// target is the server in the request.
func (x *sshCarried) target() request.SSHTarget {
	s := x.v.Server
	t := request.SSHTarget{SSHHop: request.SSHHop{Server: s.Name, User: s.User, Addr: s.Addr, Port: s.Port}, From: x.v.From, Via: sshHops(x.v.Via)}
	if x.v.Host != nil {
		t.HostKey = ssh.FingerprintSHA256(x.v.Host)
	}
	if x.entry != nil {
		t.Key, t.KeyFP = x.entry.name, sshkeys.Fingerprint(x.entry.public)
	}
	return t
}

// sshReadHosts reads, with one approval, the identities that are only seen
// from other servers (doc 06 §69.2).
func (a *App) sshReadHosts(c *homepage.SSHCarry, pass map[string]string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	c.Items = slices.Clone(c.Items)
	asked := map[string]bool{}
	for _, i := range c.Going() {
		asked[i.ID] = i.Ask
	}
	// One behind another that is also unknown waits for it.
	var ask []homepage.SSHCarryItem
	for _, i := range c.Going() {
		if i.Ask && !asked[i.Options.Via] {
			ask = append(ask, i)
		}
	}
	if len(ask) == 0 {
		return a.sshFail(errors.New("não há identificação para ler"))
	}
	list, wipe, err := a.sshCarryReady(st, me, dev, c.Going(), ask, "", pass)
	defer wipe()
	info := &request.SSH{}
	argv := []string{"ssh", "identificacao"}
	checked := map[string]bool{}
	for _, x := range list {
		if first := x.v.Via[0]; err == nil && !checked[first.ID] {
			checked[first.ID] = true
			err = a.sshCheckHost(a.baseCtx(), x.v)
		}
		info.Targets = append(info.Targets, x.target())
		argv = append(argv, x.item.Name)
	}
	if err != nil {
		return a.sshFail(err)
	}
	return a.sshAuthorized("ssh-read", sshCarryFiles("", list), argv, info, func(req *request.Request) (string, error) {
		for _, x := range list {
			i := slices.IndexFunc(c.Items, func(o homepage.SSHCarryItem) bool { return o.ID == x.item.ID })
			it := &c.Items[i]
			path, err := a.sshPath(a.baseCtx(), dev, req, x.v.Via)
			var now ssh.PublicKey
			if err == nil {
				now, err = sshkeys.ProbeThrough(a.baseCtx(), path, it.Addr, it.Port, nil)
				path.Close()
			}
			it.Ask = false
			if err != nil {
				it.Out = sentence(err.Error())
				continue
			}
			it.HostKey, it.Fingerprint = sshkeys.PublicLine(now), ssh.FingerprintSHA256(now)
		}
		sshPlanWays(st, c)
		return "Identificações lidas.", nil
	})
}

// ---------------------------------------------------------------- install

// sshCarry installs and tests the key in the servers of c, with one approval
// (doc 06 §69.2). Each one ends on its own: a failure stops only its server.
func (a *App) sshCarry(c homepage.SSHCarry, pass map[string]string, out *homepage.SSHOutcome) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	key := st.Keys[c.Key]
	if key == nil {
		return a.sshFail(errors.New("esta chave não está mais no cofre"))
	}
	keyFile, err := a.sshEnc(dev, c.Key, key.Name)
	if err != nil {
		return a.sshFail(err)
	}
	items := c.Going()
	if len(items) == 0 || len(items) > maxCarry {
		return a.sshFail(fmt.Errorf("escolha de 1 a %d servidores", maxCarry))
	}
	seen := map[string]bool{}
	for _, i := range items {
		n := strings.ToLower(i.Name)
		id, ferr := st.FindServer(i.Name)
		switch {
		case !i.Known && !i.Checked || i.HostKey == "":
			return a.sshFail(fmt.Errorf("confira a identificação de %s e marque Conferi", i.Name))
		case seen[n] || i.New && (id != "" || ferr != nil):
			return a.sshFail(fmt.Errorf("já existe um servidor com o nome %s; dê outro nome", i.Name))
		}
		seen[n] = true
	}
	list, wipe, err := a.sshCarryReady(st, me, dev, items, items, c.Key, pass)
	defer wipe()
	if err != nil {
		return a.sshFail(err)
	}
	info := &request.SSH{Key: key.Name, KeyFP: sshkeys.Fingerprint(key.Public)}
	argv := []string{"ssh", "levar", key.Name}
	for _, x := range list {
		info.Targets = append(info.Targets, x.target())
		argv = append(argv, x.item.Name)
	}
	return a.sshAuthorized("ssh-install", sshCarryFiles(keyFile, list), argv, info, func(req *request.Request) (string, error) {
		a.lend.step(1)
		bad, err := a.sshCarryRecord(dev, req, c.Key, key.Public, list)
		if err != nil {
			return "", err
		}
		good := 0
		for n, x := range list {
			a.lend.step(n + 1)
			a.lend.mark(n+1, "now", "")
			res := homepage.SSHResult{ID: x.item.ID, Name: x.item.Name}
			err := bad[x.item.ID]
			installed := false
			if err == nil {
				installed, err = a.sshCarryOne(dev, req, x, c.Key, keyFile)
			}
			if err != nil {
				res.Text = "Não instalou: " + sentenceTail(err)
				if installed {
					res.Text = "A chave foi incluída, mas o teste não deu certo: " + sentenceTail(err)
				}
				_ = a.sshAudit(req.ID, "ssh_not_installed", map[string]any{"server": x.item.Name, "server_id": x.item.ID, "ssh_key": key.Name, "key_id": c.Key, "installed": installed, "error": err.Error()})
				a.lend.mark(n+1, "bad", "não deu certo")
			} else {
				good++
				res.OK, res.Text = true, "Pronto: já entra com "+key.Name
				a.lend.mark(n+1, "ok", "")
			}
			out.Results = append(out.Results, res)
		}
		a.sshOutcomeEnd(out, nil)
		return fmt.Sprintf("Chave %s em %d de %d servidores.", key.Name, good, len(list)), nil
	})
}

// sentenceTail is an error after a colon.
func sentenceTail(err error) string { return withPeriod(err.Error()) }

// sshCarryRecord writes, after the approval, the new servers and the change in
// progress of the others: closing the window in the middle loses nothing. bad
// are the ones that are not what was approved anymore; they are not touched.
func (a *App) sshCarryRecord(dev *keystore.Device, req *request.Request, keyID, public string, list []*sshCarried) (bad map[string]error, err error) {
	bad = map[string]error{}
	err = a.sshUpdate(dev, "ssh: levar a chave", nil, func(st *sshkeys.Store, me registry.Signer) error {
		key := st.Keys[keyID]
		if t, _ := st.KeyTrust(keyID, me); key == nil || t == sshkeys.Untrusted || key.Public != public {
			return errors.New("a chave mudou depois da aprovação; nada foi instalado")
		}
		for _, x := range list {
			id, was := x.item.ID, &x.v.Server
			if !x.item.New {
				if err := sshUnchanged(st, me, id, was); err != nil {
					bad[id] = err
					continue
				}
				v := st.Servers[id]
				if v.Key != keyID && v.Next != keyID {
					if err := a.sshAudit(req.ID, "ssh_change", map[string]any{"server": v.Name, "server_id": id, "ssh_key": key.Name, "key_id": keyID}); err != nil {
						return fmt.Errorf("%v; nada foi instalado", err)
					}
					v.Next = keyID
					st.SignServer(id, me)
				}
				*was = *v
				continue
			}
			if other, err := st.FindServer(was.Name); err != nil || other != "" {
				bad[id] = fmt.Errorf("já existe um servidor com o nome %s", was.Name)
				continue
			}
			if was.Via != "" && st.Servers[was.Via] == nil {
				bad[id] = errors.New("o servidor do caminho não está mais na lista")
				continue
			}
			v := *was
			v.Key, v.Next = "", keyID
			if err := a.sshAudit(req.ID, "ssh_server", map[string]any{"server": v.Name, "server_id": id, "address": fmt.Sprintf("%s:%d", v.Addr, v.Port),
				"ssh_user": v.User, "key_id": keyID, "ssh_key": key.Name, "host_key": ssh.FingerprintSHA256(x.v.Host)}); err != nil {
				return fmt.Errorf("%v; nada foi instalado", err)
			}
			st.Servers[id] = &v
			st.SignServer(id, me)
			*was = v
		}
		return nil
	})
	return bad, err
}

// sshCarryOne enters x with its key of today, adds the new one, leaves and
// enters with the new one. Only then the server uses it.
func (a *App) sshCarryOne(dev *keystore.Device, req *request.Request, x *sshCarried, keyID, keyFile string) (installed bool, err error) {
	pub, err := sshkeys.ParsePublic(x.v.Key.Public)
	if err != nil {
		return false, errors.New("a chave é inválida")
	}
	c, leave, err := a.sshEnter(dev, req, x.v, func() (*sshkeys.Private, error) { return a.sshOpenEntry(dev, req, x.entry) })
	if errors.Is(err, sshkeys.ErrLogin) {
		return false, fmt.Errorf("o servidor não aceitou a chave %s para o usuário %s", x.entry.name, x.v.Server.User)
	}
	if err != nil {
		return false, err
	}
	already, err := sshkeys.InstallKey(a.baseCtx(), c, keyID, pub)
	leave()
	if err != nil {
		return false, err
	}
	if err := a.sshAudit(req.ID, "ssh_installed", map[string]any{"server": x.v.Server.Name, "server_id": x.item.ID, "ssh_key": x.v.Key.Name, "key_id": keyID, "public": x.v.Key.Public,
		"old_key": x.entry.name, "old_public": x.entry.public, "already": already}); err != nil {
		return true, err
	}
	tried := a.sshTry(dev, req, x.v, keyID, keyFile)
	if errors.Is(tried, sshkeys.ErrLogin) {
		tried = fmt.Errorf("o servidor não aceitou a chave %s para o usuário %s", x.v.Key.Name, x.v.Server.User)
	}
	err = a.sshSettle(dev, x.item.ID, &x.v.Server, func(st *sshkeys.Store, v *sshkeys.Server) {
		v.AddStill(x.entry.name, x.entry.public)
		if tried == nil {
			a.sshSwap(st, x.item.ID, v, keyID)
		} else if v.Key != keyID {
			v.AddStill(x.v.Key.Name, x.v.Key.Public) // it is there now
		}
		x.v.Server = *v
	})
	if tried != nil {
		return true, tried
	}
	for _, h := range x.v.Via {
		if h.Entry == nil {
			a.sshAdoptOne(dev, h)
		}
	}
	return true, err
}

// sshEnter goes to v, checks its identity and enters with the key of open.
// leave closes everything.
func (a *App) sshEnter(dev *keystore.Device, req *request.Request, v *sshServer, open func() (*sshkeys.Private, error)) (c *ssh.Client, leave func(), err error) {
	path, err := a.sshReach(a.baseCtx(), dev, req, v)
	if err != nil {
		return nil, nil, err
	}
	key, err := open()
	if err == nil {
		c, err = sshkeys.Login(a.baseCtx(), path, v.target(), key)
		key.Wipe()
	}
	if err != nil {
		path.Close()
		return nil, nil, err
	}
	return c, func() { _ = c.Close(); path.Close() }, nil
}

// sshOutcomeEnd adds, after the work, which servers still know other keys and
// which files no known server needs anymore (doc 06 §69.5); gone are the keys
// that left.
func (a *App) sshOutcomeEnd(out *homepage.SSHOutcome, gone []string) {
	view := a.sshView()
	touched := map[string]bool{}
	for _, p := range gone {
		touched[p] = true
	}
	for i := range out.Results {
		r := &out.Results[i]
		if v := view.Server(r.ID); v != nil {
			for _, e := range v.Others() {
				r.Old = r.Old || e.Can
				touched[e.Public] = true
			}
		}
	}
	st, _, err := a.sshStore()
	if err != nil {
		return
	}
	for _, k := range sshLocalKeys(sshkeys.ReadConfig(sshkeys.UserDir())) {
		// Only the ones of this operation: the keys left in the servers.
		if sshOutside(k.Name) || k.Public == "" || !touched[k.Public] {
			continue
		}
		in := ""
		if id := st.KeyOf(k.Public); id != "" {
			in = registry.CleanName(st.Keys[id].Name)
		}
		if !sshFileNeeded(view, st, k) {
			out.Files = append(out.Files, homepage.SSHFileLeft{Name: k.Name, InVault: in})
		}
	}
}

// sshFileNeeded: some server EnvGuard sees is still entered with the file.
func sshFileNeeded(view homepage.SSHView, st *sshkeys.Store, k sshkeys.LocalKey) bool {
	ref, inVault := "arquivo:"+k.Name, "cofre:"+st.KeyOf(k.Public)
	for _, g := range view.Suggest {
		if g.InVault == "" && (g.Entry == ref || g.Entry == inVault) {
			return true
		}
	}
	return slices.ContainsFunc(view.All(), func(v homepage.SSHServer) bool {
		return v.State != homepage.SSHReady && v.Entry == ref
	})
}

// ---------------------------------------------------------------- remove

// sshRemoveKeys takes keys off servers, entering each with a key of the vault
// that already entered it and stays (doc 06 §69.5). Without one it refuses:
// the person would be left out.
func (a *App) sshRemoveKeys(drops []homepage.SSHDrop, out *homepage.SSHOutcome) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	st, me, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	hist := a.sshHistory()
	type removal struct {
		v    *sshServer
		stay string
		file string
		keys []sshkeys.Enter
	}
	var list []*removal
	var files []string
	info := &request.SSH{}
	argv := []string{"ssh", "tirar"}
	for _, d := range drops {
		s := st.Servers[d.ID]
		if s == nil {
			return a.sshFail(errServerGone)
		}
		known := slices.Clone(s.Still)
		if k := st.Keys[s.Key]; k != nil {
			known = append(known, sshkeys.Enter{Name: k.Name, Public: k.Public})
		}
		i := slices.IndexFunc(known, func(e sshkeys.Enter) bool { return sshkeys.Fingerprint(e.Public) == d.FP })
		if i < 0 {
			return a.sshFail(fmt.Errorf("esta chave não está mais na lista de %s", s.Name))
		}
		if k := st.Keys[s.Next]; k != nil && k.Public == known[i].Public {
			return a.sshFail(fmt.Errorf("%s está trocando para %s; continue ou cancele a troca antes", s.Name, k.Name))
		}
		j := slices.IndexFunc(list, func(r *removal) bool { return r.v.ID == d.ID })
		if j < 0 {
			j = len(list)
			list = append(list, &removal{v: &sshServer{ID: d.ID, Server: *s}})
		}
		list[j].keys = append(list[j].keys, known[i])
	}
	if len(list) == 0 || len(list) > maxCarry {
		return a.sshFail(fmt.Errorf("escolha de 1 a %d servidores", maxCarry))
	}
	for _, r := range list {
		leave := map[string]bool{}
		for _, e := range r.keys {
			leave[e.Public] = true
		}
		name := r.v.Server.Name
		if r.stay = sshStays(st, hist, r.v.ID, leave); r.stay == "" {
			return a.sshFail(fmt.Errorf("em %s, nenhuma outra chave do cofre já entrou; sem isso, você poderia ficar de fora. Teste outra antes, ou apague a linha no servidor à mão", name))
		}
		if r.v, err = a.sshResolveAs(st, me, r.v.ID, r.stay); err != nil {
			return a.sshFail(err)
		}
		if r.file, err = a.sshEnc(dev, r.stay, r.v.Key.Name); err != nil {
			return a.sshFail(err)
		}
		need, err := a.sshFiles(dev, r.v, r.file)
		if err != nil {
			return a.sshFail(err)
		}
		for _, f := range need {
			if !slices.Contains(files, f) {
				files = append(files, f)
			}
		}
		s := r.v.Server
		t := request.SSHTarget{SSHHop: request.SSHHop{Server: s.Name, User: s.User, Addr: s.Addr, Port: s.Port, HostKey: ssh.FingerprintSHA256(r.v.Host),
			Key: r.v.Key.Name, KeyFP: sshkeys.Fingerprint(r.v.Key.Public)}, From: r.v.From, Via: sshHops(r.v.Via)}
		for _, e := range r.keys {
			t.Drops = append(t.Drops, request.SSHKeyName{Name: registry.CleanName(e.Name), FP: sshkeys.Fingerprint(e.Public)})
		}
		info.Targets = append(info.Targets, t)
		argv = append(argv, s.Name)
	}
	one := func(req *request.Request, r *removal) error {
		if st, me, err := a.sshStore(); err != nil {
			return err
		} else if err := sshUnchanged(st, me, r.v.ID, &r.v.Server); err != nil {
			return err
		}
		c, leave, err := a.sshEnter(dev, req, r.v, func() (*sshkeys.Private, error) { return a.sshOpenOf(dev, req, r.file, r.v.Key.Public) })
		if errors.Is(err, sshkeys.ErrLogin) {
			return fmt.Errorf("o servidor não aceitou a chave %s; nada foi tirado", r.v.Key.Name)
		}
		if err != nil {
			return err
		}
		defer leave()
		current, err := sshkeys.ParsePublic(r.v.Key.Public)
		if err != nil {
			return err
		}
		for _, e := range r.keys {
			old, err := sshkeys.ParsePublic(e.Public)
			if err != nil {
				return fmt.Errorf("a chave %s é inválida", e.Name)
			}
			if _, err := sshkeys.RemoveKey(a.baseCtx(), c, old, current); err != nil {
				return err
			}
			if err := a.sshAudit(req.ID, "ssh_old_removed", map[string]any{"server": r.v.Server.Name, "server_id": r.v.ID, "old_key": e.Name, "old_public": e.Public, "ssh_key": r.v.Key.Name, "key_id": r.stay}); err != nil {
				return err
			}
			err = a.sshSettle(dev, r.v.ID, &r.v.Server, func(st *sshkeys.Store, v *sshkeys.Server) {
				if k := st.Keys[v.Key]; k == nil || k.Public == e.Public {
					v.Key = r.stay
				}
				v.DropStill(e.Public)
			})
			if err != nil {
				return err
			}
			// The next key is checked against what was just written.
			if st, _, err := a.sshStore(); err == nil && st.Servers[r.v.ID] != nil {
				r.v.Server = *st.Servers[r.v.ID]
			}
		}
		return nil
	}
	return a.sshAuthorized("ssh-remove-old", files, argv, info, func(req *request.Request) (string, error) {
		a.lend.step(1)
		good := 0
		for n, r := range list {
			a.lend.step(n + 1)
			a.lend.mark(n+1, "now", "")
			res := homepage.SSHResult{ID: r.v.ID, Name: r.v.Server.Name}
			if err := one(req, r); err != nil {
				res.Text = "Não deu certo: " + sentenceTail(err)
				a.lend.mark(n+1, "bad", "não deu certo")
			} else {
				good++
				var names []string
				for _, e := range r.keys {
					names = append(names, registry.CleanName(e.Name))
				}
				res.OK, res.Text = true, strings.Join(names, ", ")+" não entra mais"
				a.lend.mark(n+1, "ok", "")
			}
			out.Results = append(out.Results, res)
		}
		var gone []string
		for _, r := range list {
			for _, e := range r.keys {
				gone = append(gone, e.Public)
			}
		}
		a.sshOutcomeEnd(out, gone)
		return fmt.Sprintf("Chaves tiradas de %d de %d servidores.", good, len(list)), nil
	})
}

// ---------------------------------------------------------------- the file

// sshDeleteFile deletes a key file of ~/.ssh after an approval, and only when
// the copy of the vault opens and is the same key (doc 06 §69.5). A key that
// is not in the vault is kept there first.
func (a *App) sshDeleteFile(file, pass, name string) int {
	dev, err := a.homeDevice()
	if err != nil {
		return a.sshFail(err)
	}
	if sshOutside(file) {
		return a.sshFail(errors.New("o EnvGuard só apaga arquivos da pasta .ssh"))
	}
	p, k, err := sshLocal(file, pass)
	if err != nil {
		return a.sshFail(err)
	}
	defer p.Wipe()
	raw, err := sshkeys.ReadKeyFile(k.Path)
	if err != nil {
		return a.sshFail(err)
	}
	sum := sha256Hex(raw)
	clear(raw)
	if why, err := a.sshGitUses(dev, k.Path); err != nil {
		return a.sshFail(err)
	} else if why != "" {
		return a.sshFail(errors.New(why))
	}
	st, _, err := a.sshStore()
	if err != nil {
		return a.sshFail(err)
	}
	id := st.KeyOf(p.Public())
	info := &request.SSH{KeyFP: sshkeys.Fingerprint(p.Public()), KeyFile: file, Keep: id == ""}
	var files []string
	if id == "" {
		if name = registry.CleanName(name); name == "" {
			name = file
		}
		info.Key = name
	} else {
		info.Key = st.Keys[id].Name
		enc, err := a.sshEnc(dev, id, info.Key)
		if err != nil {
			return a.sshFail(err)
		}
		files = []string{enc}
	}
	return a.sshAuthorized("ssh-file-delete", files, []string{"ssh", "apagar-arquivo", file}, info, func(req *request.Request) (string, error) {
		same := func() error {
			now, err := sshkeys.ReadKeyFile(k.Path)
			defer clear(now)
			if err != nil || sha256Hex(now) != sum {
				return errors.New("o arquivo mudou depois da aprovação; ele não foi apagado")
			}
			return nil
		}
		if err := same(); err != nil {
			return "", err
		}
		msg := ""
		if id == "" {
			copied, err := p.Clone()
			if err != nil {
				return "", err
			}
			if id, err = a.sshAddKey(copied, name, true); err != nil {
				return "", fmt.Errorf("%w; o arquivo não foi apagado", err)
			}
			msg = "Chave " + name + " guardada no cofre. "
		}
		// The copy of the vault opens and is this very key.
		enc := filepath.Join(a.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
		data, err := os.ReadFile(enc)
		if err != nil {
			return "", errors.New("a cópia do cofre não abriu; o arquivo não foi apagado")
		}
		sha := sha256Hex(data)
		for _, f := range req.Files {
			if f.Path == enc {
				sha = f.SHA256
			}
		}
		kept, err := a.sshOpenKey(dev, enc, sha, p.Public())
		if err != nil {
			return "", fmt.Errorf("%w; o arquivo não foi apagado", err)
		}
		defer kept.Wipe()
		if !kept.Same(p) {
			return "", errors.New("a cópia do cofre não é igual ao arquivo; ele não foi apagado")
		}
		if err := same(); err != nil {
			return "", err
		}
		if err := a.sshAudit(req.ID, "ssh_file_deleted", map[string]any{"ssh_key": info.Key, "key_id": id, "filename": file}); err != nil {
			return "", fmt.Errorf("%v; o arquivo não foi apagado", err)
		}
		if err := os.Remove(k.Path); err != nil {
			return "", errors.New("não foi possível apagar o arquivo; ele continua na pasta .ssh")
		}
		return msg + "Arquivo " + file + " apagado. A chave continua no cofre, como " + info.Key + ".", nil
	})
}
