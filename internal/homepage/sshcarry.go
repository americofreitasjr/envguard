package homepage

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
)

// Levar aos servidores (doc 06 §69.2): a key goes to several servers in three
// steps, with one approval. The same path opens in Segredos and in the page of
// a project. What was chosen stays in memory, in one draft, and never a
// password.

// SSHCarryItem is a server of the path. The ID is already the one it has, or
// will have, in the vault.
type SSHCarryItem struct {
	SSHForm
	// Pick is what was marked: "id:<server>" or "config:<name>".
	Pick string
	New  bool // not in the vault yet
	// Entry is the key that enters it today ("cofre:<id>" or
	// "arquivo:<nome>"); Pass, that it asks for a password.
	Entry, EntryName string
	Pass             bool
	Fingerprint      string
	ViaName, From    string
	// Known: nothing to compare. Ask: the identity is only seen from another
	// server, after an approval. Checked: the person compared it.
	Known, Ask, Checked bool
	NameTaken           bool   // the name is of another server
	Out                 string // why it is left out
	For                 string // it goes because this other one goes through it
}

// SSHCarry is what goes from one step to the next.
type SSHCarry struct {
	ID, Key, KeyName string
	Items            []SSHCarryItem
	// Attach are the projects of the keys of today that this one is not in.
	Attach []KeyProject
}

// Going are the servers that are still in.
func (c SSHCarry) Going() []SSHCarryItem {
	return slices.DeleteFunc(slices.Clone(c.Items), func(i SSHCarryItem) bool { return i.Out != "" })
}

// Asks: an identity is still to be read.
func (c SSHCarry) Asks() bool {
	return slices.ContainsFunc(c.Going(), func(i SSHCarryItem) bool { return i.Ask })
}

// Files are the keys whose password is asked, once each.
func (c SSHCarry) Files() []SSHCarryItem {
	var out []SSHCarryItem
	for _, i := range c.Going() {
		if i.Pass && !slices.ContainsFunc(out, func(o SSHCarryItem) bool { return o.Entry == i.Entry }) {
			out = append(out, i)
		}
	}
	return out
}

// SSHDrop is a key to take off a server, by its fingerprint.
type SSHDrop struct{ ID, FP string }

// SSHResult is how it ended in one server.
type SSHResult struct {
	ID, Name, Text string
	OK             bool
	Old            bool // other known keys still enter
}

// SSHFileLeft is a key file no known server needs anymore.
type SSHFileLeft struct{ Name, InVault string }

// SSHOutcome is the end of an operation over several servers.
type SSHOutcome struct {
	Results []SSHResult
	Files   []SSHFileLeft
}

// sshOutcomeView is the outcome on the page.
type sshOutcomeView struct {
	SSHOutcome
	Title string
	Key   string // the key carried; "" for keys taken off
}

func (v sshOutcomeView) Failed() bool {
	return slices.ContainsFunc(v.Results, func(r SSHResult) bool { return !r.OK })
}

// OldIDs are the servers where another key still enters.
func (v sshOutcomeView) OldIDs() []string {
	var out []string
	for _, r := range v.Results {
		if r.OK && r.Old {
			out = append(out, r.ID)
		}
	}
	return out
}

// sshPick is a line of the first step.
type sshPick struct {
	Pick, Name, Where, Note, Entry string
	Projects                       []KeyProject
	Marked, Off                    bool
}

// Find is what the search looks at.
func (p sshPick) Find() string {
	names := []string{p.Name, p.Where, p.Note}
	for _, x := range p.Projects {
		names = append(names, x.Name)
	}
	return strings.Join(names, " ")
}

type sshPicks struct {
	Title string
	Lines []sshPick
}

// fillPicks sets the lists of the first step: the servers of the vault, the
// ones of the project of the page first, and the ones of ~/.ssh/config.
func (d *pageData) fillPicks(re *sshReopen) {
	marked := map[string]string{}
	for _, i := range re.Carry.Items {
		marked[i.Pick] = i.Entry
	}
	var mine, rest, config []sshPick
	set := func(p *sshPick) {
		if e, ok := marked[p.Pick]; ok && !p.Off {
			p.Marked = true
			if e != "" {
				p.Entry = e
			}
		}
	}
	for _, v := range d.SSH.All() {
		p := sshPick{Pick: "id:" + v.ID, Name: v.Name, Where: v.Where(), Entry: v.Entry, Projects: d.serverProjects(v)}
		if v.ViaName != "" {
			p.Note = "por " + v.ViaName
		}
		switch {
		case v.State == SSHBad:
			p.Off, p.Note = true, "alterado fora do EnvGuard"
		case v.Broken != "":
			p.Off, p.Note = true, v.Broken
		case v.State == SSHReady && v.Key == re.Carry.Key:
			p.Off, p.Note = true, "já entra com esta chave"
		}
		set(&p)
		if d.ProjKey != "" && slices.ContainsFunc(p.Projects, func(x KeyProject) bool { return x.ID == d.ProjKey }) {
			mine = append(mine, p)
		} else {
			rest = append(rest, p)
		}
	}
	for _, g := range d.SSH.Suggest {
		if g.InVault != "" {
			continue // it is above
		}
		v := SSHServer{Addr: g.Addr, User: g.User, Port: g.Port}
		p := sshPick{Pick: "config:" + g.Name, Name: g.Name, Where: v.Where(), Entry: g.Entry}
		if g.Git {
			p.Off, p.Note = true, "serviço de git: inclua a chave pública no site dele"
		} else if g.NeedsJump != "" {
			p.Note = "por " + g.NeedsJump + ", que vai junto"
		}
		set(&p)
		config = append(config, p)
	}
	in := "No EnvGuard"
	if len(mine) > 0 {
		re.Picks = append(re.Picks, sshPicks{"Deste projeto", mine})
		in = "Outros do EnvGuard"
	}
	for _, g := range []sshPicks{{in, rest}, {"No seu ~/.ssh/config", config}} {
		if len(g.Lines) > 0 {
			re.Picks = append(re.Picks, g)
		}
	}
}

// Many: the search is worth it.
func (re *sshReopen) Many() bool {
	n := 0
	for _, g := range re.Picks {
		n += len(g.Lines)
	}
	return n > 6
}

// serverProjects are the projects of a server: the ones of its key (§69.1).
func (d *pageData) serverProjects(v SSHServer) []KeyProject {
	for _, k := range d.SSH.Keys {
		if k.ID == v.Key {
			return k.Projects
		}
	}
	return nil
}

// carryAttach are the projects to offer: the key of today of some server is
// in them, and the new one is not.
func (s *Server) carryAttach(c SSHCarry) []KeyProject {
	if s.ProjectKeys == nil {
		return nil
	}
	view := s.sshKeys()
	var out []KeyProject
	for _, p := range s.regView().Projects {
		if containsString(p.Keys, c.Key) {
			continue
		}
		for _, i := range c.Going() {
			if v := view.Server(i.ID); v != nil && v.Key != "" && containsString(p.Keys, v.Key) {
				out = append(out, KeyProject{ID: p.ID, Name: p.Name})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (s *Server) setDraft(c *SSHCarry) {
	s.mu.Lock()
	s.sshDraft = c
	s.mu.Unlock()
}

// draft is a copy of what was chosen for the key, or nil.
func (s *Server) draft(key string) *SSHCarry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sshDraft == nil || key != "" && s.sshDraft.Key != key {
		return nil
	}
	c := *s.sshDraft
	c.Items = slices.Clone(c.Items)
	return &c
}

// carryURL is the first step of the key, with servers marked.
func (s *Server) carryURL(r *http.Request, base, key string, picks []string) string {
	to := withQuery(base+s.tabBack(r, sshPage), "levar", key)
	for _, p := range picks {
		to = withQuery(to, "marcar", p)
	}
	return to
}

var errDraft = errors.New("esta conferência não vale mais, talvez por ter aberto outra; comece de novo em Levar aos servidores")

// carryForm is the draft with what the second step sent: the names, the
// identities compared and the passwords, which stay out of it.
func (s *Server) carryForm(r *http.Request) (SSHCarry, map[string]string, error) {
	c := s.draft("")
	if c == nil || c.ID == "" || c.ID != r.PostFormValue("plano") {
		return SSHCarry{}, nil, errDraft
	}
	for i := range c.Items {
		it := &c.Items[i]
		it.Checked = containsString(r.PostForm["conferi"], it.ID)
		if n := strings.TrimSpace(r.PostFormValue("nome " + it.ID)); n != "" && it.New {
			it.Name = n
		}
	}
	s.setDraft(c)
	pass := map[string]string{}
	for _, f := range c.Files() {
		pass[f.Entry] = r.PostFormValue("senha " + f.Entry)
	}
	return *c, pass, nil
}

// approvedText is the first step of an operation with steps.
func (s *Server) approvedText() string {
	if s.status().PhoneOnly {
		return "Aprovado no celular"
	}
	return "Aprovado"
}

func (s *Server) carryRoutes(host, base string, mux *http.ServeMux,
	post func(string, func(http.ResponseWriter, *http.Request) (string, error)), keep func(*http.Request, string, string, error) (string, error)) {
	x := s.SSH
	next := func(re *sshReopen) {
		s.mu.Lock()
		s.sshNext = re
		s.mu.Unlock()
	}
	post("/levar/conferir", func(w http.ResponseWriter, r *http.Request) (string, error) {
		c := SSHCarry{ID: newID(), Key: r.PostFormValue("chave")}
		for _, p := range r.PostForm["alvo"] {
			c.Items = append(c.Items, SSHCarryItem{Pick: p, Entry: r.PostFormValue("entra " + p)})
		}
		s.setDraft(&c)
		if r.PostFormValue("outro") != "" {
			http.Redirect(w, r, withQuery(withQuery(base+s.tabBack(r, sshPage), "servidor", c.Key), "volta", "1"), http.StatusSeeOther)
			return "", errAnswered
		}
		if len(c.Items) == 0 {
			return "", errors.New("marque pelo menos um servidor")
		}
		plan, err := x.PlanCarry(c)
		if len(plan.Items) > 0 {
			c = plan
			s.setDraft(&c)
		}
		if err != nil {
			return "", err
		}
		c.Attach = s.carryAttach(c)
		s.setDraft(&c)
		s.sshShow(w, r, base, &sshReopen{Modal: "levar-conferir", Carry: &c})
		return "", errAnswered
	})
	post("/levar/ler", func(w http.ResponseWriter, r *http.Request) (string, error) {
		c, pass, err := s.carryForm(r)
		if err != nil {
			return "", err
		}
		return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação abriu numa nova janela.", opKind{what: "ler a identificação de servidores"}, func(win *Window) (string, error) {
			got, msg, err := x.ReadHosts(win, c, pass)
			if err != nil {
				msg = sentenceOf(err.Error())
			} else if !got.Asks() || len(got.Going()) != len(c.Going()) || got.unread() < c.unread() {
				msg = ""
			}
			if len(got.Items) == 0 {
				got = c
			}
			s.setDraft(&got)
			next(&sshReopen{Modal: "levar-conferir", Carry: &got, Error: msg})
			return "", nil
		})
	})
	post("/levar/instalar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		c, pass, err := s.carryForm(r)
		if err != nil {
			return "", err
		}
		going := c.Going()
		steps := []string{s.approvedText()}
		for _, i := range going {
			if !i.Known && !i.Checked || i.Ask {
				return "", errors.New("confira a identificação de " + i.Name + " e marque Conferi")
			}
			steps = append(steps, i.Name)
		}
		if len(going) == 0 {
			return "", errors.New("nenhum dos servidores pode receber a chave agora")
		}
		attach := r.PostForm["anexar"]
		flow := &opFlow{Title: "Levando a chave " + c.KeyName, Hint: "Pode levar um minuto. Esta página mostra o resultado de cada servidor.", Steps: steps, Quiet: true}
		return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação abriu numa nova janela.", opKind{what: "levar a chave " + c.KeyName, flow: flow}, func(win *Window) (string, error) {
			out, msg, err := x.Carry(win, c, pass)
			if err != nil || len(out.Results) == 0 {
				return msg, err // denied, or nothing was tried
			}
			again := c
			again.Items, again.Attach = nil, nil
			good := false
			for _, res := range out.Results {
				if res.OK {
					good = true
					continue
				}
				for _, i := range c.Items {
					if i.ID != res.ID {
						continue
					}
					if v := s.SSH.View(); v.Server(i.ID) != nil {
						i.Pick = "id:" + i.ID // it is in the vault now
					}
					again.Items = append(again.Items, SSHCarryItem{Pick: i.Pick, Entry: i.Entry})
				}
			}
			s.setDraft(&again)
			re := &sshReopen{Modal: "levar-resultado", Outcome: &sshOutcomeView{SSHOutcome: out, Title: "Chave " + c.KeyName + " nos servidores", Key: c.Key}}
			if good && s.ProjectKeys != nil {
				for _, p := range c.Attach {
					if !containsString(attach, p.ID) {
						continue
					}
					if _, err := s.ProjectKeys(p.ID, []string{c.Key}, ""); err != nil && err != ErrLater {
						re.Error = "A chave não foi anexada a " + p.Name + ": " + sentence(err.Error())
					}
				}
			}
			next(re)
			return "", nil
		})
	})
	post("/tirar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		var drops []SSHDrop
		steps, view := []string{s.approvedText()}, x.View()
		for _, t := range r.PostForm["tirar"] {
			id, fp, _ := strings.Cut(t, "|")
			v := view.Server(id)
			if v == nil {
				return "", errors.New("este servidor não está mais na lista")
			}
			if !slices.ContainsFunc(drops, func(d SSHDrop) bool { return d.ID == id }) {
				steps = append(steps, v.Name)
			}
			drops = append(drops, SSHDrop{ID: id, FP: fp})
		}
		if len(drops) == 0 {
			return "", errors.New("marque pelo menos uma chave")
		}
		flow := &opFlow{Title: "Tirando chaves dos servidores", Hint: "Pode levar um minuto. Esta página mostra o resultado de cada servidor.", Steps: steps, Quiet: true}
		return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação abriu numa nova janela.", opKind{what: "tirar chaves de servidores", flow: flow}, func(win *Window) (string, error) {
			out, msg, err := x.RemoveKeys(win, drops)
			if err != nil || len(out.Results) == 0 {
				return msg, err
			}
			next(&sshReopen{Modal: "levar-resultado", Outcome: &sshOutcomeView{SSHOutcome: out, Title: "Chaves tiradas dos servidores"}})
			return "", nil
		})
	})
	post("/servidor/cancelar", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		return x.CancelChange(r.PostFormValue("id"))
	})
	post("/renomear", func(_ http.ResponseWriter, r *http.Request) (string, error) {
		return x.Rename(r.PostFormValue("chave"), strings.TrimSpace(r.PostFormValue("nome")))
	})
	post("/apagar-arquivo", func(w http.ResponseWriter, r *http.Request) (string, error) {
		file, pass, name := r.PostFormValue("arquivo"), r.PostFormValue("senha"), strings.TrimSpace(r.PostFormValue("nome"))
		return s.lend(r.Context(), w, base, s.tabBack(r, sshPage), "A aprovação abriu numa nova janela.", opKind{what: "apagar o arquivo da chave"}, func(win *Window) (string, error) {
			return x.DeleteFile(win, file, pass, name)
		})
	})
	// Outro arquivo…: the content comes in the form, only to memory.
	mux.HandleFunc(base+sshPage+"/trazer-outro", func(w http.ResponseWriter, r *http.Request) {
		mr := s.fileForm(host, maxKeyUpload+64<<10, w, r)
		if mr == nil {
			return
		}
		var data []byte
		defer func() { wipe(data) }()
		file, pass, name := "", "", ""
		var marks []string
		for {
			part, err := mr.NextPart()
			if err != nil {
				break // the end, or a form cut short: the file is missing
			}
			if part.FormName() == "arquivo" && part.FileName() != "" {
				wipe(data)
				file = cleanName(part.FileName())
				data, _ = io.ReadAll(io.LimitReader(part, maxKeyUpload+1))
				continue
			}
			b, _ := io.ReadAll(io.LimitReader(part, 1024))
			switch part.FormName() {
			case "senha":
				pass = string(b)
			case "nome":
				name = strings.TrimSpace(string(b))
			case "marcar":
				marks = append(marks, string(b))
			}
		}
		id, msg, err := "", "", error(nil)
		switch {
		case len(data) == 0:
			err = errors.New("escolha o arquivo da chave")
		case len(data) > maxKeyUpload:
			err = errors.New("este arquivo é grande demais para uma chave SSH")
		default:
			s.snap.forget()
			id, msg, err = x.BringData(file, data, pass, name)
			s.snap.forget()
			msg, err = keep(r, id, msg, err)
		}
		if err != nil {
			s.sshShow(w, r, base, &sshReopen{Modal: "trazer", Name: name, Marks: marks, Error: err.Error()})
			return
		}
		s.redirectTo(w, r, s.carryURL(r, base, id, marks), msg)
	})
}

// maxKeyUpload is far above any SSH key.
const maxKeyUpload = 64 << 10

// unread counts the identities still to be read.
func (c SSHCarry) unread() int {
	n := 0
	for _, i := range c.Going() {
		if i.Ask {
			n++
		}
	}
	return n
}
