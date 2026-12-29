package homepage

import (
	"errors"
	"fmt"
	"net/http"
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
}

// Servers counts the servers of the list.
func (v SSHView) Servers() int {
	n := len(v.Lost)
	for _, k := range v.Keys {
		n += len(k.Servers)
	}
	return n
}

// ServersWithout are the usable servers of the other keys: where the key id
// can be installed.
func (v SSHView) ServersWithout(id string) []SSHServer {
	var out []SSHServer
	for _, k := range v.Keys {
		if k.ID == id || k.Bad || k.NoAccess {
			continue
		}
		for _, s := range k.Servers {
			if !s.Bad {
				out = append(out, s)
			}
		}
	}
	return out
}

// KeyProject is a project a key is attached to.
type KeyProject struct{ ID, Name string }

// SSHKey is one key.
type SSHKey struct {
	Projects                            []KeyProject // where the key is attached (doc 06 §59)
	ID, Name, Type, Public, Fingerprint string
	// File is the copy still in ~/.ssh ("" when there is none); CanDelete
	// says a connection already worked, WhyNot why the file cannot go.
	File      string
	CanDelete bool
	WhyNot    string
	Brought   bool
	// Bad: changed outside EnvGuard. NoAccess: this computer does not open
	// it. From names the computer that made it, when it was another one.
	Bad, NoAccess bool
	From          string
	EncPath       string
	Servers       []SSHServer
}

// SSHServer is one server.
type SSHServer struct {
	ID, Name, Addr, User, Key, Fingerprint string
	Port                                   int
	Bad                                    bool
	From                                   string // recorded by another computer, not yet used here
	Tested                                 bool
	// New is the key installed and not yet tested; Old, the one that can
	// leave the server after the test (§41.2.1).
	NewID, NewName, OldName string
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
}

// SSHSuggestion is a server of ~/.ssh/config.
type SSHSuggestion struct {
	Name, Addr, User string
	Port             int
	Key              string // file name of the key it uses
	Options          SSHOptions
	// NeedsJump is the suggestion to record first: its path goes through it.
	NeedsJump string
}

// SSHForm is what the server form sends.
type SSHForm struct {
	ID, Key, Name, Addr, User, HostKey string
	Port                               int
	Options                            SSHOptions
	// Then is the suggestion to come back to after saving this one, with the
	// key ThenKey.
	Then, ThenKey string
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
	Test       func(w *Window, id string) (string, error)
	// Install enters the server with the old key ("cofre:<id>" or
	// "arquivo:<nome>") and adds the key newKey.
	Install   func(w *Window, id, newKey, oldKey, passphrase string) (string, error)
	RemoveOld func(w *Window, id string) (string, error)
	Delete    func(w *Window, key string) (string, error)
	// DeleteFile deletes the copy of the key in ~/.ssh.
	DeleteFile func(key string) (string, error)
}

const sshPage = "/ssh"

// sshReopen is the modal that shows again with what was typed.
type sshReopen struct {
	Modal string // "nova", "trazer", "servidor", "conferir", "instalar", "caminho", "projetos"
	Form  SSHForm
	Name  string // new key
	File  string
	Old   string
	Check *SSHCheck
	Error string
	KeyIn *SSHKey
	Srv   *SSHServer
	// NewKey is the key to install (the one of ?chave=, or typed before).
	NewKey string
	// Jump is the suggestion to record before Form (modal "caminho"), with
	// the key JumpKey.
	Jump    string
	JumpKey string
}

// Vias are the servers a server may go through: the usable ones, but itself.
func (re *sshReopen) Vias(v SSHView) []SSHServer {
	var out []SSHServer
	for _, k := range v.Keys {
		for _, x := range k.Servers {
			if !k.Bad && !x.Bad && x.ID != re.Form.ID {
				out = append(out, x)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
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
	post("/nova", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		id, msg, err := x.Create(val(r, "nome"))
		return keep(r, id, msg, err)
	})
	post("/trazer", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		id, msg, err := x.Bring(val(r, "arquivo"), r.PostFormValue("senha"), val(r, "nome"))
		return keep(r, id, msg, err)
	})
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
		id := val(r, "id")
		return lend(w, r, "testar a conexão", func(win *Window) (string, error) { return x.Test(win, id) })
	})
	post("/instalar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id, neu, old, pass := val(r, "id"), val(r, "nova"), val(r, "antiga"), r.PostFormValue("senha")
		if old == "" {
			return "", errors.New("escolha a chave com que você entra hoje neste servidor")
		}
		return lend(w, r, "instalar a chave no servidor", func(win *Window) (string, error) { return x.Install(win, id, neu, old, pass) })
	})
	post("/tirar-antiga", func(w http.ResponseWriter, r *http.Request) (string, error) {
		id := val(r, "id")
		return lend(w, r, "tirar a chave antiga do servidor", func(win *Window) (string, error) { return x.RemoveOld(win, id) })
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
	post("/apagar-arquivo", func(_ http.ResponseWriter, r *http.Request) (string, error) { return x.DeleteFile(val(r, "chave")) })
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
	f.Then, f.ThenKey = v("depois"), v("chave_depois")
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
	_ = pageTmpl.Execute(w, d)
}

// sshOpen puts the modal in the page, with its key and server.
func (s *Server) sshOpen(d *pageData, re *sshReopen) {
	key := re.Form.Key
	if re.Check != nil {
		key = re.Check.Key
	}
	for i := range d.SSH.Keys {
		k := &d.SSH.Keys[i]
		if k.ID == key {
			re.KeyIn = k
		}
		for j := range k.Servers {
			if k.Servers[j].ID == re.Form.ID && re.Form.ID != "" {
				re.Srv = &k.Servers[j]
				if re.KeyIn == nil {
					re.KeyIn = k
				}
			}
		}
	}
	if re.Modal == "projetos" && re.KeyIn == nil {
		return
	}
	if (re.Modal == "servidor" || re.Modal == "conferir" || re.Modal == "caminho") && re.KeyIn == nil || re.Modal == "instalar" && re.Srv == nil {
		return
	}
	if re.Modal == "instalar" && re.NewKey == "" {
		re.NewKey = re.Srv.Key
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
	re := &sshReopen{Form: f, Name: f.Name, File: strings.TrimSpace(r.PostFormValue("arquivo")), Old: strings.TrimSpace(r.PostFormValue("antiga")), Error: d.Error}
	switch path {
	case "/nova":
		re.Modal = "nova"
	case "/trazer":
		re.Modal = "trazer"
	case "/servidor/conferir", "/servidor/salvar":
		re.Modal = "servidor"
	case "/instalar":
		re.Modal, re.NewKey = "instalar", strings.TrimSpace(r.PostFormValue("nova"))
	default:
		return
	}
	s.sshOpen(d, re)
	if d.SSHOpen != nil {
		d.Error = ""
	}
}

// sshModal opens a modal by the address: ?nova, ?trazer, ?servidor=<chave>,
// ?editar=<servidor>, ?instalar=<servidor>, ?projetos=<chave>.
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
		s.sshOpen(d, &sshReopen{Modal: "nova"})
	case q.Has("trazer"):
		s.sshOpen(d, &sshReopen{Modal: "trazer"})
	case q.Get("servidor") != "":
		re := &sshReopen{Modal: "servidor", Form: SSHForm{Key: q.Get("servidor"), Port: 22}}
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
		for _, k := range d.SSH.Keys {
			for _, v := range k.Servers {
				if v.ID == q.Get("editar") {
					s.sshOpen(d, &sshReopen{Modal: "servidor", Form: SSHForm{ID: v.ID, Key: k.ID, Name: v.Name, Addr: v.Addr, User: v.User, Port: v.Port, Options: v.Options}})
				}
			}
		}
	case q.Get("projetos") != "":
		s.sshOpen(d, &sshReopen{Modal: "projetos", Form: SSHForm{Key: q.Get("projetos")}})
	case q.Get("instalar") != "":
		s.sshOpen(d, &sshReopen{Modal: "instalar", Form: SSHForm{ID: q.Get("instalar")}, NewKey: q.Get("chave")})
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
	for _, k := range v.Keys {
		for _, x := range k.Servers {
			have[fmt.Sprintf("%s@%s:%d", x.User, x.Addr, x.Port)] = true
		}
	}
	var first, rest []SSHSuggestion
	for _, g := range v.Suggest {
		switch {
		case have[fmt.Sprintf("%s@%s:%d", g.User, g.Addr, g.Port)]:
		case re.KeyIn != nil && re.KeyIn.File != "" && g.Key == re.KeyIn.File:
			first = append(first, g)
		default:
			rest = append(rest, g)
		}
	}
	return append(first, rest...)
}

// sshRowView is a server inside the page, for its templates.
type sshRowView struct {
	D   pageData
	Srv SSHServer
}

func sshRow(d pageData, v SSHServer) sshRowView { return sshRowView{D: d, Srv: v} }
