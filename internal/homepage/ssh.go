package homepage

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Segredos → Chaves SSH (doc 06 §41.6): names, public keys and states only.
// No page shows a private key.

// SSHView is the list of keys, each with its servers.
type SSHView struct {
	Error string // ssh.json could not be read
	Keys  []SSHKey
	Lost  []SSHServer // servers whose key is not in the vault
	Local []SSHLocal  // private keys in ~/.ssh
	// Suggest are the servers of ~/.ssh/config.
	Suggest []SSHSuggestion
	// Partial: something of ~/.ssh/config was not read (doc 06 §69.7).
	Partial bool
}

// All are the servers, once each: one changing keys is under both.
func (v SSHView) All() []SSHServer {
	var out []SSHServer
	seen := map[string]bool{}
	add := func(list []SSHServer) {
		for _, x := range list {
			if !seen[x.ID] {
				seen[x.ID] = true
				out = append(out, x)
			}
		}
	}
	for _, k := range v.Keys {
		add(k.Servers)
	}
	add(v.Lost)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Server is a server of the list, or nil.
func (v SSHView) Server(id string) *SSHServer {
	for _, x := range v.All() {
		if x.ID == id && id != "" {
			return &x
		}
	}
	return nil
}

// Servers counts the servers of the list.
func (v SSHView) Servers() int { return len(v.All()) }

// KeyProject is a project a key is attached to.
type KeyProject struct{ ID, Name string }

// SSHKey is one key.
type SSHKey struct {
	Projects                            []KeyProject // where the key is attached (doc 06 §59)
	ID, Name, Type, Public, Fingerprint string
	// File is the copy still in ~/.ssh ("" when there is none); FileLocked,
	// that it has a password. Mark is how its line ends in the servers.
	File       string
	FileLocked bool
	Mark       string
	Brought    bool
	// Bad: changed outside EnvGuard. NoAccess: this computer does not open
	// it. From names the computer that made it, when it was another one.
	Bad, NoAccess bool
	From          string
	EncPath       string
	Servers       []SSHServer // also the ones changing to it
	EntersIn      []SSHRef    // where it is known to enter
}

// SSHRef is a server by its name.
type SSHRef struct{ ID, Name string }

// The states of a server (doc 06 §69.3), the first that counts.
const (
	SSHBad      = "fora"     // changed outside EnvGuard
	SSHNoKey    = "sem"      // no key
	SSHInstall  = "instalar" // the key is not there yet
	SSHStopped  = "parada"   // a change that did not end
	SSHUntested = "testar"   // no connection with this key yet
	SSHReady    = "pronto"
)

// SSHEnter is a key known to enter a server.
type SSHEnter struct {
	Name, Public, Fingerprint, Mark string
	Own                             bool // the one the server uses
	Can                             bool // another key of the vault already entered
}

// SSHServer is one server.
type SSHServer struct {
	ID, Name, Addr, User, Key, Fingerprint string
	Port                                   int
	Bad                                    bool
	From                                   string // recorded by another computer, not yet used here
	State, KeyName                         string
	// New is the key of a change in progress, still to enter; Installed, that
	// it is already there. Entry is the key that enters today, when known.
	NewID, NewName string
	Installed      bool
	Entry          string
	Enter          []SSHEnter
	// Options are the path and the ports (doc 06 §63); ViaName names the
	// server in the way. Broken says why the path does not work.
	Options         SSHOptions
	ViaName, Broken string
}

// SSHOptions are Mais opções of a server.
type SSHOptions struct {
	Via          string // server id
	Ports        []SSHPort
	Socks, Alive int
}

// SSHPort is a port of this computer and where it leads, as typed.
type SSHPort struct{ Local, Dest string }

// Tunnels reports whether a port opens on this computer.
func (o SSHOptions) Tunnels() bool { return len(o.Ports) > 0 || o.Socks != 0 }

// Any reports whether something was chosen: Mais opções starts open.
func (o SSHOptions) Any() bool { return o.Via != "" || o.Tunnels() || o.Alive != 0 }

// Lines are the ports of the form: the ones there are, or an empty one.
func (o SSHOptions) Lines() []SSHPort {
	if len(o.Ports) == 0 {
		return []SSHPort{{}}
	}
	return o.Ports
}

// Where is "deploy@10.0.0.5", with the port when it is not 22.
func (v SSHServer) Where() string {
	s := v.User + "@" + v.Addr
	if v.Port != 22 {
		s += ", porta " + strconv.Itoa(v.Port)
	}
	return s
}

// SSHLocal is a private key file of ~/.ssh.
type SSHLocal struct {
	Name      string
	Encrypted bool
	InVault   string // the name of the same key in the vault
	Outside   bool   // not in ~/.ssh: Name is the path
}

// SSHSuggestion is a server of ~/.ssh/config.
type SSHSuggestion struct {
	Name, Addr, User string
	Port             int
	Key              string // file name of the key it uses
	Options          SSHOptions
	// NeedsJump is the suggestion to record first: its path goes through it.
	NeedsJump string
	// Entry is Key as the path to the servers names it. Git: a git service,
	// where nothing is installed. InVault is the same server in the list.
	Entry                string
	Git                  bool
	InVault, InVaultName string
}

// SSHForm is what the server form sends.
type SSHForm struct {
	ID, Key, Name, Addr, User, HostKey string
	Port                               int
	Options                            SSHOptions
	// Then is the suggestion to come back to after saving this one, with the
	// key ThenKey.
	Then, ThenKey string
	// Carry: it came from Levar aos servidores, and goes back there.
	Carry bool
}

// SSHCheck is the conference of a server's identity.
type SSHCheck struct {
	SSHForm
	Fingerprint string
	// Known: this computer already knows the server. Saved: the identity is
	// the one saved. Old is the saved one when it changed.
	Known, Saved bool
	Old          string
	// Same: only other data of a saved server changed; nothing to compare.
	// Ask: the identity is only seen from another server, which takes an
	// approval (ReadHost).
	Same, Ask bool
	// Dup is the server already recorded with the same address and user.
	DupID, DupName string
}

// SSHActions are what the page asks of the program. Those with a Window ask
// an approval.
type SSHActions struct {
	View func() SSHView
	// Create and Bring give the id of the key, to attach it to the project of
	// the page.
	Create func(name string) (id, msg string, err error)
	Bring  func(file, passphrase, name string) (id, msg string, err error)
	// SetProjects makes projects the ones of the key: it only organizes.
	SetProjects func(id string, projects []string) (string, error)
	CheckServer func(f SSHForm) (SSHCheck, error)
	// ReadHost is CheckServer through the servers in the way; with only the
	// ID in f, it is CheckHost. Without an answer (denied), msg says so.
	ReadHost   func(w *Window, f SSHForm) (c SSHCheck, msg string, err error)
	SaveServer func(f SSHForm) (string, error)
	DropServer func(id string) (string, error)
	CheckHost  func(id string) (SSHCheck, error)
	AcceptHost func(w *Window, id, hostKey string) (string, error)
	// Test enters with the key given or, with "", with the one of the server;
	// the key that enters becomes the server's.
	Test func(w *Window, id, key string) (string, error)
	// PlanCarry fills the servers marked and reads their identities. With an
	// error, c may still say more than before.
	PlanCarry func(c SSHCarry) (SSHCarry, error)
	// ReadHosts reads, with one approval, the identities behind others; Carry
	// installs and tests the key; RemoveKeys takes keys off. Without results,
	// msg says why (denied). pass has the passwords by SSHCarryItem.Entry.
	ReadHosts    func(w *Window, c SSHCarry, pass map[string]string) (SSHCarry, string, error)
	Carry        func(w *Window, c SSHCarry, pass map[string]string) (SSHOutcome, string, error)
	RemoveKeys   func(w *Window, drops []SSHDrop) (SSHOutcome, string, error)
	CancelChange func(id string) (string, error)
	Rename       func(key, name string) (string, error)
	// BringData is Bring of a file chosen in the browser.
	BringData func(file string, data []byte, passphrase, name string) (id, msg string, err error)
	Delete    func(w *Window, key string) (string, error)
	// DeleteFile deletes a key file of ~/.ssh, after keeping it in the vault
	// when it is not there (then with name).
	DeleteFile func(w *Window, file, passphrase, name string) (string, error)
}

const sshPage = "/ssh"

// sshReopen is the modal that shows again with what was typed.
type sshReopen struct {
	Modal string
	Form  SSHForm
	Name  string // new key
	File  string
	Marks []string // the servers to mark in Levar aos servidores
	Check *SSHCheck
	Error string
	KeyIn *SSHKey // nil: a server without a key
	Srv   *SSHServer
	// Jump is the suggestion to record before Form (modal "caminho"), with
	// the key JumpKey.
	Jump    string
	JumpKey string
	// Levar aos servidores (sshcarry.go).
	Carry   *SSHCarry
	Picks   []sshPicks
	Outcome *sshOutcomeView
	// Srvs are the servers of Tirar; Old marks what is not in use.
	Srvs []SSHServer
	Old  bool
	// Local is the file of Apagar o arquivo.
	Local *SSHLocal
}

// Vias are the servers a server may go through: the usable ones, but itself.
func (re *sshReopen) Vias(v SSHView) []SSHServer {
	return slices.DeleteFunc(v.All(), func(x SSHServer) bool {
		return x.Bad || x.Key == "" || x.ID == re.Form.ID
	})
}

// sshAsk asks the approval that reads an identity through other servers. The
// next page of the tab shows the result, or the form with what was typed.
func (s *Server) sshAsk(w http.ResponseWriter, r *http.Request, base string, f SSHForm) (string, error) {
	keep := func(re *sshReopen) {
		s.mu.Lock()
		s.sshNext = re
		s.mu.Unlock()
	}
	return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação abriu numa nova janela.", opKind{what: "ler a identificação do servidor"}, func(win *Window) (string, error) {
		c, msg, err := s.SSH.ReadHost(win, f)
		switch {
		case err == nil && c.Fingerprint != "":
			c.Then, c.ThenKey = f.Then, f.ThenKey
			keep(&sshReopen{Modal: "conferir", Check: &c})
			return "", nil
		case f.Addr == "": // a saved server: nothing was typed
			return msg, err
		case err != nil:
			msg = sentenceOf(err.Error())
		}
		keep(&sshReopen{Modal: "servidor", Form: f, Error: msg})
		return "", nil
	})
}

func (s *Server) sshRoutes(mux *http.ServeMux, host, base string) {
	if s.SSH == nil {
		return
	}
	x := s.SSH
	val := func(r *http.Request, k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	post := func(path string, fn func(w http.ResponseWriter, r *http.Request) (string, error)) {
		mux.HandleFunc(base+sshPage+path, s.tabAction(host, base, sshPage, fn))
	}
	lend := func(w http.ResponseWriter, r *http.Request, what string, fn func(*Window) (string, error)) (string, error) {
		return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação abriu numa nova janela.", opKind{what: what}, fn)
	}
	// A key made or brought in the page of a project stays in it.
	keep := func(r *http.Request, id, msg string, err error) (string, error) {
		p := s.inTab(r, partKeys)
		if err != nil || p == nil || s.ProjectKeys == nil {
			return msg, err
		}
		if _, err := s.ProjectKeys(p.ID, []string{id}, ""); err != nil && err != ErrLater {
			return msg + " Ela ficou sem projeto: " + sentence(err.Error()), nil
		}
		return msg + " Ela já está no projeto " + p.Name + ".", nil
	}
	// A new key goes on to the servers (doc 06 §69.2).
	carry := func(w http.ResponseWriter, r *http.Request, id, msg string, err error) (string, error) {
		if msg, err = keep(r, id, msg, err); err != nil || id == "" {
			return msg, err
		}
		s.redirectTo(w, r, s.carryURL(r, base, id, r.PostForm["marcar"]), msg)
		return "", errAnswered
	}
	post("/nova", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id, msg, err := x.Create(val(r, "nome"))
		return carry(w, r, id, msg, err)
	})
	post("/trazer", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id, msg, err := x.Bring(val(r, "arquivo"), r.PostFormValue("senha"), val(r, "nome"))
		return carry(w, r, id, msg, err)
	})
	s.carryRoutes(host, base, mux, post, keep)
	post("/projetos", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		if x.SetProjects == nil {
			return "", errNotFound
		}
		return x.SetProjects(val(r, "chave"), r.PostForm["projeto"])
	})
	post("/servidor/conferir", func(w http.ResponseWriter, r *http.Request) (string, error) {
		f, err := sshForm(r)
		if err != nil {
			return "", err
		}
		c, err := x.CheckServer(f)
		if err != nil {
			return "", err
		}
		if c.Same {
			return x.SaveServer(c.SSHForm)
		}
		if c.DupID != "" {
			// The same server again: the key goes to the one that is there.
			s.redirectTo(w, r, s.carryURL(r, base, f.Key, []string{"id:" + c.DupID}), "Já está no cofre como "+c.DupName+".")
			return "", errAnswered
		}
		if c.Ask {
			return s.sshAsk(w, r, base, f)
		}
		s.sshShow(w, r, base, &sshReopen{Modal: "conferir", Check: &c})
		return "", errAnswered
	})
	post("/servidor/salvar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		f, err := sshForm(r)
		if err != nil {
			return "", err
		}
		msg, err := x.SaveServer(f)
		if err == nil && f.Then != "" {
			// The server in the way is there: back to the one that needs it.
			http.Redirect(w, r, withQuery(withQuery(base+s.tabBack(r, sshPage), "servidor", f.ThenKey), "sugestao", f.Then), http.StatusSeeOther)
			return "", errAnswered
		}
		if err == nil && f.Carry {
			// Back to the servers marked before, with this one.
			s.snap.forget()
			for _, v := range x.View().All() {
				if v.Name != f.Name {
					continue
				}
				c := s.draft(f.Key)
				if c == nil {
					c = &SSHCarry{Key: f.Key}
				}
				c.Items = append(c.Items, SSHCarryItem{Pick: "id:" + v.ID, Entry: v.Entry})
				s.setDraft(c)
				s.redirectTo(w, r, withQuery(s.carryURL(r, base, f.Key, nil), "continuar", "1"), "Servidor "+f.Name+" salvo.")
				return "", errAnswered
			}
		}
		return msg, err
	})
	post("/servidor/remover", func(_ http.ResponseWriter, r *http.Request) (string, error) { return x.DropServer(val(r, "id")) })
	post("/servidor/identificacao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		c, err := x.CheckHost(val(r, "id"))
		if err != nil {
			return "", err
		}
		if c.Ask {
			return s.sshAsk(w, r, base, SSHForm{ID: c.ID})
		}
		s.sshShow(w, r, base, &sshReopen{Modal: "conferir", Check: &c})
		return "", errAnswered
	})
	post("/servidor/aceitar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id, hk := val(r, "id"), val(r, "identificacao")
		return lend(w, r, "aceitar a nova identificação", func(win *Window) (string, error) { return x.AcceptHost(win, id, hk) })
	})
	post("/testar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id, key := val(r, "id"), val(r, "chave")
		if id == "" {
			return "", errors.New("escolha o servidor")
		}
		return lend(w, r, "testar a conexão", func(win *Window) (string, error) { return x.Test(win, id, key) })
	})
	post("/excluir", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id := val(r, "chave")
		return lend(w, r, "excluir a chave", func(win *Window) (string, error) { return x.Delete(win, id) })
	})
	post("/exportar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.Export == nil {
			return "", errNotFound
		}
		for _, k := range x.View().Keys {
			if k.ID != val(r, "chave") {
				continue
			}
			files, err := validFiles([]string{k.EncPath})
			if err != nil {
				return "", err
			}
			return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação para baixar a cópia abriu numa nova janela.", opKind{what: "baixar uma cópia da chave " + k.Name, cont: true, kind: "exportar"}, func(win *Window) (string, error) { return s.Export(win, files) })
		}
		return "", errors.New("esta chave não está mais no cofre")
	})
}

// sshForm reads the server form; the port is optional.
func sshForm(r *http.Request) (SSHForm, error) {
	v := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	f := SSHForm{ID: v("id"), Key: v("chave"), Name: v("nome"), Addr: v("endereco"), User: v("usuario"), HostKey: v("identificacao"), Port: 22}
	if p := v("porta"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return f, errors.New("a porta é um número (o normal é 22)")
		}
		f.Port = n
	}
	f.Then, f.ThenKey, f.Carry = v("depois"), v("chave_depois"), v("volta") != ""
	f.Options.Via = v("por")
	local, dest := r.PostForm["porta_local"], r.PostForm["porta_destino"]
	for i := range local {
		p := SSHPort{Local: strings.TrimSpace(local[i])}
		if i < len(dest) {
			p.Dest = strings.TrimSpace(dest[i])
		}
		if p.Local != "" || p.Dest != "" { // an empty line is not a port
			f.Options.Ports = append(f.Options.Ports, p)
		}
	}
	for _, n := range []struct {
		field, bad string
		to         *int
	}{{"proxy", "a porta do proxy é um número, como 1080", &f.Options.Socks}, {"ativa", "o intervalo para manter a conexão ativa é um número de segundos", &f.Options.Alive}} {
		if t := v(n.field); t != "" {
			x, err := strconv.Atoi(t)
			if err != nil || x < 1 {
				return f, errors.New(n.bad)
			}
			*n.to = x
		}
	}
	return f, nil
}

// sshShow answers with the page and a modal open.
func (s *Server) sshShow(w http.ResponseWriter, r *http.Request, base string, re *sshReopen) {
	d := s.build(r, base, s.tabPage(r, sshPage), time.Time{})
	s.sshOpen(&d, re)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if re.Error != "" {
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = pageTmpl.Execute(w, d)
}

// sshOpen puts the modal in the page, with its key and server; one whose key
// or server is not there stays closed.
func (s *Server) sshOpen(d *pageData, re *sshReopen) {
	key, id := re.Form.Key, re.Form.ID
	switch {
	case re.Check != nil:
		key, id = re.Check.Key, re.Check.ID
	case re.Carry != nil:
		key = re.Carry.Key
	}
	re.Srv = d.SSH.Server(id)
	if key == "" && re.Srv != nil {
		key = re.Srv.Key
	}
	for i := range d.SSH.Keys {
		if d.SSH.Keys[i].ID == key && key != "" {
			re.KeyIn = &d.SSH.Keys[i]
		}
	}
	switch re.Modal {
	case "servidor", "conferir":
		if re.KeyIn == nil && re.Srv == nil { // a server may be without a key
			return
		}
	case "caminho", "projetos", "renomear":
		if re.KeyIn == nil {
			return
		}
	case "levar":
		if re.KeyIn == nil || re.KeyIn.Bad {
			return
		}
		d.fillPicks(re)
	case "levar-conferir":
		if re.KeyIn == nil {
			return
		}
	case "trocar":
		if re.Srv == nil {
			return
		}
	case "tirar":
		if len(re.Srvs) == 0 {
			return
		}
	case "arquivo":
		if re.Local == nil {
			return
		}
	}
	d.SSHOpen = re
}

// sshRefill reopens the form of an action that failed. A password never
// comes back in the page.
func (s *Server) sshRefill(d *pageData, r *http.Request) {
	path, ok := strings.CutPrefix(r.URL.Path, d.Base+sshPage)
	if !ok || d.SSH == nil {
		return
	}
	f, _ := sshForm(r)
	re := &sshReopen{Form: f, Name: f.Name, File: strings.TrimSpace(r.PostFormValue("arquivo")), Marks: r.PostForm["marcar"], Error: d.Error}
	switch path {
	case "/nova":
		re.Modal = "nova"
	case "/trazer":
		re.Modal = "trazer"
	case "/servidor/conferir", "/servidor/salvar":
		re.Modal = "servidor"
	case "/levar/conferir":
		re.Modal, re.Carry = "levar", s.draft(f.Key)
	case "/levar/ler", "/levar/instalar":
		if re.Modal, re.Carry = "levar-conferir", s.draft(""); re.Carry == nil || re.Carry.ID != r.PostFormValue("plano") {
			return
		}
	case "/renomear":
		re.Modal = "renomear"
	case "/apagar-arquivo":
		re.Modal, re.Local = "arquivo", d.SSH.local(re.File)
	default:
		return
	}
	if re.Modal == "levar" && re.Carry == nil {
		return
	}
	s.sshOpen(d, re)
	if d.SSHOpen != nil {
		d.Error = ""
	}
}

// local is a key file of the list, or nil.
func (v SSHView) local(name string) *SSHLocal {
	for _, l := range v.Local {
		if l.Name == name && !l.Outside {
			return &l
		}
	}
	return nil
}

// sshModal opens a modal by the address: ?nova, ?trazer, ?servidor=<chave>,
// ?editar=<servidor>, ?projetos=<chave>, ?levar=<chave>, ?trocar=<servidor>,
// ?tirar=<servidor>, ?apagar=<arquivo> and ?nome-chave=<chave>.
func (s *Server) sshModal(d *pageData, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	next := s.sshNext
	if r.Method == http.MethodGet {
		s.sshNext = nil
	}
	s.mu.Unlock()
	switch {
	case next != nil && r.Method == http.MethodGet:
		s.sshOpen(d, next)
	case q.Has("nova"):
		s.sshOpen(d, &sshReopen{Modal: "nova", Marks: q["marcar"]})
	case q.Has("trazer"):
		s.sshOpen(d, &sshReopen{Modal: "trazer", Marks: q["marcar"], File: q.Get("trazer")})
	case q.Get("levar") != "":
		c := &SSHCarry{Key: q.Get("levar")}
		if q.Has("continuar") {
			if old := s.draft(c.Key); old != nil {
				c = old
			}
		}
		for _, p := range q["marcar"] {
			c.Items = append(c.Items, SSHCarryItem{Pick: p})
		}
		s.sshOpen(d, &sshReopen{Modal: "levar", Carry: c})
	case q.Get("trocar") != "":
		s.sshOpen(d, &sshReopen{Modal: "trocar", Form: SSHForm{ID: q.Get("trocar")}})
	case q.Get("tirar") != "":
		re := &sshReopen{Modal: "tirar", Old: q.Has("antigas")}
		for _, id := range q["tirar"] {
			if v := d.SSH.Server(id); v != nil && len(v.Enter) > 0 {
				re.Srvs = append(re.Srvs, *v)
			}
		}
		s.sshOpen(d, re)
	case q.Get("apagar") != "":
		s.sshOpen(d, &sshReopen{Modal: "arquivo", Local: d.SSH.local(q.Get("apagar"))})
	case q.Get("nome-chave") != "":
		s.sshOpen(d, &sshReopen{Modal: "renomear", Form: SSHForm{Key: q.Get("nome-chave")}})
	case q.Get("servidor") != "":
		re := &sshReopen{Modal: "servidor", Form: SSHForm{Key: q.Get("servidor"), Port: 22, Carry: q.Has("volta")}}
		for _, g := range d.SSH.Suggest {
			if g.Name == q.Get("sugestao") {
				re.Form.Name, re.Form.Addr, re.Form.User, re.Form.Port, re.Form.Options = g.Name, g.Addr, g.User, g.Port, g.Options
				if g.NeedsJump != "" {
					re.Modal, re.Jump, re.JumpKey = "caminho", g.NeedsJump, d.SSH.keyFor(g.NeedsJump, re.Form.Key)
				}
			}
		}
		if t := q.Get("depois"); t != "" {
			re.Form.Then, re.Form.ThenKey = t, q.Get("chave_depois")
		}
		s.sshOpen(d, re)
	case q.Get("editar") != "":
		if v := d.SSH.Server(q.Get("editar")); v != nil && !v.Bad {
			s.sshOpen(d, &sshReopen{Modal: "servidor", Form: SSHForm{ID: v.ID, Key: v.Key, Name: v.Name, Addr: v.Addr, User: v.User, Port: v.Port, Options: v.Options}})
		}
	case q.Get("projetos") != "":
		s.sshOpen(d, &sshReopen{Modal: "projetos", Form: SSHForm{Key: q.Get("projetos")}})
	}
}

// keyFor is the key whose file the suggestion name uses, or other.
func (v SSHView) keyFor(name, other string) string {
	for _, g := range v.Suggest {
		for _, k := range v.Keys {
			if g.Name == name && g.Key != "" && k.File == g.Key {
				return k.ID
			}
		}
	}
	return other
}

// SuggestFor are the suggestions not yet recorded, those that use the key's
// file first.
func (re *sshReopen) SuggestFor(v SSHView) []SSHSuggestion {
	have := map[string]bool{}
	for _, x := range v.All() {
		have[fmt.Sprintf("%s@%s:%d", x.User, x.Addr, x.Port)] = true
	}
	var first, rest []SSHSuggestion
	for _, g := range v.Suggest {
		switch {
		case g.Git || g.InVault != "" || have[fmt.Sprintf("%s@%s:%d", g.User, g.Addr, g.Port)]:
		case re.KeyIn != nil && re.KeyIn.File != "" && g.Key == re.KeyIn.File:
			first = append(first, g)
		default:
			rest = append(rest, g)
		}
	}
	return append(first, rest...)
}

// sshRowView is a server inside the page, for its templates. One changing
// keys has a line under each: Uid tells their forms apart.
type sshRowView struct {
	D   pageData
	Srv SSHServer
	Uid string
}

func sshRow(d pageData, v SSHServer, key string) sshRowView {
	return sshRowView{D: d, Srv: v, Uid: v.ID + "-" + key}
}

// Next is the key that is not there yet, or not tested.
func (v SSHServer) Next() string {
	if v.NewID != "" {
		return v.NewID
	}
	return v.Key
}

// Others are the known keys that enter besides the server's.
func (v SSHServer) Others() []SSHEnter {
	return slices.DeleteFunc(slices.Clone(v.Enter), func(e SSHEnter) bool { return e.Own })
}

// ListedServers are the servers of the keys of the list, once each.
func (d pageData) ListedServers() []SSHServer { return SSHView{Keys: d.Keys}.All() }

// Usable are the keys that can go to a server, but the one it uses.
func (v SSHView) Usable(but string) []SSHKey {
	return slices.DeleteFunc(slices.Clone(v.Keys), func(k SSHKey) bool { return k.Bad || k.NoAccess || k.ID == but })
}

// Pending are the servers that do not use the key yet: where the person may
// have put it by hand.
func (v SSHView) Pending(key string) []SSHServer {
	return slices.DeleteFunc(v.All(), func(x SSHServer) bool {
		return x.Bad || x.Broken != "" || x.Key == key && x.State == SSHReady
	})
}

// TakeOff is Tirar for several servers.
func (d pageData) TakeOff(ids []string, old bool) string {
	u := d.Base + d.path() + d.Qs
	for _, id := range ids {
		u = withQuery(u, "tirar", id)
	}
	if old {
		u = withQuery(u, "antigas", "1")
	}
	return u
}

// RefIDs are the ids of refs, for TakeOff.
func (k SSHKey) RefIDs() []string {
	var out []string
	for _, x := range k.EntersIn {
		out = append(out, x.ID)
	}
	return out
}
