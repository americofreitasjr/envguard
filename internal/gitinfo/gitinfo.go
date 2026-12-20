// Package gitinfo answers the questions the index of the home asks git about
// a folder (its repository, the remote "origin", what is not committed or is
// ignored) with as few git processes as possible: on Windows each one costs
// tens of milliseconds, and the home asks on every page.
//
// The repository of a folder and its remote are kept in memory between pages
// and asked again when the files of the repository's configuration (or the
// user's global one) change; what is committed or ignored is never kept: it
// is asked once per repository for all its files.
package gitinfo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/winmode"
)

// Timeout is how long one git call may take.
const Timeout = 5 * time.Second

// maxCached bounds each cache; past it, the cache starts over.
const maxCached = 1000

// Run runs git in dir with stdin (nil: none) and returns its output.
func Run(dir string, stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	winmode.HideConsole(cmd)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.Output()
}

// Repo is the nearest folder at or above dir with a ".git" (folder or file),
// where git would find the repository; "" when there is none. Like git, it
// walks up from the real folder: a folder reached by a symbolic link belongs
// to the repository of the folder the link points to.
func Repo(dir string) string {
	if _, err := os.Stat(dir); err != nil {
		return "" // like git -C, which fails on a folder that is not there
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	dir = filepath.Clean(dir)
	for {
		if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// stamp tells whether a set of files changed: size, time and kind of each
// (zero for a file that does not exist).
type stamp string

func stampOf(paths ...string) stamp {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		if info, err := os.Stat(p); err == nil {
			b.WriteString("|" + info.ModTime().UTC().Format(time.RFC3339Nano) + "|" + info.Mode().String() + "|")
			b.WriteString(strconv.FormatInt(info.Size(), 10))
		}
		b.WriteByte(0)
	}
	return stamp(b.String())
}

// globalFiles are the user's and the system's git configuration: a change
// there (safe.directory, url.insteadOf) may change the answers.
func globalFiles() []string {
	var out []string
	if p := os.Getenv("GIT_CONFIG_GLOBAL"); p != "" {
		out = append(out, p)
	}
	if p := os.Getenv("GIT_CONFIG_SYSTEM"); p != "" {
		out = append(out, p)
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".gitconfig"))
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		out = append(out, filepath.Join(x, "git", "config"))
	} else if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".config", "git", "config"))
	}
	if runtime.GOOS != "windows" {
		out = append(out, "/etc/gitconfig")
	}
	return out
}

// configFiles are the files whose change may change what git answers about
// the repository at repo (a folder with ".git"): its configuration, also for
// a worktree or a submodule, where ".git" is a file that points to the git
// folder. ok is false when the git folder could not be found.
func configFiles(repo string) (files []string, ok bool) {
	// Not the git folder itself: its time changes whenever git writes the
	// index, as "git status" does.
	dotgit := filepath.Join(repo, ".git")
	info, err := os.Stat(dotgit)
	if err != nil {
		return nil, false
	}
	gitdir := dotgit
	if !info.IsDir() {
		files = append(files, dotgit)
		data, err := os.ReadFile(dotgit)
		if err != nil {
			return nil, false
		}
		line := strings.TrimSpace(strings.SplitN(string(data), "\n", 2)[0])
		if !strings.HasPrefix(line, "gitdir:") {
			return nil, false
		}
		gitdir = strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
		if !filepath.IsAbs(gitdir) {
			gitdir = filepath.Join(repo, gitdir)
		}
	}
	files = append(files, filepath.Join(gitdir, "config"), filepath.Join(gitdir, "config.worktree"), filepath.Join(gitdir, "commondir"))
	if data, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		common := strings.TrimSpace(string(data))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitdir, common)
		}
		files = append(files, filepath.Join(common, "config"))
	}
	return files, true
}

type entry struct {
	stamp stamp
	value string
}

// cache keeps one answer per repository while its stamp does not change.
type cache struct {
	mu sync.Mutex
	m  map[string]entry
}

func (c *cache) get(repo string, st stamp, ask func() string) string {
	c.mu.Lock()
	e, ok := c.m[repo]
	c.mu.Unlock()
	if ok && e.stamp == st {
		return e.value
	}
	v := ask()
	c.mu.Lock()
	if c.m == nil || len(c.m) >= maxCached {
		c.m = map[string]entry{}
	}
	c.m[repo] = entry{stamp: st, value: v}
	c.mu.Unlock()
	return v
}

var (
	toplevels cache
	origins   cache
	hookDirs  cache
)

func repoStamp(repo string) (stamp, bool) {
	files, ok := configFiles(repo)
	if !ok {
		return "", false
	}
	return stampOf(append(files, globalFiles()...)...), true
}

// Toplevel is the root of the work tree of the git repository of dir, as
// "git rev-parse --show-toplevel" gives it; "" outside git.
func Toplevel(dir string) string {
	repo := Repo(dir)
	if repo == "" {
		return ""
	}
	ask := func() string {
		out, err := Run(repo, nil, "rev-parse", "--show-toplevel")
		if err != nil {
			return ""
		}
		// git answers with "/" on Windows too (C:/Users/...): the path
		// goes back in the form of this system, like every other path.
		return filepath.Clean(filepath.FromSlash(strings.TrimSpace(string(out))))
	}
	st, ok := repoStamp(repo)
	if !ok {
		return ask()
	}
	return toplevels.get(repo, st, ask)
}

// Origin is the URL of the remote "origin" of the repository of dir, as
// "git remote get-url origin" gives it; "" without one or outside git.
func Origin(dir string) string {
	repo := Repo(dir)
	if repo == "" {
		return ""
	}
	ask := func() string {
		out, err := Run(repo, nil, "remote", "get-url", "origin")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	st, ok := repoStamp(repo)
	if !ok {
		return ask()
	}
	return origins.get(repo, st, ask)
}

// Hooks is the folder of the hooks of the repository of dir, as "git
// rev-parse --git-path hooks" gives it (core.hooksPath counts); "" outside
// git.
func Hooks(dir string) string {
	repo := Repo(dir)
	if repo == "" {
		return ""
	}
	ask := func() string {
		out, err := Run(repo, nil, "rev-parse", "--git-path", "hooks")
		if err != nil {
			return ""
		}
		p := strings.TrimSpace(string(out))
		if p != "" && !filepath.IsAbs(p) {
			p = filepath.Join(repo, p)
		}
		return p
	}
	st, ok := repoStamp(repo)
	if !ok {
		return ask()
	}
	return hookDirs.get(repo, st, ask)
}

// maxArgs bounds the length of the paths of one call (the command line on
// Windows is limited to 32 767 characters).
const maxArgs = 8000

// State is what git says of files of one repository, by their path relative
// to the root of the work tree.
type State struct {
	Uncommitted map[string]bool
	Ignored     map[string]bool
	Untracked   map[string]bool // not in git at all ("??" in git status)
	asked       map[string]bool // Book: the paths git was asked about
}

// FilesState asks git, at root (the top of a work tree), which of rels (paths
// relative to root) are not committed (any line of "git status") and which
// are ignored ("git check-ignore"): one call of each for all of them. ok is
// false when a call failed; the caller then asks file by file.
func FilesState(root string, rels []string) (State, bool) {
	st := State{Uncommitted: map[string]bool{}, Ignored: map[string]bool{}, Untracked: map[string]bool{}}
	for _, chunk := range chunks(rels) {
		out, err := Run(root, nil, append([]string{"status", "--porcelain", "-z", "-uall", "--"}, chunk...)...)
		if err != nil {
			return st, false
		}
		for _, p := range ParseStatusZ(out) {
			st.Uncommitted[Key(p)] = true
		}
		for _, p := range untracked(out) {
			st.Untracked[Key(p)] = true
		}
	}
	var in bytes.Buffer
	for _, r := range rels {
		in.WriteString(filepath.ToSlash(r))
		in.WriteByte(0)
	}
	if len(rels) > 0 {
		out, err := Run(root, in.Bytes(), "check-ignore", "-z", "--stdin")
		if err != nil {
			// Exit 1: none is ignored.
			if ee, isExit := err.(*exec.ExitError); !isExit || ee.ExitCode() != 1 {
				return st, false
			}
		}
		for _, p := range bytes.Split(out, []byte{0}) {
			if len(p) > 0 {
				st.Ignored[Key(string(p))] = true
			}
		}
	}
	return st, true
}

func chunks(rels []string) [][]string {
	var out [][]string
	var cur []string
	n := 0
	for _, r := range rels {
		if len(cur) > 0 && n+len(r)+1 > maxArgs {
			out = append(out, cur)
			cur, n = nil, 0
		}
		cur = append(cur, r)
		n += len(r) + 1
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// ParseStatusZ returns the paths of the output of "git status --porcelain
// -z": "XY path\0", followed by "origin\0" for a rename or a copy. Both
// paths of a rename count.
func ParseStatusZ(out []byte) []string {
	var paths []string
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		xy := string(f[:2])
		paths = append(paths, string(f[3:]))
		if strings.ContainsAny(xy, "RC") && i+1 < len(fields) && len(fields[i+1]) > 0 {
			i++
			paths = append(paths, string(fields[i]))
		}
	}
	return paths
}

// untracked are the paths of "??" entries of "git status --porcelain -z".
func untracked(out []byte) []string {
	var paths []string
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		xy := string(f[:2])
		if xy == "??" {
			paths = append(paths, string(f[3:]))
		}
		if strings.ContainsAny(xy, "RC") {
			i++
		}
	}
	return paths
}

// Key is how a relative path is looked up in a State: with forward slashes,
// and without case where the file system ignores it (Windows, macOS).
func Key(rel string) string {
	rel = filepath.ToSlash(rel)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		rel = strings.ToLower(rel)
	}
	return rel
}
