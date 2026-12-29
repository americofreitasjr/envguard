package homepage

import (
	"slices"
	"sync"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// pageReads keeps, while a page is drawn, what it already read: the same page
// asked for the projects and the vault dozens of times, and each click took
// over a second on Windows (doc 06 §67). It never outlives the page: every
// page, and every action, starts it again. Only what is shown uses it; what an
// action does and what an approval lists are read by their own code.
type pageReads struct {
	mu    sync.Mutex
	pages int // being drawn now
	gen   int
	seen  map[string]any
}

// begin starts the reads of a page over; the function returned ends them.
func (c *pageReads) begin() func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pages++
	c.gen++
	c.seen = map[string]any{}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.pages--; c.pages == 0 {
			c.seen = nil
		}
	}
}

// forget drops what was read: an action may have changed it.
func (c *pageReads) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	if c.seen != nil {
		c.seen = map[string]any{}
	}
}

// once is read(), or its answer from earlier in the same page.
func once[T any](c *pageReads, key string, read func() T) T {
	c.mu.Lock()
	gen := c.gen
	v, ok := c.seen[key]
	c.mu.Unlock()
	if ok {
		return v.(T)
	}
	out := read()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen != nil && c.gen == gen {
		c.seen[key] = out
	}
	return out
}

// The lists are cloned: the pages fill in and sort their own.

func (s *Server) regView() RegView {
	if s.Registry == nil {
		return RegView{}
	}
	v := once(&s.snap, "projetos", s.Registry)
	v.Projects = slices.Clone(v.Projects)
	return v
}

func (s *Server) organized() []OrganizeFile {
	return slices.Clone(once(&s.snap, "sem projeto", s.Organize))
}

func (s *Server) safeList() []SafeFile {
	return slices.Clone(once(&s.snap, "seguros", s.Safe.List))
}

func (s *Server) sshKeys() SSHView {
	v := once(&s.snap, "ssh", s.SSH.View)
	v.Keys = slices.Clone(v.Keys)
	return v
}

type indexed struct {
	list        []projects.Project
	notes, scan []string
}

func (s *Server) index(st Status, extra string) ([]projects.Project, []string, []string) {
	x := once(&s.snap, "arquivos\n"+extra, func() indexed {
		list, notes, scan := s.buildIndex(st, extra)
		return indexed{list, notes, scan}
	})
	return slices.Clone(x.list), slices.Clone(x.notes), slices.Clone(x.scan)
}
