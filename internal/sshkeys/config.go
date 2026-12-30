package sshkeys

import (
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// Suggestion is a server of ~/.ssh/config, to fill the form (§41.3).
type Suggestion struct {
	Name         string
	Addr         string
	Port         int
	User         string
	IdentityFile string // absolute; "" when the file does not name one
	// Jump is the ProxyJump, by the name in the file; Options, without Via,
	// the ports and the interval that EnvGuard accepts (doc 06 §63).
	Jump    string
	Options Options
}

// Config is what is read of ~/.ssh/config: only Host, HostName, Port, User,
// IdentityFile, ProxyJump, LocalForward, DynamicForward and
// ServerAliveInterval. Nothing is run; Include is followed only inside
// ~/.ssh (doc 06 §69.7).
type Config struct {
	blocks []block
	home   string
	files  int // read by Include
	// Opaque: something was left out (Match, or an Include outside ~/.ssh or
	// past the limits); it cannot tell which key a server uses for sure.
	Opaque bool
}

const (
	maxIncludeDepth = 5
	maxIncludeFiles = 50
	maxConfigFile   = 1 << 20
)

type block struct {
	patterns []string // nil: the lines before the first Host
	// within are the Host lines around the Include that brought this block:
	// it counts only for the names that match them all.
	within   [][]string
	opts     map[string]string
	forwards []Forward
}

// ReadConfig reads the config of dir (~/.ssh); a missing file is empty.
func ReadConfig(dir string) *Config {
	data, err := os.ReadFile(filepath.Join(dir, "config"))
	if err != nil {
		data = nil
	}
	return parseConfig(string(data), filepath.Dir(dir))
}

func parseConfig(text, home string) *Config {
	c := &Config{home: home}
	c.parse(text, nil, nil, 0)
	return c
}

// parse reads the text of a file into blocks. patterns is the Host around the
// Include that brought it, and within, the ones around that.
func (c *Config) parse(text string, patterns []string, within [][]string, depth int) {
	open := func(p []string) {
		c.blocks = append(c.blocks, block{patterns: p, within: within, opts: map[string]string{}})
	}
	open(patterns)
	inner := within
	if patterns != nil {
		inner = append(within[:len(within):len(within)], patterns)
	}
	// Host lines of an included file count inside the Host that includes it.
	if depth > 0 {
		within = inner
	}
	skip, now := false, patterns
	for _, line := range strings.Split(text, "\n") {
		key, args := configLine(line)
		switch key {
		case "":
			continue
		case "host":
			skip, now = false, args
			if now == nil {
				now = []string{} // matches nothing
			}
			open(now)
		case "match":
			skip, c.Opaque = true, true
		case "include":
			if skip {
				continue
			}
			around := within
			for _, a := range args {
				c.include(a, now, around, depth+1)
			}
			open(now) // what comes next is of the same Host
		case "localforward":
			// The options of all the blocks add up, as in ssh. A socket or
			// another address than this computer's is left out.
			if !skip && len(args) == 2 {
				local := strings.TrimPrefix(strings.TrimPrefix(args[0], "localhost:"), "127.0.0.1:")
				if f, err := ParseForward(local, args[1]); err == nil {
					b := &c.blocks[len(c.blocks)-1]
					b.forwards = append(b.forwards, f)
				}
			}
		case "hostname", "port", "user", "identityfile", "proxyjump", "dynamicforward", "serveraliveinterval":
			if b := c.blocks[len(c.blocks)-1]; !skip && len(args) > 0 {
				if _, dup := b.opts[key]; !dup {
					b.opts[key] = args[0]
				}
			}
		}
	}
}

// include reads the files of one Include, only inside ~/.ssh. What is not
// read makes the config opaque; a name without files is nothing, as in ssh.
func (c *Config) include(name string, patterns []string, within [][]string, depth int) {
	dir := filepath.Join(c.home, ".ssh")
	if strings.HasPrefix(name, "~/") || strings.HasPrefix(name, `~\`) {
		name = c.home + name[1:]
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	name = filepath.Clean(name)
	if depth > maxIncludeDepth || !inside(dir, name) || strings.Contains(name, "${") || strings.Contains(name, "%") {
		c.Opaque = true
		return
	}
	found, err := filepath.Glob(name)
	if err != nil {
		c.Opaque = true
		return
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return
	}
	for _, f := range found {
		real, err := filepath.EvalSymlinks(f)
		if err != nil || !inside(root, real) || c.files >= maxIncludeFiles {
			c.Opaque = true
			continue
		}
		info, err := os.Stat(real)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigFile {
			c.Opaque = true
			continue
		}
		data, err := os.ReadFile(real)
		if err != nil {
			c.Opaque = true
			continue
		}
		c.files++
		c.parse(string(data), patterns, within, depth)
	}
}

// inside reports whether path is below dir; both clean.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// configLine splits "Key value value", "Key=value" and quoted values.
func configLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), nil
	}
	key, rest := strings.ToLower(line[:i]), strings.TrimLeft(line[i:], " \t")
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "="))
	var args []string
	for rest != "" {
		if rest[0] == '"' {
			v, tail, ok := strings.Cut(rest[1:], `"`)
			if !ok {
				break
			}
			args, rest = append(args, v), strings.TrimLeft(tail, " \t")
			continue
		}
		if rest[0] == '#' {
			break
		}
		n := strings.IndexAny(rest, " \t")
		if n < 0 {
			n = len(rest)
		}
		args, rest = append(args, rest[:n]), strings.TrimLeft(rest[n:], " \t")
	}
	return key, args
}

func (b block) matches(name string) bool {
	return b.around(name) && (b.patterns == nil || matchHost(b.patterns, name))
}

func (b block) around(name string) bool {
	for _, p := range b.within {
		if !matchHost(p, name) {
			return false
		}
	}
	return true
}

func matchHost(patterns []string, name string) bool {
	ok := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		if m, _ := path.Match(strings.ToLower(strings.TrimPrefix(p, "!")), strings.ToLower(name)); m {
			if neg {
				return false
			}
			ok = true
		}
	}
	return ok
}

// Lookup is what the config says of one name: the first value wins, as in ssh.
func (c *Config) Lookup(name string) Suggestion {
	got := map[string]string{}
	var o Options
	for _, b := range c.blocks {
		if !b.matches(name) {
			continue
		}
		o.Forwards = append(o.Forwards, b.forwards...)
		for k, v := range b.opts {
			if _, ok := got[k]; !ok {
				got[k] = v
			}
		}
	}
	s := Suggestion{Name: name, Addr: got["hostname"], Port: 22, User: got["user"]}
	if s.Addr == "" {
		s.Addr = name
	}
	s.Addr = strings.ReplaceAll(s.Addr, "%h", name)
	if p, err := strconv.Atoi(got["port"]); err == nil && p > 0 && p < 65536 {
		s.Port = p
	}
	if f := got["identityfile"]; f != "" && f != "none" {
		f = strings.ReplaceAll(f, "%d", c.home)
		if f == "~" || strings.HasPrefix(f, "~/") || strings.HasPrefix(f, `~\`) {
			f = c.home + f[1:]
		}
		if !filepath.IsAbs(f) {
			f = filepath.Join(c.home, ".ssh", f)
		}
		s.IdentityFile = filepath.Clean(f)
	}
	o.Socks, _ = strconv.Atoi(strings.TrimPrefix(strings.TrimPrefix(got["dynamicforward"], "localhost:"), "127.0.0.1:"))
	o.Alive, _ = strconv.Atoi(got["serveraliveinterval"])
	if checkOptions(o) == nil {
		s.Options = o
	}
	if j := got["proxyjump"]; !strings.EqualFold(j, "none") {
		s.Jump = j[strings.LastIndex(j, ",")+1:] // the last one reaches the server
	}
	return s
}

// Suggestions are the servers named in the config that the form accepts.
func (c *Config) Suggestions() []Suggestion {
	var out []Suggestion
	seen := map[string]bool{}
	for _, b := range c.blocks {
		for _, p := range b.patterns {
			if strings.ContainsAny(p, "*?!") || seen[p] || !b.around(p) {
				continue
			}
			seen[p] = true
			s := c.Lookup(p)
			v := Server{Name: s.Name, Addr: s.Addr, Port: s.Port, User: s.User}
			if v.User == "" {
				v.User = "x" // the person fills it
			}
			if CheckServer(&v) == nil {
				out = append(out, s)
			}
		}
	}
	return out
}

// JumpServer is the server of a ProxyJump: a name of the file or
// user@address:port.
func (c *Config) JumpServer(jump string) Suggestion {
	user, host := "", strings.TrimPrefix(jump, "ssh://")
	if u, h, ok := strings.Cut(host, "@"); ok {
		user, host = u, h
	}
	port := 0
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		port, _ = strconv.Atoi(p)
	}
	s := c.Lookup(host)
	if user != "" {
		s.User = user
	}
	if port > 0 {
		s.Port = port
	}
	return s
}

// defaultNames are the files ssh tries when the config names none.
var defaultNames = map[string]bool{"id_rsa": true, "id_ecdsa": true, "id_ed25519": true, "id_dsa": true}

// GitUses reports whether git may need the key file to reach remote (the
// vault's repository, §41.7). In doubt it says yes.
func (c *Config) GitUses(remote, keyFile string) bool {
	host := SSHHost(remote)
	if host == "" {
		return false
	}
	if c.Opaque {
		return true
	}
	if f := c.Lookup(host).IdentityFile; f != "" {
		return sameFile(f, keyFile)
	}
	return defaultNames[filepath.Base(keyFile)]
}

func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	if err1 == nil && err2 == nil {
		return os.SameFile(x, y)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// SSHHost is the server of a git address by SSH, or "" for the others:
// ssh://user@host:port/path and user@host:path.
func SSHHost(remote string) string {
	for _, p := range []string{"ssh://", "git+ssh://", "ssh+git://"} {
		if rest, ok := strings.CutPrefix(remote, p); ok {
			rest, _, _ = strings.Cut(rest, "/")
			if _, h, ok := strings.Cut(rest, "@"); ok {
				rest = h
			}
			h, _, _ := strings.Cut(rest, ":")
			return h
		}
	}
	if strings.Contains(remote, "://") {
		return ""
	}
	h, _, ok := strings.Cut(remote, ":")
	if !ok || len(h) < 2 || strings.ContainsAny(h, `/\`) { // a local path, or C:\
		return ""
	}
	if _, x, ok := strings.Cut(h, "@"); ok {
		h = x
	}
	return h
}
