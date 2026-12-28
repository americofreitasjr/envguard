package rotate

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/webui"
)

// ErrPaused ends the page with the plan kept, for later.
var ErrPaused = errors.New("roteiro guardado")

// Session is the open page. Everything it decides is saved before the answer.
type Session struct {
	Plan *Plan
	// Where names a file for the person: project and environment.
	Where func(file string) (project, env string)
	// Heirs are the environments that inherit from a file.
	Heirs func(file string) []string
	// Notes are the files left out, and why.
	Notes []string
	// Save keeps the plan. It is called before a new value is shown.
	Save func(*Plan) error
	// Apply writes the value to in every file of the item, all or none.
	Apply func(it *Item, to string) error
	// Finish removes the plan: left are the variables not marked.
	Finish func(c Counts, left []string) error
	// Back is the home's address (doc 06 §27.3), fixed by the process.
	Back string
	// Deadline learns when the page closes by itself.
	Deadline func(time.Time)
	Idle     time.Duration // without use; 0 => 30 minutes
	Max      time.Duration // in all; 0 => 4 hours

	csrf    string
	flash   string
	bad     bool
	pending bool // list only what is not marked
	until   time.Time
	once    sync.Once
	done    chan error
}

//go:embed rotate.html
var pageHTML string

var pageTmpl = template.Must(template.New("rotate").Funcs(webui.Funcs()).Funcs(template.FuncMap{
	"form": func(d pageData, l line) formView { return formView{D: d, L: l} },
}).Parse(pageHTML))

// formView is what the hidden fields of a line need.
type formView struct {
	D pageData
	L line
}

// CSP of the page: only the script of the webui package, by its hash.
var CSP = webui.CSP()

type line struct {
	N                int
	Item             *Item
	OldTail, NewTail string
	Where            string
	Heirs            int
	Open, Change     bool
	Address, Many    bool
	Marked           bool // the box can be clicked
}

type pageData struct {
	Base, Csrf, Back string
	Page             string // "lista", "conferir", "encerrar", "fim"
	Counts           Counts
	Percent, Left    int
	Pending          bool
	Lines            []line
	Notes            []string
	Error, Notice    string
	Until            string
	Title, Message   string
	OK               bool
}

func (s *Session) finish(err error) { s.once.Do(func() { s.done <- err }) }

// Continue implements release.Continuation.
func (s *Session) Continue(ctx context.Context, _ *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	s.csrf, s.done = hex.EncodeToString(b), make(chan error, 1)
	idle, limit := s.Idle, s.Max
	if idle <= 0 {
		idle = 30 * time.Minute
	}
	if limit <= 0 {
		limit = 4 * time.Hour
	}
	end := time.Now().Add(limit)
	var mu sync.Mutex
	closed := false
	timer := time.AfterFunc(idle, func() {
		mu.Lock()
		closed = true
		mu.Unlock()
		s.finish(ErrPaused)
	})
	renew := func() {
		d := min(idle, time.Until(end))
		if d <= 0 || !timer.Stop() {
			return // closing now
		}
		timer.Reset(d)
		s.until = time.Now().Add(d)
		if s.Deadline != nil {
			s.Deadline(s.until)
		}
	}
	renew()
	go func() {
		<-ctx.Done()
		mu.Lock()
		closed = true
		mu.Unlock()
		s.finish(ctx.Err())
	}()
	closeWith := func(w http.ResponseWriter, title, msg string, ok bool, err error) {
		closed = true
		timer.Stop()
		s.write(w, http.StatusOK, pageData{Page: "fim", Title: title, Message: msg, OK: ok, Back: s.Back})
		s.finish(err)
	}
	get := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			s.write(w, http.StatusGone, pageData{Page: "fim", Title: "O roteiro fechou", Message: "Nada se perdeu: o que você decidiu está guardado.", Back: s.Back})
			return
		}
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		renew()
		s.render(w, r, base)
	}
	// post runs fn on item n of the form (nil without it) and goes back to the
	// list, at the line. fn answers by itself when it returns errAnswered.
	post := func(path string, withItem bool, fn func(w http.ResponseWriter, r *http.Request, it *Item) error) {
		mount(path, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if closed {
				s.write(w, http.StatusGone, pageData{Page: "fim", Title: "O roteiro fechou", Message: "Nada mudou agora: o que você já tinha decidido está guardado.", Back: s.Back})
				return
			}
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			if err := r.ParseForm(); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			got := r.PostFormValue("csrf")
			if len(got) != len(s.csrf) || subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			renew()
			var it *Item
			to := base
			if withItem {
				n, err := strconv.Atoi(r.PostFormValue("n"))
				if err != nil || n < 0 || n >= len(s.Plan.Items) || s.Plan.Items[n].Key != r.PostFormValue("chave") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				it = s.Plan.Items[n]
				to += fmt.Sprintf("?ver=%d#l-%d", n, n)
				if r.PostFormValue("de") == "conferir" {
					to = base + "?pagina=conferir"
				}
			}
			err := fn(w, r, it)
			if err == errAnswered {
				return
			}
			if err != nil {
				s.flash, s.bad = sentence(err.Error()), true
			}
			if c := s.Plan.Counts(); path == "/marcar" && err == nil {
				to = strings.Replace(to, fmt.Sprintf("?ver=%s", r.PostFormValue("n")), "", 1)
				if c.Done == c.Total {
					to = base + "?pagina=conferir"
				}
			}
			http.Redirect(w, r, to, http.StatusSeeOther)
		})
	}
	// change edits a copy and keeps it only when it was saved.
	change := func(it *Item, fn func(*Item) error) error {
		before := *it
		err := fn(it)
		if err == nil {
			err = s.Save(s.Plan)
		}
		if err != nil {
			*it = before
		}
		return err
	}

	mount("", get)
	post("/escolher", true, func(_ http.ResponseWriter, r *http.Request, it *Item) error {
		return change(it, func(it *Item) error { return it.choose(r.PostFormValue("acao")) })
	})
	post("/guardar", true, func(_ http.ResponseWriter, r *http.Request, it *Item) error {
		return change(it, func(it *Item) error {
			if it.Done || it.Choice != Colar {
				return errDone
			}
			v := strings.ReplaceAll(r.PostFormValue("valor"), "\r\n", "\n")
			if !strings.Contains(it.Old, "\n") {
				v = strings.TrimSpace(v)
			}
			switch {
			case strings.TrimSpace(v) == "":
				return errEmpty
			case v == it.Old:
				return errSame
			}
			it.New = v
			return nil
		})
	})
	post("/marcar", true, func(_ http.ResponseWriter, _ *http.Request, it *Item) error {
		if err := it.ready(); err != nil {
			return err
		}
		if it.Choice != Manter {
			if err := s.Apply(it, it.New); err != nil {
				return err
			}
		}
		it.Done, it.At = true, stamp()
		if err := s.Save(s.Plan); err != nil && it.Choice == Manter {
			it.Done = false
			return err
		}
		// Of a change, the files are the truth: Update sees the new value
		// there even when the plan was not saved.
		return nil
	})
	post("/voltar", true, func(_ http.ResponseWriter, _ *http.Request, it *Item) error {
		if !it.Done {
			return errChoose
		}
		if it.Choice != Manter {
			if err := s.Apply(it, it.Old); err != nil {
				return err
			}
			s.flash = it.Key + " voltou à antiga. A nova continua guardada nesta linha."
		}
		it.Done = false
		return s.Save(s.Plan)
	})
	post("/concluir", false, func(w http.ResponseWriter, r *http.Request, _ *Item) error {
		c := s.Plan.Counts()
		if c.Done != c.Total {
			return errMissing
		}
		if r.PostFormValue("geral") != "1" {
			s.flash, s.bad = "Marque Conferi todas as chaves para concluir.", true
			http.Redirect(w, r, base+"?pagina=conferir", http.StatusSeeOther)
			return errAnswered
		}
		if err := s.Finish(c, nil); err != nil {
			return err
		}
		closeWith(w, "Roteiro concluído", Summary(c), true, nil)
		return errAnswered
	})
	post("/encerrar", false, func(w http.ResponseWriter, _ *http.Request, _ *Item) error {
		c := s.Plan.Counts()
		if err := s.Finish(c, s.left()); err != nil {
			return err
		}
		closeWith(w, "Roteiro encerrado", Summary(c)+" "+plural(c.Total-c.Done, "1 ficou sem conferir.", "%d ficaram sem conferir."), false, nil)
		return errAnswered
	})
	post("/depois", false, func(w http.ResponseWriter, _ *http.Request, _ *Item) error {
		closeWith(w, "Roteiro guardado", "Continue quando quiser, neste computador.", true, ErrPaused)
		return errAnswered
	})
	return base, s.done, nil
}

var errAnswered = errors.New("respondido")

func (s *Session) left() []string {
	var out []string
	for _, it := range s.Plan.Items {
		if !it.Done {
			out = append(out, it.Key)
		}
	}
	return out
}

// Summary says the numbers: "7 chaves trocadas e 2 mantidas."
func Summary(c Counts) string {
	return plural(c.Changed, "1 chave trocada", "%d chaves trocadas") + " e " + plural(c.Kept, "1 mantida.", "%d mantidas.")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

func (s *Session) line(n int, it *Item) line {
	l := line{N: n, Item: it, OldTail: Tail(it.Old), Many: strings.Contains(it.Old, "\n"), Marked: it.ready() == nil}
	if it.New != "" {
		l.NewTail = Tail(it.New)
	}
	_, _, _, l.Address = password(it.Old)
	// loja-api, dev e prd · painel-web, prd
	var order []string
	envs := map[string][]string{}
	for _, f := range it.Files {
		p, e := s.Where(f)
		if _, ok := envs[p]; !ok {
			order = append(order, p)
		}
		envs[p] = append(envs[p], e)
		if s.Heirs != nil {
			l.Heirs += len(s.Heirs(f))
		}
	}
	for i, p := range order {
		if i > 0 {
			l.Where += " · "
		}
		l.Where += p + ", " + joinAnd(envs[p])
	}
	return l
}

func (s *Session) render(w http.ResponseWriter, r *http.Request, base string) {
	q := r.URL.Query()
	d := pageData{Base: base, Csrf: s.csrf, Page: "lista", Counts: s.Plan.Counts(), Notes: s.Notes, Until: s.until.Format("15:04")}
	d.Left = d.Counts.Total - d.Counts.Done
	if d.Counts.Total > 0 {
		d.Percent = d.Counts.Done * 100 / d.Counts.Total
	}
	if s.bad {
		d.Error = s.flash
	} else {
		d.Notice = s.flash
	}
	s.flash, s.bad = "", false
	num := func(k string) int {
		if n, err := strconv.Atoi(q.Get(k)); err == nil {
			return n
		}
		return -1
	}
	switch q.Get("mostrar") {
	case "falta":
		s.pending = true
	case "todas":
		s.pending = false
	}
	d.Pending = s.pending
	ver, mudar := num("ver"), num("mudar")
	var changed []line
	switch q.Get("pagina") {
	case "conferir":
		if d.Left == 0 {
			d.Page = "conferir"
		}
	case "encerrar":
		d.Page = "encerrar"
	}
	for i, it := range s.Plan.Items {
		l := s.line(i, it)
		l.Open, l.Change = i == ver, i == mudar && !it.Done
		switch {
		case d.Page == "conferir" && it.Choice != Manter:
			changed = append(changed, l) // the kept ones come first
			continue
		case d.Page == "encerrar" && it.Done, d.Page == "lista" && s.pending && it.Done && !l.Open:
			continue
		}
		d.Lines = append(d.Lines, l)
	}
	d.Lines = append(d.Lines, changed...)
	s.write(w, http.StatusOK, d)
}

func (s *Session) write(w http.ResponseWriter, status int, d pageData) {
	w.Header().Set("Content-Security-Policy", CSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = pageTmpl.Execute(w, d)
}

func joinAnd(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " e " + s[len(s)-1]
}

func sentence(m string) string {
	r := []rune(strings.TrimSuffix(m, "."))
	if len(r) == 0 {
		return ""
	}
	return strings.ToUpper(string(r[0])) + string(r[1:]) + "."
}
