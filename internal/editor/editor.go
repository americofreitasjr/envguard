// Package editor serves the visual .env.enc editor in the approval tab, after a
// valid grant. Values live only in memory and in the browser page while it is open.
package editor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/webui"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/release"
)

// ErrCancelled is returned when the user cancels the edit.
var ErrCancelled = errors.New("edição cancelada")

// ErrExpired is returned when the editor stays open longer than the timeout.
var ErrExpired = errors.New("edição expirou sem salvar")

// MaxNewRows limits how many new variables one save can add (matches MAX_NEW in editor.js).
const MaxNewRows = 200

// Changes lists variable names only; never values.
type Changes struct {
	Added, Changed, Removed []string
	// Renamed are the variables whose line only got another name, new to
	// the file. They stay in Added and Removed too (the terminal and the
	// audit list names); the result page shows them once, as renamed, like
	// the editor's footer (achado 18 da QA).
	Renamed []Rename
	// Blank are the variables of a new file saved without a value.
	Blank []string
}

// Rename is a variable that got another name.
type Rename struct{ From, To string }

// AddedOnly is Added without the renamed ones.
func (c Changes) AddedOnly() []string {
	return without(c.Added, func(r Rename) string { return r.To }, c.Renamed)
}

// RemovedOnly is Removed without the renamed ones.
func (c Changes) RemovedOnly() []string {
	return without(c.Removed, func(r Rename) string { return r.From }, c.Renamed)
}

func without(names []string, key func(Rename) string, renamed []Rename) []string {
	skip := map[string]bool{}
	for _, r := range renamed {
		skip[key(r)] = true
	}
	var out []string
	for _, n := range names {
		if !skip[n] {
			out = append(out, n)
		}
	}
	return out
}

func (c Changes) Empty() bool { return len(c.Added)+len(c.Changed)+len(c.Removed) == 0 }

type Session struct {
	FileLabel string
	// Project is the project's name, shown with FileLabel so the person
	// knows which file is open (every project has a .env.enc). Optional.
	Project string
	File    *envfile.File     // parsed approved content
	Values  map[string]string // decrypted values, by name
	Recips  []age.Recipient
	Timeout time.Duration // 0 => 10 minutes
	// Key, when set, is the variable the page opens at (doc 06 §27.4): its
	// row is scrolled into view and its value gets the focus. It is a name
	// chosen by the process (from the home's "▸ nomes"), never a value and
	// never read from the editor page.
	Key string
	// Save receives the new .env.enc content; it must check the file was not changed meanwhile.
	Save func(data []byte, ch Changes) error
	// Back is the home's address when the edit started on the home and its
	// approval came in the home's window (doc 06 §27.3): saving or canceling
	// goes back there. Fixed by the process, never read from the page.
	Back string
	// New is a file that does not exist yet (doc 06 §60): the page says so,
	// needs at least one variable and starts with Names, without values.
	New   bool
	Names []string
	// Export, when set, starts a separate export request for this file (doc 01
	// §10.8). It must return at once: the approval opens in a new window.
	Export func() error
	// Inherited are the variables that come from other projects, read only
	// (doc 06 §54): shown after the file's own, never written by a save. All
	// of them are here, also the ones the file has with the same name: the
	// page shows them again when the file's one is removed. InheritNote says
	// why they could not be opened.
	Inherited   []Inherited
	InheritNote string
	// Deadline, when set, learns when the editor closes by itself: when it
	// opens and at each "Mais 10 minutos" (doc 06 §29.8). The home uses it
	// for its notice of the open operation.
	Deadline func(time.Time)
	// Extend is how long "Mais 10 minutos" gives from now; 0 => 10 minutes
	// (tests use less).
	Extend time.Duration

	csrf     string
	deadline time.Time // when the editor closes by itself (Timeout)
	extended int       // how many times "Mais 10 minutos" was used
	once     sync.Once
	done     chan error
}

// Inherited is one variable of another project.
type Inherited struct {
	Key, Value string
	From       string // "comuns · dev"
	// Open asks to edit it where it is: a separate request, approved in
	// another window. It must return at once.
	Open func() error
}

//go:embed editor.html
var pageHTML string

//go:embed editor.js
var pageJS string

var pageTmpl = template.Must(template.New("editor").Funcs(template.FuncMap{"egScript": webui.Script, "egStyle": webui.Style}).Parse(pageHTML))

// scriptCSP allows only the embedded editor script, by hash (no inline
// handlers, no external code), and connections only to the editor's own port
// (connect-src 'self', doc 06 §29.8, doc 04 §5): the "mais-tempo" behavior of
// the webui package asks for more time there without reloading the page.
var scriptCSP = func() string {
	sum := sha256.Sum256([]byte(pageJS))
	return "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'sha256-" +
		base64.StdEncoding.EncodeToString(sum[:]) + "' " + webui.Source() + "; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}()

// MaxExtensions is how many times "Mais 10 minutos" may be used (doc 06
// §29.8): about 34 minutes in all, with the first 10 and the warning.
const MaxExtensions = 3

// finalText is the warning once no more time can be asked.
const finalText = "Este é o prazo final; salve antes."

// ScriptCSP returns the Content-Security-Policy of the editor page (for tests).
func ScriptCSP() string { return scriptCSP }

type row struct {
	Index  int
	Key    string
	Value  string
	Target bool // the variable the editor opens at (Session.Key)
}

type pageData struct {
	FileLabel string
	Project   string
	Back      string
	Count     int
	// Left is how many seconds the editor stays open (the page warns before
	// it closes and, after that, says nothing was saved).
	Left int
	// More is how many times "Mais 10 minutos" can still be used.
	More      int
	Rows      []row
	Csrf      string
	Base      string
	Error     string
	Info      string
	CanExport bool
	// Inherited is indexed by its place in Session.Inherited, never by what
	// the page sends.
	Inherited   []Inherited
	InheritNote string
	Script      template.JS
	// New and Names: see Session.
	New   bool
	Names []string
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Session) finish(err error) {
	s.once.Do(func() { s.done <- err })
}

// Continue implements release.Continuation.
func (s *Session) Continue(ctx context.Context, _ *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
	csrf, err := randomHex(32)
	if err != nil {
		return "", nil, err
	}
	s.csrf = csrf
	s.done = make(chan error, 1)
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	s.deadline = time.Now().Add(timeout)
	if s.Deadline != nil {
		s.Deadline(s.deadline)
	}
	var mu sync.Mutex
	closed, expired := false, false
	timer := time.AfterFunc(timeout, func() {
		// Closed first, so a save that arrives while the server is still up
		// is not written after the edit was reported as expired.
		mu.Lock()
		if !closed {
			closed, expired = true, true
		}
		mu.Unlock()
		s.finish(ErrExpired)
	})
	go func() {
		<-ctx.Done()
		s.finish(ctx.Err())
	}()

	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if expired && r.Header.Get("X-EnvGuard") == "fetch" {
				// "Mais 10 minutos" after the end: refused, not a page.
				http.Error(w, "edição encerrada", http.StatusGone)
				return
			}
			if expired {
				p := expiredPage
				if s.New {
					p.Title, p.Message = "O tempo acabou e nada foi criado", "Crie o arquivo de novo no EnvGuard."
				}
				p.back(s.Back)
				writeResult(w, p)
				return
			}
			if closed {
				http.Error(w, "edição encerrada", http.StatusGone)
				return
			}
			h(w, r)
		}
	}
	closeWith := func(w http.ResponseWriter, p resultPage, err error) {
		closed = true
		timer.Stop()
		p.back(s.Back)
		writeResult(w, p)
		s.finish(err)
	}

	mount("", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.render(w, base, "", http.StatusOK)
	}))
	// Mais 10 minutos (doc 06 §29.8): the same approved session stays open
	// longer, at the person's request on the page itself; no new approval,
	// no token. At most MaxExtensions times; refused once closed (guard).
	mount("/prazo", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		if r.Header.Get("X-EnvGuard") != "fetch" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if s.extended >= MaxExtensions {
			writeJSON(w, http.StatusConflict, map[string]any{"mensagem": finalText})
			return
		}
		if !timer.Stop() {
			// The time ran out just now; the editor is closing.
			http.Error(w, "edição encerrada", http.StatusGone)
			return
		}
		extend := s.Extend
		if extend <= 0 {
			extend = 10 * time.Minute
		}
		s.extended++
		s.deadline = time.Now().Add(extend)
		timer.Reset(extend)
		if s.Deadline != nil {
			s.Deadline(s.deadline)
		}
		writeJSON(w, http.StatusOK, map[string]any{"segundos": int(extend / time.Second), "restantes": MaxExtensions - s.extended})
	}))
	mount("/exportar", guard(func(w http.ResponseWriter, r *http.Request) {
		if s.Export == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !s.checkPost(w, r) {
			return
		}
		if err := s.Export(); err != nil {
			s.render(w, base, err.Error(), http.StatusConflict)
			return
		}
		s.renderInfo(w, base, "A aprovação para baixar a cópia abriu numa nova janela. Aprovar a edição não aprova a cópia: ela pede autenticação de novo.")
	}))
	// Editar em… (doc 06 §54): opens the origin's own request in another
	// window. The answer is JSON: the page keeps what was typed here.
	mount("/origem", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		n, err := strconv.Atoi(r.PostFormValue("n"))
		if err != nil || n < 0 || n >= len(s.Inherited) || s.Inherited[n].Open == nil || r.Header.Get("X-EnvGuard") != "fetch" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := s.Inherited[n].Open(); err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{"erro": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"mensagem": "A aprovação para editar " + s.Inherited[n].From + " abriu numa nova janela. Aqui, o valor novo aparece quando você abrir o editor de novo."})
	}))
	mount("/save", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		data, ch, err := s.apply(r)
		if err != nil {
			s.render(w, base, err.Error(), http.StatusBadRequest)
			return
		}
		if ch.Empty() && s.New {
			s.render(w, base, "escreva pelo menos uma variável", http.StatusBadRequest)
			return
		}
		if ch.Empty() {
			closeWith(w, resultPage{Kind: "info", Title: "Nada alterado", Message: "Nenhuma alteração. Pode fechar esta janela."}, nil)
			return
		}
		if err := s.Save(data, ch); err != nil {
			closeWith(w, resultPage{Kind: "error", Title: "Não foi salvo", Message: "Não foi salvo: " + err.Error()}, err)
			return
		}
		if s.New {
			closeWith(w, resultPage{Kind: "ok", Title: "Arquivo criado", Changes: ch}, nil)
			return
		}
		closeWith(w, resultPage{Kind: "ok", Title: "Alterações salvas no " + s.FileLabel,
			Message: "Pode fechar esta janela. O terminal mostra o mesmo resumo, só com nomes.", Changes: ch}, nil)
	}))
	mount("/cancel", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		if s.New {
			closeWith(w, resultPage{Kind: "info", Title: "Nada foi criado"}, ErrCancelled)
			return
		}
		closeWith(w, resultPage{Kind: "info", Title: "Edição cancelada", Message: "Nada foi alterado. Pode fechar esta janela."}, ErrCancelled)
	}))
	return base, s.done, nil
}

func (s *Session) checkPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return false
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	got := r.PostFormValue("csrf")
	if len(got) != len(s.csrf) || subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return false
	}
	return true
}

func (s *Session) renderInfo(w http.ResponseWriter, base, info string) {
	s.renderData(w, base, "", info, http.StatusOK)
}

func (s *Session) render(w http.ResponseWriter, base, errMsg string, status int) {
	s.renderData(w, base, errMsg, "", status)
}

func (s *Session) renderData(w http.ResponseWriter, base, errMsg, info string, status int) {
	data := pageData{FileLabel: s.FileLabel, Project: s.Project, Back: s.Back, Count: len(s.File.Vars()), Csrf: s.csrf, Base: base, Error: errMsg, Info: info, CanExport: s.Export != nil, Script: template.JS(pageJS), New: s.New, Names: s.Names}
	if !s.deadline.IsZero() {
		data.Left = max(int(time.Until(s.deadline).Seconds()), 0)
	}
	data.More = MaxExtensions - s.extended
	data.Inherited, data.InheritNote = s.Inherited, s.InheritNote
	own := map[string]bool{}
	for _, l := range s.File.Vars() {
		own[l.Key] = true
	}
	for _, h := range s.Inherited {
		if !own[h.Key] {
			data.Count++
		}
	}
	for i, l := range s.File.Vars() {
		data.Rows = append(data.Rows, row{Index: i, Key: l.Key, Value: s.Values[l.Key], Target: s.Key != "" && l.Key == s.Key && errMsg == "" && info == ""})
	}
	w.Header().Set("Content-Security-Policy", scriptCSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = pageTmpl.Execute(w, data)
}

// apply builds the new file from the form. Each variable keeps its line (and
// its ciphertext, when the value did not change, even if renamed); new ones
// go at the end. The changes are the difference between the names and
// values before and after (doc 06 §27.4): a renamed variable is a new one
// plus a removed one, and a name that comes back with another value is
// changed, never added and removed at once.
func (s *Session) apply(r *http.Request) ([]byte, Changes, error) {
	var ch Changes
	vars := s.File.Vars()
	type edit struct {
		del      bool
		key, val string
	}
	edits := make([]edit, len(vars))
	for i, l := range vars {
		idx := strconv.Itoa(i)
		if r.PostFormValue("o"+idx) != l.Key {
			return nil, ch, errors.New("formulário inconsistente; recarregue a página")
		}
		if r.PostFormValue("d"+idx) != "" {
			edits[i].del = true
			continue
		}
		key := strings.TrimSpace(r.PostFormValue("k" + idx))
		if key == "" {
			return nil, ch, fmt.Errorf("o nome da variável %s não pode ficar vazio (marque remover)", l.Key)
		}
		edits[i] = edit{key: key, val: r.PostFormValue("v" + idx)}
	}
	f := &envfile.File{Recipients: s.File.Recipients}
	final := map[string]string{}
	add := func(key string) error {
		if _, dup := final[key]; dup {
			return fmt.Errorf("a variável %s aparece mais de uma vez", key)
		}
		if !envfile.ValidKey(key) {
			return fmt.Errorf("nome de variável inválido: %q", key)
		}
		return nil
	}
	var renames []Rename
	i := 0
	for _, l := range s.File.Lines {
		if !l.IsVar {
			f.Lines = append(f.Lines, l)
			continue
		}
		e, old := edits[i], s.Values[l.Key]
		i++
		if e.del {
			continue
		}
		if err := add(e.key); err != nil {
			return nil, ch, err
		}
		if e.key != l.Key {
			renames = append(renames, Rename{From: l.Key, To: e.key})
		}
		l.Key = e.key
		if e.val != old {
			enc, err := envfile.EncryptValue(e.val, s.Recips)
			if err != nil {
				return nil, ch, fmt.Errorf("%s: %w", e.key, err)
			}
			l.Value, l.Encrypted = enc, true
		}
		f.Lines = append(f.Lines, l)
		final[e.key] = e.val
	}
	for j := 0; j < MaxNewRows; j++ {
		idx := strconv.Itoa(j)
		key := strings.TrimSpace(r.PostFormValue("nk" + idx))
		val := r.PostFormValue("nv" + idx)
		if key == "" {
			if val != "" {
				return nil, ch, errors.New("uma variável nova está sem nome")
			}
			continue
		}
		if _, dup := final[key]; dup {
			return nil, ch, fmt.Errorf("a variável %s já existe", key)
		}
		if err := add(key); err != nil {
			return nil, ch, err
		}
		enc, err := envfile.EncryptValue(val, s.Recips)
		if err != nil {
			return nil, ch, fmt.Errorf("%s: %w", key, err)
		}
		f.Lines = append(f.Lines, envfile.Line{IsVar: true, Key: key, Value: enc, Encrypted: true})
		final[key] = val
	}
	orig := map[string]bool{}
	for _, l := range vars {
		orig[l.Key] = true
		v, ok := final[l.Key]
		switch {
		case !ok:
			ch.Removed = append(ch.Removed, l.Key)
		case v != s.Values[l.Key]:
			ch.Changed = append(ch.Changed, l.Key)
		}
	}
	for k := range final {
		if !orig[k] {
			ch.Added = append(ch.Added, k)
		}
	}
	if s.New {
		for k, v := range final {
			if v == "" {
				ch.Blank = append(ch.Blank, k)
			}
		}
		sort.Strings(ch.Blank)
	}
	sort.Strings(ch.Added)
	sort.Strings(ch.Changed)
	sort.Strings(ch.Removed)
	removed := map[string]bool{}
	for _, k := range ch.Removed {
		removed[k] = true
	}
	for _, r := range renames {
		if removed[r.From] && !orig[r.To] {
			ch.Renamed = append(ch.Renamed, r)
		}
	}
	return f.MarshalEnc(), ch, nil
}

type resultPage struct {
	Kind    string // ok, info, error
	Title   string
	Message string
	Changes Changes
	// Back: the page goes back to the home by itself (meta refresh, which is
	// not a form submission, so the form-action of the CSP does not apply)
	// and has the link for the same (doc 06 §27.3).
	Back string
}

// back points the result page to the home, with the messages of a window
// that is the home's own and does not close.
func (p *resultPage) back(home string) {
	if home == "" {
		return
	}
	p.Back = home
	switch {
	case p.Kind == "ok":
		p.Message = "O EnvGuard mostra o mesmo resumo, só com nomes."
	case p.Kind == "info" && p.Title == "Nada alterado":
		p.Message = "Nenhuma alteração."
	case p.Kind == "info":
		p.Message = "Nada foi alterado."
	case p.Title == expiredPage.Title:
		p.Message = "Nada foi salvo. Abra o editor de novo pelo EnvGuard."
	}
}

var resultTmpl = template.Must(template.New("result").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">{{if .Back}}<meta http-equiv="refresh" content="1;url={{.Back}}">{{end}}<title>EnvGuard · {{.Title}}</title>` + appwindow.HeadTags + `
<style>
body{margin:0;font:14px/1.5 system-ui,-apple-system,"Segoe UI",Inter,sans-serif;color:#101828;background:#F2F4F7}
.card{max-width:520px;margin:72px auto;background:#fff;border:1px solid #EAECF0;border-radius:16px;box-shadow:0 8px 24px -4px rgba(16,24,40,.08)}
.top{padding:32px 32px 24px;text-align:center}
.ic{width:52px;height:52px;border-radius:999px;margin:0 auto 14px;display:grid;place-items:center;font-size:24px;font-weight:700}
.ok .ic{background:#DCFAE6;color:#067647}.info .ic{background:#ECFDF5;color:#0F766E}.error .ic{background:#FEE4E2;color:#D92D20}
h1{font-size:18px;font-weight:600;margin:0 0 6px}p{margin:0;color:#667085}
.sum{border-top:1px solid #EAECF0;padding:18px 32px 28px;display:grid;grid-template-columns:8px 80px 1fr;gap:10px 12px;align-items:center}
.dot{width:8px;height:8px;border-radius:999px}.k{color:#667085;font-size:13px}.v{font:500 13px ui-monospace,"JetBrains Mono",Consolas,monospace}
.back{margin-top:14px}.back a{color:#0F766E}
</style></head><body><div class="card {{.Kind}}"><div class="top"><div class="ic">{{if eq .Kind "ok"}}✓{{else if eq .Kind "error"}}!{{else}}i{{end}}</div>
<h1>{{.Title}}</h1><p>{{.Message}}</p>{{if .Back}}<p class="back">Voltando ao EnvGuard… <a href="{{.Back}}">Voltar ao EnvGuard</a></p>{{end}}</div>
{{if not .Changes.Empty}}<div class="sum">
{{range .Changes.Changed}}<span class="dot" style="background:#B54708"></span><span class="k">Alterada</span><span class="v">{{.}}</span>{{end}}
{{range .Changes.Renamed}}<span class="dot" style="background:#B54708"></span><span class="k">Renomeada</span><span class="v">{{.From}} → {{.To}}</span>{{end}}
{{range .Changes.AddedOnly}}<span class="dot" style="background:#067647"></span><span class="k">Nova</span><span class="v">{{.}}</span>{{end}}
{{range .Changes.RemovedOnly}}<span class="dot" style="background:#D92D20"></span><span class="k">Removida</span><span class="v">{{.}}</span>{{end}}
</div>{{end}}</div></body></html>`))

// expiredPage answers a save (or anything else) that arrives after the editor
// closed by time, while the server is still up.
var expiredPage = resultPage{Kind: "error", Title: "A edição fechou por tempo",
	Message: "Nada foi salvo. Pode fechar esta janela e abrir o editor de novo."}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeResult(w http.ResponseWriter, p resultPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = resultTmpl.Execute(w, p)
}
