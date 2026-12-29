package gitinfo

import (
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Source answers what the index of the home asks git about a folder.
// Live asks git now; Book answers from what a background worker asked
// before, so that a page never runs git (doc 06 §25.8, revisão de
// 20/12/2026).
type Source interface {
	// Toplevel is the root of the work tree of dir's repository; "" outside git.
	Toplevel(dir string) string
	// Origin is the URL of the remote "origin" of dir's repository.
	Origin(dir string) string
	// FilesState says which of rels (relative to root) are not committed or
	// are ignored.
	FilesState(root string, rels []string) State
	// Hooks is the folder of the hooks of dir's repository; "" outside git.
	Hooks(dir string) string
}

// Live asks git at each call (with the caches of this package).
type Live struct{}

func (Live) Toplevel(dir string) string { return Toplevel(dir) }
func (Live) Origin(dir string) string   { return Origin(dir) }
func (Live) Hooks(dir string) string    { return Hooks(dir) }

// FilesState is FilesState of the package, with the fallbacks: when a call
// fails, or on macOS for a name that git may write in another Unicode form,
// the file is asked by itself.
func (Live) FilesState(root string, rels []string) State {
	st, ok := FilesState(root, rels)
	for _, rel := range rels {
		key := Key(rel)
		if ok && (st.Uncommitted[key] || st.Ignored[key] || !askAlone(rel)) {
			continue
		}
		out, err := Run(root, nil, "status", "--porcelain", "--", rel)
		line := strings.TrimSpace(string(out))
		st.Uncommitted[key] = err == nil && line != ""
		st.Untracked[key] = err == nil && strings.HasPrefix(line, "??")
		_, err = Run(root, nil, "check-ignore", "-q", "--", rel)
		st.Ignored[key] = err == nil
	}
	return st
}

// askAlone reports whether a file that git did not mention must be asked
// again by itself: on macOS, git may give a name with accents in another
// Unicode form than the one of the path, and the lookup would miss it.
func askAlone(rel string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for i := 0; i < len(rel); i++ {
		if rel[i] >= 0x80 {
			return true
		}
	}
	return false
}

// wantTTL: a question no page asked for this long is no longer asked again.
const wantTTL = 10 * time.Minute

// Book answers from the last answers of Refresh and never runs git. A
// question it has no answer for is noted, answered with a neutral value
// (Toplevel: the folder with ".git" found on disk; Origin: none; FilesState:
// nothing to report) and asked in the next Refresh. Asked, when set, is
// called on every question, with missed true when the answer was not there.
type Book struct {
	Asked func(missed bool)

	mu    sync.Mutex
	top   map[string]string
	orig  map[string]string
	hooks map[string]string
	files map[string]State
	// what pages asked, with when they last asked
	wantTop   map[string]time.Time
	wantOrig  map[string]time.Time
	wantHooks map[string]time.Time
	wantFiles map[string]map[string]time.Time
	live      Source // tests may replace it
}

func (b *Book) init() {
	if b.wantTop == nil || len(b.wantTop)+len(b.wantOrig)+len(b.wantHooks)+len(b.wantFiles) > maxCached {
		b.wantTop, b.wantOrig, b.wantHooks = map[string]time.Time{}, map[string]time.Time{}, map[string]time.Time{}
		b.wantFiles = map[string]map[string]time.Time{}
	}
}

func (b *Book) asked(missed bool) {
	if b.Asked != nil {
		b.Asked(missed)
	}
}

func (b *Book) Toplevel(dir string) string {
	b.mu.Lock()
	b.init()
	b.wantTop[dir] = time.Now()
	v, ok := b.top[dir]
	b.mu.Unlock()
	b.asked(!ok)
	if !ok {
		return Repo(dir)
	}
	return v
}

func (b *Book) Origin(dir string) string {
	b.mu.Lock()
	b.init()
	b.wantOrig[dir] = time.Now()
	v, ok := b.orig[dir]
	b.mu.Unlock()
	b.asked(!ok)
	return v
}

// Hooks answers, before git did, the usual folder: .git/hooks.
func (b *Book) Hooks(dir string) string {
	b.mu.Lock()
	b.init()
	b.wantHooks[dir] = time.Now()
	v, ok := b.hooks[dir]
	b.mu.Unlock()
	b.asked(!ok)
	if !ok {
		if repo := Repo(dir); repo != "" {
			return filepath.Join(repo, ".git", "hooks")
		}
		return ""
	}
	return v
}

// Answered reports whether rel of root was answered by git already.
func (b *Book) Answered(root, rel string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.files[root]
	return ok && st.asked[Key(rel)]
}

func (b *Book) FilesState(root string, rels []string) State {
	out := State{Uncommitted: map[string]bool{}, Ignored: map[string]bool{}, Untracked: map[string]bool{}}
	now := time.Now()
	b.mu.Lock()
	b.init()
	w := b.wantFiles[root]
	if w == nil {
		w = map[string]time.Time{}
		b.wantFiles[root] = w
	}
	st, have := b.files[root]
	missed := !have
	for _, r := range rels {
		if _, ok := w[r]; !ok {
			missed = true
		}
		w[r] = now
		k := Key(r)
		if have {
			out.Uncommitted[k], out.Ignored[k], out.Untracked[k] = st.Uncommitted[k], st.Ignored[k], st.Untracked[k]
		}
	}
	b.mu.Unlock()
	b.asked(missed)
	return out
}

// Refresh asks git everything pages asked in the last wantTTL and keeps the
// answers for the next pages. Only the worker of the home calls it.
func (b *Book) Refresh() { b.refresh(nil) }

// RefreshWhere asks git only the questions about the folders keep accepts and
// adds the answers to the ones kept; the other answers do not change. The
// local lane of the home calls it for the project folders, so that a folder
// never seen shows without waiting for the vault's sending (doc 06 §32.6).
func (b *Book) RefreshWhere(keep func(dir string) bool) {
	if keep == nil {
		keep = func(string) bool { return true }
	}
	b.refresh(keep)
}

// onceEach is keep asked once for each folder; nil keeps all.
func onceEach(keep func(dir string) bool) func(string) bool {
	seen := map[string]bool{}
	return func(d string) bool {
		v, ok := seen[d]
		if !ok {
			v = keep == nil || keep(d)
			seen[d] = v
		}
		return v
	}
}

func no(ok func(string) bool) func(string) bool { return func(d string) bool { return !ok(d) } }

func (b *Book) refresh(keep func(dir string) bool) {
	b.mu.Lock()
	b.init()
	live := b.live
	if live == nil {
		live = Live{}
	}
	cut := time.Now().Add(-wantTTL)
	var tops, origs, hooks []string
	for d, t := range b.wantTop {
		if t.Before(cut) {
			delete(b.wantTop, d)
			continue
		}
		tops = append(tops, d)
	}
	for d, t := range b.wantOrig {
		if t.Before(cut) {
			delete(b.wantOrig, d)
			continue
		}
		origs = append(origs, d)
	}
	for d, t := range b.wantHooks {
		if t.Before(cut) {
			delete(b.wantHooks, d)
			continue
		}
		hooks = append(hooks, d)
	}
	files := map[string][]string{}
	for root, w := range b.wantFiles {
		for r, t := range w {
			if t.Before(cut) {
				delete(w, r)
				continue
			}
			files[root] = append(files[root], r)
		}
		if len(w) == 0 {
			delete(b.wantFiles, root)
		}
	}
	b.mu.Unlock()
	// Asked only now: keep opens folders, and every page waits for this lock
	// (doc 06 §67).
	ok := onceEach(keep)
	tops, origs, hooks = slices.DeleteFunc(tops, no(ok)), slices.DeleteFunc(origs, no(ok)), slices.DeleteFunc(hooks, no(ok))
	maps.DeleteFunc(files, func(root string, _ []string) bool { return !ok(root) })

	top, orig, hk, fs := map[string]string{}, map[string]string{}, map[string]string{}, map[string]State{}
	for _, d := range tops {
		top[d] = live.Toplevel(d)
	}
	for _, d := range origs {
		orig[d] = live.Origin(d)
	}
	for _, d := range hooks {
		hk[d] = live.Hooks(d)
	}
	for root, rels := range files {
		st := live.FilesState(root, rels)
		st.asked = map[string]bool{}
		for _, r := range rels {
			st.asked[Key(r)] = true
		}
		fs[root] = st
	}
	b.mu.Lock()
	if keep == nil {
		b.top, b.orig, b.hooks, b.files = top, orig, hk, fs
	} else {
		b.top, b.orig, b.hooks = mergeAnswers(b.top, top), mergeAnswers(b.orig, orig), mergeAnswers(b.hooks, hk)
		if b.files == nil {
			b.files = map[string]State{}
		}
		for k, v := range fs {
			b.files[k] = v
		}
	}
	b.mu.Unlock()
}

func mergeAnswers(into, add map[string]string) map[string]string {
	if into == nil {
		into = map[string]string{}
	}
	for k, v := range add {
		into[k] = v
	}
	return into
}

// Sure answers like b, but a question b has no answer for is asked through
// run (the worker), now, and kept for the next pages. For the actions that
// write from what git says: they never act on a neutral answer. run gets the
// folder the question is about, so the home can ask a project folder's
// question apart from the vault's sending (doc 06 §32.6).
func (b *Book) Sure(run func(dir string, ask func())) Source { return sure{b, run} }

type sure struct {
	b   *Book
	run func(dir string, ask func())
}

func (s sure) live() Source {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	if s.b.live != nil {
		return s.b.live
	}
	return Live{}
}

func (s sure) known(sel func(b *Book) (*map[string]string, map[string]time.Time), dir string, ask func(Source) string) string {
	s.b.mu.Lock()
	s.b.init()
	m, want := sel(s.b)
	want[dir] = time.Now()
	v, ok := (*m)[dir]
	s.b.mu.Unlock()
	if ok {
		return v
	}
	live := s.live()
	s.run(dir, func() { v = ask(live) })
	s.b.mu.Lock()
	m, _ = sel(s.b)
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[dir] = v
	s.b.mu.Unlock()
	return v
}

func (s sure) Toplevel(dir string) string {
	return s.known(func(b *Book) (*map[string]string, map[string]time.Time) { return &b.top, b.wantTop }, dir,
		func(l Source) string { return l.Toplevel(dir) })
}

func (s sure) Origin(dir string) string {
	return s.known(func(b *Book) (*map[string]string, map[string]time.Time) { return &b.orig, b.wantOrig }, dir,
		func(l Source) string { return l.Origin(dir) })
}

func (s sure) Hooks(dir string) string {
	return s.known(func(b *Book) (*map[string]string, map[string]time.Time) { return &b.hooks, b.wantHooks }, dir,
		func(l Source) string { return l.Hooks(dir) })
}

func (s sure) FilesState(root string, rels []string) State {
	all := true
	for _, r := range rels {
		all = all && s.b.Answered(root, r)
	}
	if all {
		return s.b.FilesState(root, rels)
	}
	var st State
	live := s.live()
	s.run(root, func() { st = live.FilesState(root, rels) })
	return st
}
