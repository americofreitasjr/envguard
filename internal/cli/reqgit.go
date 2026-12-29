package cli

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/request"
)

// reqGit keeps, in memory, what the home's requests say about git: the
// repository of each project folder of this computer and of the vault (root,
// remote, last commit, files not committed) and the content of the .enc
// files in each repository's last commit. The git queue fills it, in its
// rounds (the vault) and in the local lane (the project folders); making a
// request in the home reads it and never waits for git (teste da rc.11,
// 20/12/2026: "navegação no projeto sempre o json, git na fila"). A folder
// with no answer yet goes without the git details and is asked for the next
// time. Nothing of it is written to disk.
type reqGit struct {
	mu    sync.Mutex
	repos map[string]reqRepo  // by the folder with .git (gitinfo.Repo)
	heads map[string]reqHeads // by the root git gave
	want  map[string]time.Time

	vaultWanted atomic.Bool // a request missed the vault's answer
	localBusy   atomic.Bool // a refresh of the project folders waits or runs
	asked       atomic.Int64
}

type reqRepo struct {
	repo request.GitRepo
	ok   bool // false: git says it is not a repository
	at   time.Time
}

// reqHeads is the content of the .enc files of a repository's last commit.
type reqHeads struct {
	head  string
	files map[string][]byte // slash-separated, relative to the root
}

// reqGitTTL is how old the answer about a project folder may be before the
// local lane asks it again.
const reqGitTTL = 30 * time.Second

// maxHeadBytes bounds the content kept of a repository's last commit.
const maxHeadBytes = 8 << 20

func newReqGit() *reqGit {
	return &reqGit{repos: map[string]reqRepo{}, heads: map[string]reqHeads{}, want: map[string]time.Time{}}
}

// reqGitView answers a request from the cache; miss is called for a folder
// with no answer.
type reqGitView struct {
	c    *reqGit
	miss func(key string)
}

func (v reqGitView) Repo(dir string) (request.GitRepo, bool) {
	key := gitinfo.Repo(dir)
	if key == "" {
		return request.GitRepo{}, false // no .git above it: outside git
	}
	v.c.mu.Lock()
	r, ok := v.c.repos[key]
	if !ok {
		v.c.want[key] = time.Now()
	}
	v.c.mu.Unlock()
	if !ok {
		v.miss(key)
		return request.GitRepo{}, false
	}
	return r.repo, r.ok
}

func (v reqGitView) HeadFile(root, rel string) ([]byte, bool) {
	v.c.mu.Lock()
	h, ok := v.c.heads[root]
	v.c.mu.Unlock()
	if !ok {
		return nil, false
	}
	data, in := h.files[rel]
	if !in {
		return nil, true
	}
	return data, true
}

// set keeps the answer about key, asked now.
func (c *reqGit) set(key string, r request.GitRepo, ok bool) {
	c.mu.Lock()
	c.repos[key] = reqRepo{repo: r, ok: ok, at: time.Now()}
	c.mu.Unlock()
}

// fill asks git (never through request.Around: only the git queue calls it)
// about the repository at key and keeps the answer; the content of the last
// commit is asked again only when the commit changed.
func (c *reqGit) fill(key string) {
	c.asked.Add(1)
	r, ok := request.DirectGit.Repo(key)
	c.set(key, r, ok)
	if !ok || r.Head == "" {
		return
	}
	c.mu.Lock()
	h, have := c.heads[r.Root]
	c.mu.Unlock()
	if have && h.head == r.Head {
		return
	}
	files, err := headEncFiles(r.Root)
	if err != nil {
		return
	}
	c.mu.Lock()
	c.heads[r.Root] = reqHeads{head: r.Head, files: files}
	c.mu.Unlock()
}

// stale reports whether key has no answer, or one older than ttl.
func (c *reqGit) stale(key string, ttl time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.repos[key]
	return !ok || time.Since(r.at) >= ttl
}

// has reports whether key has an answer.
func (c *reqGit) has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.repos[key]
	return ok
}

// wanted is the folders requests asked in the last wantTTL.
func (c *reqGit) wanted() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for k, t := range c.want {
		if time.Since(t) > 10*time.Minute {
			delete(c.want, k)
			continue
		}
		out = append(out, k)
	}
	return out
}

// headEncFiles is the content of the .enc files of root's last commit: one
// git ls-tree and one git cat-file for all of them.
func headEncFiles(root string) (map[string][]byte, error) {
	out, err := gitinfo.Run(root, nil, "ls-tree", "-r", "-z", "HEAD")
	if err != nil {
		return nil, err
	}
	var ids []string
	names := map[string][]string{}
	for _, e := range bytes.Split(out, []byte{0}) {
		meta, name, ok := strings.Cut(string(e), "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || f[1] != "blob" || !strings.HasSuffix(name, ".enc") {
			continue
		}
		if _, seen := names[f[2]]; !seen {
			ids = append(ids, f[2])
		}
		names[f[2]] = append(names[f[2]], name)
	}
	files := map[string][]byte{}
	if len(ids) == 0 {
		return files, nil
	}
	out, err = gitinfo.Run(root, []byte(strings.Join(ids, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	total := 0
	for len(out) > 0 {
		nl := bytes.IndexByte(out, '\n')
		if nl < 0 {
			break
		}
		f := strings.Fields(string(out[:nl]))
		out = out[nl+1:]
		if len(f) != 3 || f[1] != "blob" {
			continue // "<id> missing"
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size < 0 || size > len(out) {
			return nil, fmt.Errorf("git cat-file: resposta inesperada")
		}
		data := append([]byte{}, out[:size]...)
		out = out[size:]
		if len(out) > 0 && out[0] == '\n' {
			out = out[1:]
		}
		total += size
		if total > maxHeadBytes {
			return nil, fmt.Errorf("arquivos do último commit grandes demais")
		}
		for _, n := range names[f[0]] {
			files[n] = data
		}
	}
	return files, nil
}

// reqGit is where a request's git details come from: in the home, the cache
// the git queue keeps (never waiting for git); elsewhere, and in the worker,
// git itself.
func (a *App) reqGit() request.Git {
	q := a.send
	if q == nil || q.wake == nil || q.reqs == nil || a.gitLive {
		return request.LiveGit
	}
	vaultDir := a.vaultDir()
	return reqGitView{c: q.reqs, miss: func(key string) {
		if withinDir(key, vaultDir) {
			q.reqs.vaultWanted.Store(true)
			q.add(gitEvent{kind: evRefresh})
			return
		}
		q.refreshReqs()
	}}
}

// refreshReqVault fills the vault's answer in a round: when there is none, a
// request missed it, the round committed or synced, or the last commit is
// another one (a commit made in a terminal: the comparison with the last
// commit, "alterado fora do EnvGuard", must not use an old one).
func (q *gitQueue) refreshReqVault(changed bool) {
	if q.reqs == nil {
		return
	}
	key := gitinfo.Repo(q.a.vaultDir())
	if key == "" {
		return
	}
	if !changed && !q.reqs.vaultWanted.Swap(false) && q.reqs.has(key) {
		out, err := gitinfo.Run(key, nil, "rev-parse", "HEAD")
		q.reqs.mu.Lock()
		r := q.reqs.repos[key]
		q.reqs.mu.Unlock()
		changed = err != nil || strings.TrimSpace(string(out)) != r.repo.Head
		if !changed {
			return
		}
	}
	q.reqs.fill(key)
}

// refreshReqs asks, in the local lane and without waiting, about the
// project folders of this computer (the registry's and the links') and the
// folders requests asked, when the answer is older than reqGitTTL. One
// folder at a time, so a question of a page goes in between.
func (q *gitQueue) refreshReqs() {
	if q.reqs == nil || q.localCh == nil || !q.reqs.localBusy.CompareAndSwap(false, true) {
		return
	}
	a := q.a
	go func() {
		defer q.reqs.localBusy.Store(false)
		vaultDir := a.vaultDir()
		seen := map[string]bool{}
		var keys []string
		add := func(dir string) {
			if dir == "" || withinDir(dir, vaultDir) {
				return
			}
			key := gitinfo.Repo(dir)
			if key == "" || seen[key] {
				return
			}
			seen[key] = true
			keys = append(keys, key)
		}
		for _, k := range q.reqs.wanted() {
			add(k)
		}
		if _, m := a.myRegistry(); m != nil {
			for f := range m.Folders {
				add(filepath.Clean(f))
			}
			for _, pl := range m.Files {
				if pl.Folder != "" {
					add(filepath.Clean(pl.Folder))
				}
			}
		}
		for _, f := range a.loadLinks() {
			add(f)
		}
		for _, key := range keys {
			if !q.reqs.stale(key, reqGitTTL) {
				continue
			}
			done := make(chan struct{})
			select {
			case q.localCh <- func() { defer close(done); q.reqs.fill(key) }:
				<-done
			case <-q.closeCh:
				return
			}
		}
	}()
}
