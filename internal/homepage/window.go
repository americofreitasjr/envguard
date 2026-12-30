package homepage

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/webui"
)

// Aprovação na mesma janela (doc 06 §27.3). Editar, Exportar and the Cofre
// actions that ask for approval run in this process, as before; instead of a
// new window, the approval page goes to the home's own window:
//
//   - the action gets a Window and, when its approval page would open, hands
//     the address to it (Window.Open) instead of opening a window;
//   - the home answers the click with a page that goes there by itself (meta
//     refresh and a link: a 303 from a POST to another port would be blocked
//     by the form-action 'self' of the CSP in Chromium browsers);
//   - the approval page is still served by the process that asked, with the
//     same nonce and the same click per operation (G1, G2); the home never
//     approves anything, it only lends the window;
//   - the way back (Window.Back) is fixed here, from the home's own address,
//     never read from a page or a request. After the decision the page goes
//     to /volta, which waits for the action and shows its result.
//
// Requests from the terminal (run, edit) have no Window: their page opens in
// its own window, which closes itself (§19).

// approvalWait is how long the click on the home waits for the approval page
// (the vault is brought up to date and the login provider found before it).
// Past it, the page opens in a new window, as before.
var approvalWait = 30 * time.Second

// backWait is how long /volta waits for the action to end after the decision.
var backWait = 10 * time.Second

// updateWait is approvalWait for Atualizar (doc 06 §29.2 and §50): the
// download, its signature and the start of the new version.
var updateWait = 90 * time.Second

// Window is the home's window lent to one action that asks for approval.
type Window struct {
	back   string // the home's /volta, fixed by the home
	mu     sync.Mutex
	lent   bool        // the home still takes approval pages
	urls   chan string // handed pages, for whoever waits on the home side
	handed map[string]bool
	last   string // the last page handed: "Voltar à operação aberta"
	// until is when the page after the approval (the editor) closes by
	// itself, as that page told it (doc 06 §29.8); zero: an estimate.
	until  time.Time
	ctx    context.Context
	cancel context.CancelFunc
	step   int // the step of opKind.flow being done; 0: not approved yet
	marks  map[int]stepView
}

func newWindow(back string) *Window {
	ctx, cancel := context.WithCancel(context.Background())
	return &Window{back: back, lent: true, urls: make(chan string, 4), handed: map[string]bool{}, ctx: ctx, cancel: cancel}
}

// Context ends when the person cancels the operation on the home ("Cancelar
// essa operação"): the action stops waiting for the approval and closes its
// pages (the approval, the editor, the export), without releasing anything.
// Nil-safe: a request from the terminal has no Window and is never cancelled
// by the home.
func (w *Window) Context() context.Context {
	if w == nil || w.ctx == nil {
		return context.Background()
	}
	return w.ctx
}

// SetDeadline tells the home when the page that follows the approval (the
// editor) closes by itself, at its opening and at each "Mais 10 minutos"
// (doc 06 §29.8): the notice of the open operation shows it instead of an
// estimate. Nil-safe.
func (w *Window) SetDeadline(t time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.until = t
	w.mu.Unlock()
}

func (w *Window) deadline() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.until
}

// Step tells the home which step of the operation is being done, after the
// approval (doc 06 §47): an index of opFlow.Steps, from 1. Nil-safe.
func (w *Window) Step(n int) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.step = n
	w.mu.Unlock()
}

// Mark says how the step n ended, or is going, when it is not the only one:
// text is added to its line (doc 06 §69.2). Nil-safe.
func (w *Window) Mark(n int, state, text string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.marks == nil {
		w.marks = map[int]stepView{}
	}
	w.marks[n] = stepView{Text: text, State: state}
	w.mu.Unlock()
}

// marked puts what Mark told in the steps.
func (w *Window) marked(steps []stepView) []stepView {
	w.mu.Lock()
	defer w.mu.Unlock()
	for n, m := range w.marks {
		if n >= 0 && n < len(steps) {
			steps[n].State = m.State
			if m.Text != "" {
				steps[n].Text += ": " + m.Text
			}
		}
	}
	return steps
}

// StepNow is the step told last; 0: not approved yet.
func (w *Window) StepNow() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.step
}

// last is the last page handed to the home's window, if any.
func (w *Window) lastPage() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// end cancels the action's context and ends the loan.
func (w *Window) end() {
	w.mu.Lock()
	w.lent = false
	w.mu.Unlock()
	if w.cancel != nil {
		w.cancel()
	}
}

// Open hands the approval page at url to the home's window. False (nil
// Window, the home no longer waiting, the action over, or an address that is
// not a local page): the caller opens a window of its own, as before.
func (w *Window) Open(url string) bool {
	if w == nil || !release.LocalPage(url) {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.lent {
		return false
	}
	select {
	case w.urls <- url:
	default:
		return false
	}
	w.handed[url] = true
	w.last = url
	return true
}

// Back is the home's address for the page at url: set only when that page
// went to the home's window. Otherwise "" and the page closes itself.
func (w *Window) Back(url string) string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.handed[url] {
		return ""
	}
	return w.back
}

// Handed is the home's address when a page of this action went to the home's
// window: the editor and the export page that follow the approval go back
// there. "" otherwise.
func (w *Window) Handed() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.handed) == 0 {
		return ""
	}
	return w.back
}

// take returns a handed page not yet sent to the window, without waiting.
func (w *Window) take() (string, bool) {
	select {
	case u := <-w.urls:
		return u, true
	default:
		return "", false
	}
}

// stop ends the loan: later pages open in a new window. A page handed just
// before is still returned, so that it is never lost.
func (w *Window) stop() (string, bool) {
	w.mu.Lock()
	w.lent = false
	w.mu.Unlock()
	return w.take()
}

// reclaim takes back a page handed to the home's window that never reached
// it (the click was abandoned): the loan ends and the page is no longer
// "in the home's window", so it closes itself and has no way back.
func (w *Window) reclaim(url string) {
	w.mu.Lock()
	w.lent = false
	delete(w.handed, url)
	w.mu.Unlock()
}

// handed is the action that holds the home's window.
type handedAction struct {
	win  *Window
	page string        // where its result shows: "/projetos" or "/cofre"
	done chan struct{} // closed when the action ends
	msg  string
	err  error
	// cont: after the approval the action keeps a page of its own open (the
	// editor, the export page), at /e/ of the approval's address.
	cont bool
	// cancelled: "Cancelar essa operação" was used; its end shows nothing.
	cancelled bool
	// approvedAt is when the home first saw the approval decided.
	approvedAt time.Time
	kind       string  // opKind.kind
	flow       *opFlow // opKind.flow
	free       bool    // opKind.free
}

// actionResult is the result of an action that ended away from the click:
// shown once on the next page of the home.
type actionResult struct {
	msg  string
	err  error
	what string // the operation, named in "A última operação (…) não foi concluída"
}

// lend runs fn in the background with the home's window (see above), one
// action at a time, and answers the click: the page that goes to the
// approval, the result of an action that ended before it (an error before the
// approval, for instance), or, past approvalWait, the notice of a new window.
//
// ctx is the click's: when the browser abandons it (another page, reload),
// the loan ends and a page handed meanwhile opens in a window of its own,
// so that the approval is never lost.
func (s *Server) lend(ctx context.Context, w http.ResponseWriter, base, page, later string, op opKind, fn func(win *Window) (string, error)) (string, error) {
	h := &handedAction{win: newWindow(s.backURL), page: page, done: make(chan struct{}), cont: op.cont, kind: op.kind, flow: op.flow, free: op.free}
	wait := approvalWait
	if op.wait > 0 {
		wait = op.wait
	}
	err := s.startOp(op.what, h, func() {
		msg, err := fn(h.win)
		h.win.stop()
		s.mu.Lock()
		h.msg, h.err = msg, err
		if step := h.win.StepNow(); h.flow != nil && h.flow.Quiet && step > 0 && err == nil {
			// The action shows its own result.
		} else if h.flow != nil && !h.flow.Quiet && step > 0 {
			// Approved and tried: the card says how it ended (doc 06 §47).
			s.ended = h.flow.end(step, err)
			h.msg, h.err = "", nil
		} else if !h.cancelled {
			s.result = &actionResult{msg: msg, err: err, what: op.what}
		}
		s.mu.Unlock()
		close(h.done)
	})
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.handed = h
	s.mu.Unlock()
	select {
	case u := <-h.win.urls:
		s.writeGo(ctx, w, h.win, u)
		return "", errAnswered
	case <-h.done:
		return s.claimResult(h)
	case <-ctx.Done():
		s.abandon(h.win)
		return "", errAnswered
	case <-time.After(wait):
		if u, ok := h.win.stop(); ok {
			s.writeGo(ctx, w, h.win, u)
			return "", errAnswered
		}
		return later, nil
	}
}

// abandon ends the loan of win after its click was abandoned; a page already
// handed opens in a window of its own.
func (s *Server) abandon(win *Window) {
	if u, ok := win.stop(); ok {
		s.openOwn(win, u)
	}
}

// openOwn opens the handed page url in a window of its own, as before §27.3.
func (s *Server) openOwn(win *Window, url string) {
	win.reclaim(url)
	if s.OpenBrowser != nil {
		_ = s.OpenBrowser(url)
	}
}

// writeGo answers the click with the page that goes to url; when the
// browser had already left, the page opens in a window of its own.
func (s *Server) writeGo(ctx context.Context, w http.ResponseWriter, win *Window, url string) {
	writeGo(w, url)
	if ctx.Err() != nil {
		s.openOwn(win, url)
		s.abandon(win) // and one handed meanwhile, if any
	}
}

// claimResult takes the result of h for the page that answers now, so that it does
// not show again on the next one.
func (s *Server) claimResult(h *handedAction) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result != nil && s.result.msg == h.msg && s.result.err == h.err {
		s.result = nil
	}
	return h.msg, h.err
}

// back is GET /volta: where the approval page, the editor and the export page
// go after the decision. It waits for the action that holds the window and
// shows its result on the action's page; a page the action hands meanwhile
// (the login, after "Entrar com o Google" on the passkey page) goes to the
// same window.
func (s *Server) back(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		s.mu.Lock()
		h := s.handed
		s.mu.Unlock()
		page := ""
		if h != nil {
			page = h.page
			wait := backWait
			if h.flow != nil {
				wait = min(wait, flowWait) // the page of the home shows the steps
			}
			select {
			case u := <-h.win.urls:
				s.writeGo(r.Context(), w, h.win, u)
				return
			case <-h.done:
			case <-r.Context().Done():
				s.abandon(h.win)
				return
			case <-time.After(wait):
				if u, ok := h.win.stop(); ok {
					s.writeGo(r.Context(), w, h.win, u)
					return
				}
				// Still going: the notice on the page says so and follows it.
			}
		}
		if next, _ := s.nextURL(); next != "" {
			// The update ended: the window goes to the new version (follow.go).
			s.markFollowed()
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, base+page, http.StatusSeeOther)
	}
}

// goTmpl is the answer to a click on the home whose approval goes to the same
// window: it goes there by itself, without script (meta refresh), and has
// the link. Not a 303: a form posted on the home may not be redirected to
// another port (form-action 'self'), but a page may go there.
var goTmpl = template.Must(template.New("go").Funcs(webui.Funcs()).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta http-equiv="refresh" content="0;url={{.}}"><title>EnvGuard · Aprovação</title>` + appwindow.HeadTags + `
<style>{{egStyle}}</style></head>
<body><main class="solo"><div class="card"><h1>Abrindo a aprovação…</h1><p class="hint">A aprovação abre nesta janela; depois, volta para o EnvGuard.</p><p><a class="btn primary" href="{{.}}">Abrir a aprovação</a></p></div></main></body></html>`))

func writeGo(w http.ResponseWriter, url string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = goTmpl.Execute(w, url)
}

// Operação aberta (achados de QA 29, 62, 76, 98 e 129): a home faz uma
// operação por vez. Quando a pessoa sai de uma aprovação, do editor ou da
// página de exportação sem concluir, a operação continua aberta até expirar.
// Toda página do EnvGuard mostra então o que está aberto, até quando, um link
// para voltar a ela (quando ela tem página) e "Cancelar essa operação", que
// encerra o pedido pendente sem liberar nada.

// approvalLimit is how long an approval page waits for the decision
// (release: 120 s by default); continuationLimit is how long the editor and
// the export page stay open after it (10 minutes). Only estimates for the
// page ("até cerca de"); the action keeps its own limits.
var (
	approvalLimit     = 2 * time.Minute
	continuationLimit = 10 * time.Minute
)

// cancelWait is how long "Cancelar essa operação" waits for the action to end
// before freeing the home anyway.
var cancelWait = 5 * time.Second

// opKind describes an action that borrows the home's window.
type opKind struct {
	what string // "editar .env", shown while it is open
	cont bool   // a page stays open after the approval (editor, export)
	// kind is "editar" or "exportar": what "Cancelar essa operação" says
	// once the approval was given (achados novos 5 e 22).
	kind string
	// flow is what the home shows while the approved operation goes on.
	flow *opFlow
	// wait replaces approvalWait when longer (Atualizar).
	wait time.Duration
	// free: it asks for no approval and is not cancelled in the middle
	// (Atualizar, doc 06 §50).
	free bool
}

// opFlow is an operation that takes a while after the approval (doc 06 §47):
// the home shows its steps and, at the end, a card that stays until closed.
type opFlow struct {
	// Quiet: no card at the end, for an action that shows its result itself.
	Quiet       bool
	Title, Hint string
	Steps       []string // Steps[0] is the approval; Window.Step tells the current
	Done        endedView
	FailTitle   string
	FailText    string
	// Tentar de novo posts Field=Value to Action (under the home's base).
	Action, Field, Value string
}

// stepView is one line of the steps: State is "ok", "now", "bad" or "".
type stepView struct{ Text, State string }

// endedView is how an operation with steps ended, kept until Entendi or
// another operation.
type endedView struct {
	Failed               bool
	Title, Text, Cmd     string
	Steps                []stepView
	Action, Field, Value string
}

// at is the steps with the one being done (or that failed).
func (f *opFlow) at(step int, state string) []stepView {
	out := make([]stepView, len(f.Steps))
	for i, t := range f.Steps {
		out[i].Text = t
		if i < step {
			out[i].State = "ok"
		} else if i == step {
			out[i].State = state
		}
	}
	return out
}

func (f *opFlow) end(step int, err error) *endedView {
	if err == nil {
		v := f.Done
		return &v
	}
	v := &endedView{Failed: true, Title: f.FailTitle, Text: f.FailText, Steps: f.at(step, "bad"), Action: f.Action, Field: f.Field, Value: f.Value}
	if step < len(v.Steps) {
		v.Steps[step].Text += ": " + sentenceOf(err.Error())
	}
	return v
}

// flowWait is backWait for an operation with steps.
var flowWait = 1500 * time.Millisecond

// openOp is the operation that holds the home.
type openOp struct {
	id    uint64
	what  string
	since time.Time
	h     *handedAction // nil: its approval opens in a window of its own
}

// opView is the notice of the operation still open, on every page.
type opView struct {
	What      string
	State     string // "esperando a aprovação", "já aprovada"
	Until     string // "15:04": when it closes by itself, at the latest
	URL       string // "Voltar à operação aberta"
	CanCancel bool
	// Working: approved and still going, with nothing for the person to do
	// (doc 06 §47): the steps, when the operation has them.
	Working     bool
	Title, Hint string
	Steps       []stepView
	Watch       bool // the page reloads by itself
	Free        bool // under way, with no approval (opKind.free)
}

// stuckAfter is when Cancelar comes back to an approved operation that did
// not end: the home is never held for good.
var stuckAfter = 10 * time.Minute

// startOp runs fn in the background, one action at a time. A cancelled
// operation that is still ending no longer holds the home.
func (s *Server) startOp(what string, h *handedAction, fn func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return s.busyErrLocked()
	}
	s.opSeq++
	op := &openOp{id: s.opSeq, what: what, since: time.Now(), h: h}
	s.busy, s.cur, s.ended = true, op, nil
	s.actions.Add(1)
	go func() {
		defer func() {
			s.mu.Lock()
			if s.cur == op {
				s.busy, s.cur = false, nil
			}
			s.mu.Unlock()
			s.actions.Done()
		}()
		fn()
	}()
	return nil
}

// busyErrLocked is the answer to a click while another operation is open.
func (s *Server) busyErrLocked() error {
	if s.cur != nil && s.cur.h == nil {
		what := ""
		if s.cur.what != "" {
			what = " (" + s.cur.what + ")"
		}
		return fmt.Errorf("Ainda há outra operação aberta%s, esperando a aprovação numa janela própria. Aprove ou negue lá; ela se encerra sozinha em até 2 minutos.", what)
	}
	return errBusy
}

// openView is the notice of the open operation, or nil. It asks the approval
// page whether it still waits (a local request, as the click on a notice).
func (s *Server) openView(ctx context.Context) *opView {
	s.mu.Lock()
	op := s.cur
	var h *handedAction
	var approvedAt time.Time
	if op != nil {
		h = op.h
		if h != nil {
			approvedAt = h.approvedAt
		}
	}
	s.mu.Unlock()
	if op == nil {
		return nil
	}
	v := &opView{What: op.what, State: "esperando a aprovação"}
	until := op.since.Add(approvalLimit)
	v.Watch = true
	if s.status().PhoneOnly {
		v.State = waitingPhone
	}
	if h == nil {
		v.Until = until.Format("15:04")
		return v
	}
	if h.free {
		v.State, v.Working, v.Free = "em andamento", true, true
		v.CanCancel = time.Since(op.since) > stuckAfter
		return v
	}
	v.CanCancel = true
	page := h.win.lastPage()
	id, isApproval := approvalID(page)
	if page != "" && isApproval && !notify.Waiting(ctx, page) {
		v.State = "já aprovada"
		if approvedAt.IsZero() {
			approvedAt = time.Now()
			s.mu.Lock()
			if h.approvedAt.IsZero() {
				h.approvedAt = approvedAt
			}
			approvedAt = h.approvedAt
			s.mu.Unlock()
		}
		if h.cont {
			v.Watch = false // the editor or the export page is the one in use
			v.URL = strings.TrimSuffix(page, "/a/"+id) + "/e/" + id
			until = approvedAt.Add(continuationLimit)
			if d := h.win.deadline(); !d.IsZero() {
				until = d
			}
		} else {
			until = time.Time{} // ending: nothing to go back to
			v.Working, v.CanCancel = true, time.Since(approvedAt) > stuckAfter
			if f := h.flow; f != nil {
				v.Title, v.Hint, v.Steps = f.Title, f.Hint, h.win.marked(f.at(max(h.win.StepNow(), 1), "now"))
			}
		}
	} else if page != "" {
		v.URL = page
		if d := h.win.deadline(); !isApproval && !d.IsZero() {
			v.State, until = "esperando o celular", d // the QR page (doc 06 §45)
		}
	}
	if !until.IsZero() {
		v.Until = until.Format("15:04")
	}
	return v
}

// approvalID is the id of an approval page "http://127.0.0.1:port/a/<id>".
func approvalID(page string) (string, bool) {
	if !release.LocalPage(page) {
		return "", false
	}
	i := strings.LastIndex(page, "/a/")
	if i < 0 {
		return "", false
	}
	id := page[i+3:]
	if id == "" || strings.ContainsAny(id, "/?#") {
		return "", false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", false
		}
	}
	return id, true
}

// cancelOp is "Cancelar essa operação": it ends the open operation that
// borrowed the home's window. Nothing is released: the action's context ends
// (the approval is no longer accepted, the editor and the export page
// close) and its result is not shown. If the action does not end within
// cancelWait, the home is freed anyway; its page closes by itself.
func (s *Server) cancelOp(ctx context.Context) (string, error) {
	s.mu.Lock()
	op := s.cur
	s.mu.Unlock()
	if op == nil {
		return "Nenhuma operação estava aberta.", nil
	}
	if op.h == nil {
		return "", s.busyErr()
	}
	h := op.h
	if h.free && time.Since(op.since) <= stuckAfter {
		return "", errUnderWay
	}
	// Was it approved? Then the values were already shown (editor) or
	// downloaded (export): the notice says what ending it does, and not
	// that nothing was released (achados novos 5 e 22).
	s.mu.Lock()
	approved, since := !h.approvedAt.IsZero(), h.approvedAt
	s.mu.Unlock()
	if page := h.win.lastPage(); !approved && page != "" {
		if _, ok := approvalID(page); ok && !notify.Waiting(ctx, page) {
			approved, since = true, time.Now()
		}
	}
	// Approved: a change is under way, and stopping it in the middle would
	// leave it half done (doc 06 §47.1).
	if approved && !h.cont && time.Since(since) <= stuckAfter {
		return "", errApproved
	}
	s.mu.Lock()
	h.cancelled = true
	s.mu.Unlock()
	h.win.end()
	ended := true
	select {
	case <-h.done:
	case <-time.After(cancelWait):
		ended = false
	}
	s.mu.Lock()
	if s.cur == op {
		s.busy, s.cur = false, nil
	}
	if s.handed == h {
		s.handed = nil
	}
	s.mu.Unlock()
	if !ended {
		return "O EnvGuard foi liberado. A página da operação cancelada ainda pode aparecer aberta; ela se encerra sozinha.", nil
	}
	return cancelledText(approved, h.kind), nil
}

var errApproved = errors.New("Essa operação já foi aprovada e está terminando. Espere um pouco: esta página mostra o resultado.")

var errUnderWay = errors.New("Essa operação está terminando. Espere um pouco: esta página mostra o resultado.")

// waitingPhone is the state of an operation when only the phone approves.
const waitingPhone = "esperando você aprovar no celular"

// cancelledText is the notice after "Cancelar essa operação".
func cancelledText(approved bool, kind string) string {
	if !approved {
		return "Operação cancelada. Nada foi liberado nem gravado por ela."
	}
	switch kind {
	case "editar":
		return "Editor fechado. O que não foi salvo nele não foi gravado."
	case "trocar":
		return "O roteiro fechou. O que você já decidiu está guardado; continue quando quiser."
	case "exportar":
		return "A cópia foi encerrada. Se o arquivo já foi baixado, ele continua na pasta de downloads."
	}
	return "Operação encerrada. Ela já tinha sido aprovada."
}

func (s *Server) busyErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busyErrLocked()
}
