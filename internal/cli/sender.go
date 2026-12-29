package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Two queues in the home (doc 06 §25.8, revisão de 20/12/2026: "nada na
// tela deveria consultar o git diretamente"):
//
//   - Event queue: an action of the home writes its files, records an event
//     and answers at once. It never runs git and never waits for the network.
//   - Git queue: one worker, the only thing in the home that runs git. Each
//     round takes every pending event at once: one local commit for all of
//     them, then one sync (fetch, join, push), then the snapshot the pages
//     read is asked again. Then it waits gitRoundInterval before the next
//     round; what arrives meanwhile goes in the next one.
//
// The network (fetch, push) never holds the lock that the pages' writes take
// (gitQueue.local): only the short local steps (commit, join into the working
// tree) do.
//
// Outside the home (run, edit, init in a terminal) a.send is nil and the
// commands commit and send at the end, as before.

// gitRoundInterval is the pause between two rounds of the git queue.
const gitRoundInterval = 2 * time.Second

type gitEventKind int

const (
	evCommit  gitEventKind = iota // files written by an action, to commit
	evRefresh                     // a page found the snapshot old
	evSync                        // Sincronizar, the sync on open, or one awaited
	evJob                         // an action that needs git, run by the worker
)

type gitEvent struct {
	kind   gitEventKind
	msg    string
	files  []string // evCommit: relative to the vault
	prefer string   // evSync
	done   chan syncOutcome
	job    func()
}

// syncOutcome is what a sync awaited (Sincronizar, the sync on open) did.
type syncOutcome struct {
	res     vault.SyncResult
	err     error
	pending int  // commits still not sent after the round
	ran     bool // false: the vault or its repository is not there
}

// gitSnapshot is what the pages show from git, asked by the worker.
type gitSnapshot struct {
	at    time.Time
	vault vault.Status // Files is not filled: pages read the folder
	// fresh: commits not sent appeared in this round, which did not send
	// (a commit made in a terminal): the Cofre says "conferindo" for a
	// moment, never after a sending that failed (doc 06 §32.2).
	fresh bool
}

type gitQueue struct {
	a        *App
	interval time.Duration

	// local serializes the pages' writes of the vault's shared files (the
	// registry) with the worker's local git steps. Never held while the
	// network is used.
	local sync.Mutex

	mu      sync.Mutex
	queue   []gitEvent
	inRound bool
	idle    *sync.Cond
	alert   string
	closing bool
	started bool
	exited  bool
	inJob   atomic.Bool // a job runs: a request it makes asks git in place
	wake    chan struct{}
	jobWake chan struct{} // a job came: it does not wait for the interval
	closeCh chan struct{}
	stopped chan struct{}
	snap    atomic.Pointer[gitSnapshot]
	book    *gitinfo.Book
	hold    sync.Mutex // tests hold it to pause the worker between rounds
	onRound func(start time.Time, commits, syncs int)
	commits int // rounds' commits and syncs, for the tests
	syncs   int
	// later shows on a next page the result of an action that went past
	// homeJobWait (homepage.Server.Later).
	later func(msg string, err error)

	// The local lane (doc 06 §32.6, decisão 72): the questions about a
	// project folder that never use the network (root of the repository,
	// remote, state of the files, hooks). One worker of its own, that never
	// runs git in the vault's folder and never waits for the round, so an
	// action on a folder never seen answers while the sending is stuck.
	localCh      chan func()
	localStopped chan struct{}
	localBusy    atomic.Bool // a refresh of the local lane waits or runs

	sending atomic.Bool // a round is between the fetch and the push

	gh ghState // gh installed and logged in, asked once (doc 06 §32.5)

	// reqs is what the home's requests say about git, filled here and in
	// the local lane; a request never waits for git (teste da rc.11).
	reqs *reqGit
}

// homeJobWait is how long a page waits for an action it gave to the git
// queue before answering that the operation continues.
var homeJobWait = 10 * time.Second

func newGitQueue(a *App) *gitQueue {
	a.regc() // before the worker, which shares it with the window
	q := &gitQueue{
		a:        a,
		interval: gitRoundInterval,
		wake:     make(chan struct{}, 1),
		jobWake:  make(chan struct{}, 1),
		closeCh:  make(chan struct{}),
		stopped:  make(chan struct{}),
		book:     &gitinfo.Book{},
		reqs:     newReqGit(),

		localCh:      make(chan func()),
		localStopped: make(chan struct{}),
	}
	q.idle = sync.NewCond(&q.mu)
	q.book.Asked = q.touch
	q.start()
	return q
}

// errGitLate: what was asked of the git queue did not end in time; the
// repository is taken as out of reach.
var errGitLate = plainGitError(context.DeadlineExceeded)

// start runs the worker; a round runs at once when something waits.
func (q *gitQueue) start() {
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	q.started = true
	q.mu.Unlock()
	go q.run()
	if q.localCh != nil {
		go q.runLocal()
	}
}

// runLocal is the worker of the local lane: it runs the questions one at a
// time, until the home closes.
func (q *gitQueue) runLocal() {
	defer close(q.localStopped)
	for {
		select {
		case fn := <-q.localCh:
			fn()
		case <-q.closeCh:
			return
		}
	}
}

// askLocal runs ask in the local lane and waits for it. When the home is
// closing, the lane is gone: ask runs here, as the jobs of the git queue do
// after it ends.
func (q *gitQueue) askLocal(ask func()) {
	done := make(chan struct{})
	select {
	case q.localCh <- func() { defer close(done); ask() }:
		<-done
	case <-q.closeCh:
		ask()
	}
}

// localAsk routes a question about dir: a project folder goes to the local
// lane; the vault's folder (or one inside it) goes to the git queue, which
// owns it.
func (a *App) localAsk(dir string, ask func()) {
	q := a.send
	if q == nil || q.localCh == nil || dir == "" || withinDir(dir, a.vaultDir()) {
		a.inGit(func(*App) { ask() })
		return
	}
	q.askLocal(ask)
}

// withinDir reports whether dir is root or a folder inside it.
func withinDir(dir, root string) bool {
	return root != "" && inside(root)(dir)
}

// inside is withinDir for many folders: root is resolved once.
func inside(root string) func(dir string) bool {
	clean := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return filepath.Clean(p)
	}
	root = clean(root)
	return func(dir string) bool {
		rel, err := filepath.Rel(root, clean(dir))
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
}

// lockVault holds the vault's shared files while a page writes them, so the
// worker never commits or joins in the middle; outside the home it does
// nothing.
func (a *App) lockVault() func() {
	if a.send == nil || a.send.wake == nil {
		return func() {}
	}
	a.send.local.Lock()
	return a.send.local.Unlock
}

// gitSource is where the home's pages get git's answers: the worker's book in
// the home, git itself elsewhere.
func (a *App) gitSource() gitinfo.Source {
	switch {
	case a.send == nil || a.send.book == nil || a.gitLive:
		return gitinfo.Live{}
	case a.gitSure:
		return a.send.book.Sure(a.localAsk)
	}
	return a.send.book
}

// add puts an event in the queue; it returns at once.
func (q *gitQueue) add(e gitEvent) {
	if q == nil || q.wake == nil {
		return
	}
	q.mu.Lock()
	if q.exited {
		// The worker ended (the home closed): what waits for it is answered
		// here.
		q.mu.Unlock()
		if e.job != nil {
			e.job()
		}
		if e.kind == evCommit {
			// Committed here, so it is not left as a change made outside
			// EnvGuard; it is sent by the next sync.
			if repo := q.a.vaultRepo(q.a.loadDeviceQuiet()); repo.Exists() {
				q.commitAll(repo, []gitEvent{e})
			}
		}
		if e.done != nil {
			e.done <- syncOutcome{err: errGitLate}
		}
		return
	}
	if e.kind == evRefresh && (len(q.queue) > 0 || q.closing) {
		q.mu.Unlock()
		return // any round asks the snapshot again
	}
	q.queue = append(q.queue, e)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
	if e.kind == evJob {
		select {
		case q.jobWake <- struct{}{}:
		default:
		}
	}
}

// commit records files of the vault written by an action, to be committed by
// the next round.
func (q *gitQueue) commit(msg string, rels ...string) {
	if len(rels) == 0 {
		return
	}
	q.add(gitEvent{kind: evCommit, msg: msg, files: rels})
}

// touch is called by the pages when they read the snapshot: an old one, or a
// question it has no answer for, asks for a round.
func (q *gitQueue) touch(missed bool) {
	if missed {
		q.refreshLocal()
	}
	if s := q.snap.Load(); missed || s == nil || time.Since(s.at) >= q.interval {
		q.add(gitEvent{kind: evRefresh})
	}
}

// refreshLocal asks, in the local lane, the questions of the pages about
// project folders, without waiting for the round (doc 06 §32.6): a folder
// never seen shows on the next page even while the sending is stuck. One at
// a time; the vault's folder is left to the round.
func (q *gitQueue) refreshLocal() {
	if q.localCh == nil || !q.localBusy.CompareAndSwap(false, true) {
		return
	}
	vaultDir := q.a.vaultDir()
	fn := func() {
		defer q.localBusy.Store(false)
		inVault := func(string) bool { return false }
		if vaultDir != "" {
			inVault = inside(vaultDir)
		}
		q.book.RefreshWhere(func(dir string) bool { return !inVault(dir) })
	}
	go func() {
		select {
		case q.localCh <- fn:
		case <-q.closeCh:
			q.localBusy.Store(false)
		}
	}()
}

// snapshot is the last snapshot, nil before the first round ends.
func (q *gitQueue) snapshot() *gitSnapshot {
	if q == nil {
		return nil
	}
	q.touch(false)
	return q.snap.Load()
}

// requestSync asks for a sync in the next round; the result comes on the
// channel.
func (q *gitQueue) requestSync(prefer string) <-chan syncOutcome {
	done := make(chan syncOutcome, 1)
	q.add(gitEvent{kind: evSync, prefer: prefer, done: done})
	return done
}

// syncSoon asks for a sync in the next round, without waiting for it: its
// result shows on the Cofre like any sending in the background.
func (q *gitQueue) syncSoon() {
	q.add(gitEvent{kind: evSync})
}

// syncNow asks for a sync and waits for it, up to limit.
func (q *gitQueue) syncNow(prefer string, limit time.Duration) (syncOutcome, bool) {
	select {
	case o := <-q.requestSync(prefer):
		return o, true
	case <-time.After(limit):
		return syncOutcome{}, false
	}
}

// job runs fn in the worker, in the next round; done closes after it.
func (q *gitQueue) job(fn func()) <-chan struct{} {
	done := make(chan struct{})
	q.add(gitEvent{kind: evJob, job: func() { defer close(done); fn() }})
	return done
}

// inGit runs fn where git may run: in the home, in the git queue, waiting for
// it; elsewhere, right here. fn gets the App whose questions to git are asked
// now (gitLive). fn must not wait for the git queue itself. For the
// operations that run apart from the page (after an approval), or for a page
// action that needs an answer git has not given yet; git's own calls have
// time limits.
func (a *App) inGit(fn func(b *App)) {
	if a.send == nil || a.send.wake == nil || a.gitLive {
		fn(a)
		return
	}
	b := a.live()
	<-a.send.job(func() { fn(b) })
}

// live is a copy of a that asks git itself, for the worker.
func (a *App) live() *App {
	a.regc() // the copy shares the registry's cache
	b := *a
	b.gitLive, b.gitSure = true, false
	return &b
}

// sure is a copy of a for the page actions that write from what git says:
// an answer not given yet is asked through the git queue, never guessed.
func (a *App) sure() *App {
	a.regc()
	b := *a
	b.gitSure = true
	return &b
}

// pageGit is inGit for an action of a page with a result: past homeJobWait,
// the page answers that the operation continues (homepage.ErrLater) and the
// result shows on a next page.
func (a *App) pageGit(fn func(b *App) (string, error)) (string, error) {
	if a.send == nil || a.send.wake == nil || a.gitLive {
		return fn(a)
	}
	var msg string
	var err error
	b := a.live()
	done := a.send.job(func() { msg, err = fn(b) })
	select {
	case <-done:
		return msg, err
	case <-time.After(homeJobWait):
	}
	q := a.send
	go func() {
		<-done
		q.mu.Lock()
		later := q.later
		q.mu.Unlock()
		if later != nil {
			later(msg, err)
		}
	}()
	return "", homepage.ErrLater
}

func (q *gitQueue) take(only func(gitEvent) bool) []gitEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out, keep []gitEvent
	for _, e := range q.queue {
		if only == nil || only(e) {
			out = append(out, e)
		} else {
			keep = append(keep, e)
		}
	}
	q.queue = keep
	return out
}

func (q *gitQueue) run() {
	defer close(q.stopped)
	for {
		if !q.waitWork() {
			return
		}
		q.pause()
		q.round()
		q.mu.Lock()
		closing := q.closing
		q.mu.Unlock()
		if closing {
			continue // the final round goes at once
		}
		q.rest()
	}
}

// pause is where the tests stop the worker (hold).
func (q *gitQueue) pause() {
	q.hold.Lock()
	q.hold.Unlock()
}

// rest waits gitRoundInterval before the next round. An action that needs a
// git answer now (a job: Proteger, the details of an approval, one git call
// at a time) does not wait for it: it runs at once, alone; what it commits
// goes in the next round.
func (q *gitQueue) rest() {
	timer := time.NewTimer(q.interval)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return
		case <-q.closeCh:
			return
		case <-q.jobWake:
			q.pause()
			q.runJobs()
		}
	}
}

// runJobs runs the jobs in the queue, out of a round.
func (q *gitQueue) runJobs() {
	q.mu.Lock()
	q.inRound = true
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.inRound = false
		q.idle.Broadcast()
		q.mu.Unlock()
	}()
	for _, e := range q.take(func(e gitEvent) bool { return e.kind == evJob }) {
		q.inJob.Store(true)
		e.job()
		q.inJob.Store(false)
	}
}

// waitWork waits for an event; false when the home is closing and nothing
// is left.
func (q *gitQueue) waitWork() bool {
	for {
		q.mu.Lock()
		n, closing := len(q.queue), q.closing
		if n == 0 && closing {
			q.exited = true
		}
		q.mu.Unlock()
		if n > 0 {
			return true
		}
		if closing {
			return false
		}
		select {
		case <-q.wake:
		case <-q.closeCh:
		}
	}
}

func (q *gitQueue) round() {
	start := time.Now()
	q.mu.Lock()
	q.inRound = true
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.inRound = false
		q.idle.Broadcast()
		q.mu.Unlock()
	}()
	a := q.a
	events := q.take(nil)

	isCommit := func(e gitEvent) bool { return e.kind == evCommit }
	// Actions that need git run first: what they commit goes in this round,
	// and is sent in it.
	jobs := false
	if len(filterEvents(events, func(e gitEvent) bool { return e.kind == evJob })) > 0 {
		// The commits waiting go back to the queue: a job may commit them
		// before it keeps the HEAD to go back to (doc 06 §34.2), and those
		// it leaves come back below.
		q.mu.Lock()
		q.queue = append(filterEvents(events, isCommit), q.queue...)
		q.mu.Unlock()
		events = filterEvents(events, func(e gitEvent) bool { return !isCommit(e) })
	}
	for _, e := range events {
		if e.kind == evJob {
			jobs = true
			q.inJob.Store(true)
			e.job()
			q.inJob.Store(false)
		}
	}
	if jobs {
		events = append(events, q.take(isCommit)...)
	}
	var waiters []chan syncOutcome
	prefer, wantSync, commits := "", false, 0
	for _, e := range events {
		switch e.kind {
		case evCommit:
			wantSync = true
			commits++
		case evSync:
			wantSync = true
			if e.prefer != "" {
				prefer = e.prefer
			}
			if e.done != nil {
				waiters = append(waiters, e.done)
			}
		}
	}

	dev := a.loadDeviceQuiet()
	repo := a.vaultRepo(dev)
	if q.reqs != nil && repo.Exists() && !q.reqs.has(gitinfo.Repo(repo.Dir)) {
		// The first round: what the home's requests read about the vault,
		// before the network (teste da rc.11).
		q.reqs.fill(gitinfo.Repo(repo.Dir))
	}
	out := syncOutcome{}
	synced := false
	if repo.Exists() {
		ctx, cancel := context.WithTimeout(context.Background(), vault.GitTimeout+2*vault.TransferTimeout)
		var f vault.Fetched
		var ferr error
		if wantSync && repo.Remote != "" {
			// The network, without the lock of the pages. From here to the
			// push, the Cofre says "enviando" (doc 06 §32.2).
			q.sending.Store(true)
			defer q.sending.Store(false)
			f, ferr = repo.Fetch(ctx)
			synced = true
		}
		q.local.Lock()
		// Everything written until now goes in one commit, events taken at
		// the start of the round and those that came during the fetch. A
		// round without a sync leaves those that came late to the next one,
		// which sends them (they would stay here, not sent).
		late := []gitEvent(nil)
		if synced || repo.Remote == "" {
			late = q.take(isCommit)
		}
		q.commitAll(repo, append(filterEvents(events, isCommit), late...))
		push := false
		if synced {
			out.err = ferr
			if ferr == nil {
				out.res, push, out.err = repo.Join(ctx, f, prefer)
			}
		}
		q.local.Unlock()
		if synced && out.err == nil && push {
			// The network again, without the lock.
			out.res.PushErr = repo.Push(ctx)
			out.res.Pushed = out.res.PushErr == nil
			if f.Empty {
				out.err = out.res.PushErr
			}
		}
		cancel()
		q.sending.Store(false)
		out.ran = synced
		if synced {
			a.regInvalidate()
		}
	} else if commits > 0 {
		// The commit events of a vault that is not there: nothing to do.
		_ = q.take(isCommit)
	}
	if !synced && wantSync && repo.Exists() && repo.Remote == "" {
		out.err = vault.ErrNoRemote
	}
	if !repo.Exists() && len(waiters) > 0 {
		out.err = fmt.Errorf("o cofre não existe em %s", repo.Dir)
	}

	// The alert of a background sending (decision 45), for the next page.
	alert := ""
	var ce *vault.ConflictError
	switch {
	case out.res.RegistryDropped:
		alert = capitalize(ErrRegistryConflict.Error()) + "."
	case errors.As(out.err, &ce) && len(waiters) == 0:
		alert = "O envio ao repositório do cofre parou num conflito. Abra o Cofre para ver as variáveis e escolher o lado."
	case out.err != nil && synced && len(waiters) == 0:
		// Network or remote down: the commit stays here and the Cofre shows
		// it as pending; it goes in the next sending.
		fmt.Fprintf(a.stderr(), "aviso: o cofre não foi enviado ao repositório (%v); vai no próximo envio\n", plainGitError(out.err))
	}

	snap := q.refresh(repo, synced)
	out.pending = snap.vault.Pending
	if repo.Exists() {
		// What the home's requests read: the vault's, after what this round
		// committed or brought; the project folders', in the local lane.
		q.refreshReqVault(synced || jobs || commits > 0)
		q.refreshReqs()
	}

	q.mu.Lock()
	if alert != "" {
		q.alert = alert
	}
	if synced {
		q.syncs++
	}
	hook := q.onRound
	q.mu.Unlock()
	for _, w := range waiters {
		w <- out
	}
	if hook != nil {
		hook(start, commits, len(waiters))
	}
}

func filterEvents(events []gitEvent, keep func(gitEvent) bool) []gitEvent {
	var out []gitEvent
	for _, e := range events {
		if keep(e) {
			out = append(out, e)
		}
	}
	return out
}

// commitAll makes one commit of the files of every event; the message is the
// one of the event, or the events' joined.
func (q *gitQueue) commitAll(repo *vault.Repo, events []gitEvent) {
	if len(events) == 0 {
		return
	}
	seen := map[string]bool{}
	var files, msgs []string
	for _, e := range events {
		for _, f := range e.files {
			if !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
		if e.msg != "" && !containsStr(msgs, e.msg) {
			msgs = append(msgs, e.msg)
		}
	}
	sort.Strings(files)
	msg := strings.Join(msgs, "; ")
	if len(msg) > 200 {
		msg = fmt.Sprintf("%s e mais %d", msgs[0], len(msgs)-1)
	}
	if err := repo.Commit(msg, files); err != nil {
		fmt.Fprintf(q.a.stderr(), "aviso: o arquivo foi gravado, mas o commit no cofre falhou: %v\n", err)
		return
	}
	q.mu.Lock()
	q.commits++
	q.mu.Unlock()
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// refresh asks git what the pages show and publishes it at once.
func (q *gitQueue) refresh(repo *vault.Repo, synced bool) *gitSnapshot {
	st := repo.Status()
	st.Files = nil
	q.book.Refresh()
	s := &gitSnapshot{at: time.Now(), vault: st}
	if prev := q.snap.Load(); !synced && st.Pending > 0 && (prev == nil || st.Pending > prev.vault.Pending) {
		s.fresh = true
	}
	q.snap.Store(s)
	return s
}

// checkingFor is how long after a round the Cofre says "conferindo" for a
// commit still not sent (made in a terminal, outside the home): the next
// round will tell (doc 06 §32.2).
const checkingFor = 4 * time.Second

// sendingNow reports whether the git queue is sending the vault: a round is
// between the fetch and the push, or a commit waits in the queue (doc 06
// §32.2).
func (q *gitQueue) sendingNow() bool {
	if q == nil || q.wake == nil {
		return false
	}
	if q.sending.Load() {
		return true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range q.queue {
		if e.kind == evCommit {
			return true
		}
	}
	return false
}

// takeAlert returns the alert of the last sending, once.
func (q *gitQueue) takeAlert() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	msg := q.alert
	q.alert = ""
	return msg
}

// wait blocks until no event is pending and no round runs, up to limit.
func (q *gitQueue) wait(limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		q.mu.Lock()
		for q.inRound || len(q.queue) > 0 {
			q.idle.Wait()
		}
		q.mu.Unlock()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(limit):
		return false
	}
}

// close stops the worker after the round in progress and a final round for
// what is pending, up to limit.
func (q *gitQueue) close(limit time.Duration) bool {
	if q == nil || q.wake == nil {
		return true
	}
	q.mu.Lock()
	if !q.closing {
		q.closing = true
		close(q.closeCh)
	}
	started := q.started
	q.mu.Unlock()
	if !started {
		return true
	}
	select {
	case <-q.stopped:
	case <-time.After(limit):
		return false
	}
	// The question in the local lane ends too, so no git is left in a project
	// folder; it only reads, so what was sent does not depend on it.
	if q.localCh != nil {
		select {
		case <-q.localStopped:
		case <-time.After(min(limit, gitinfo.Timeout)):
		}
	}
	return true
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// vaultState is the vault's state for a page. In the home, what comes from
// git is the git queue's snapshot (neutral before the first round) and the
// files come from the folder; elsewhere, git is asked now.
func (a *App) vaultState(repo *vault.Repo) vault.Status {
	if a.send == nil || a.send.wake == nil {
		return repo.Status()
	}
	st := vault.Status{Dir: repo.Dir, Remote: repo.Remote, Exists: repo.Exists()}
	snap := a.send.snapshot()
	if !st.Exists {
		return st
	}
	if snap != nil && snap.vault.Exists && snap.vault.Dir == repo.Dir {
		v := snap.vault
		st.LastCommit, st.LastTime, st.Pending, st.Behind, st.Dirty = v.LastCommit, v.LastTime, v.Pending, v.Behind, v.Dirty
	}
	st.Files = repo.Files()
	return st
}

// ensureVault creates the vault if it is not there; in the home, git init
// runs in the git queue (doc 06 §25.8).
func (a *App) ensureVault(repo *vault.Repo) error {
	if repo.Exists() {
		return repo.Ensure() // only looks for git
	}
	var err error
	a.inGit(func(*App) { err = repo.Ensure() })
	return err
}
