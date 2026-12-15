// Package homepage serves envguard home: a local, read-only page with the device
// state, the index of projects, the audit log, recovery and configuration.
// 127.0.0.1, random path, GET only, Host checked, no scripts. It never decrypts:
// actions that need a release are shown as the command to run.
package homepage

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/logpage"
	"github.com/americofreitasjr/envguard/internal/projects"
)

//go:embed homepage.html
var pageHTML string

var pageTmpl = template.Must(template.New("home").Funcs(template.FuncMap{
	"join": strings.Join,
}).Parse(pageHTML))

// Status is the device state shown on the page. It never carries secrets.
type Status struct {
	Configured        bool
	Error             string // why the device could not be loaded, if it exists
	Method            string // "app autenticador" or "login Google"
	TOTP              bool
	Emails            []string
	Window            string // e.g. "a cada solicitação", "15 min"
	DeviceRecipient   string
	RecoveryRecipient string
	DevicePath        string
}

type Server struct {
	AuditPath   string
	Status      func() Status
	Scan        []string // folders from --scan, walked on every index build
	OpenBrowser func(url string) error
	Out         io.Writer
	Timeout     time.Duration // default 30 minutes
	Summary     func(ev audit.Event) string
}

type nav struct {
	Key, Label, URL string
}

type row struct {
	projects.Project
	Warn     []string
	Last     string
	EditCmd  string
	Selected bool
}

type pageData struct {
	Page    string
	Title   string
	Base    string
	Nav     []nav
	Expires string
	Status  Status

	// Início
	Projects    int
	Files       int
	WithWarning int
	PlainEnv    int
	VerifyOK    bool
	VerifyMsg   string
	LastEvent   string

	// Projetos
	Rows    []row
	Query   string
	Filter  string
	Folder  string
	Scanned []string
	Notes   []string
	Total   int

	// Recuperação
	MissingRecovery int
	MissingDevice   int
}

// Run serves the page until ctx ends or the timeout passes.
func (s *Server) Run(ctx context.Context) error {
	out := s.Out
	if out == nil {
		out = os.Stderr
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	token, err := randomHex(32)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host := l.Addr().String()
	base := "/h/" + token
	url := "http://" + host + base
	expires := time.Now().Add(timeout)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		logpage.SetHeaders(w)
		w.WriteHeader(http.StatusNotFound)
	})
	logSrv := &logpage.Server{Path: s.AuditPath, Summary: s.Summary, HomeURL: base}
	mux.HandleFunc(base+"/auditoria", logSrv.Handler(host, base+"/auditoria"))
	for _, p := range []string{"", "/projetos", "/recuperacao", "/configuracao"} {
		page := p
		mux.HandleFunc(base+page, func(w http.ResponseWriter, r *http.Request) {
			logpage.SetHeaders(w)
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if r.Host != host { // DNS rebinding
				w.WriteHeader(http.StatusForbidden)
				return
			}
			d := s.build(r, base, page, expires)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = pageTmpl.Execute(w, d)
		})
	}

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(l) }()
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(c)
		cancel()
	}()

	fmt.Fprintf(out, "EnvGuard: home no navegador: %s\n", url)
	fmt.Fprintf(out, "A página fica disponível por %s; Ctrl+C encerra antes.\n", timeout.Round(time.Minute))
	if s.OpenBrowser != nil {
		if err := s.OpenBrowser(url); err != nil {
			fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(timeout):
	}
	return nil
}

func (s *Server) status() Status {
	if s.Status == nil {
		return Status{}
	}
	return s.Status()
}

func (s *Server) index(st Status, extra string) ([]projects.Project, []string, []string) {
	scan := append([]string(nil), s.Scan...)
	if extra != "" {
		scan = append(scan, extra)
	}
	list, notes := projects.Build(projects.Options{
		AuditPath:         s.AuditPath,
		Scan:              scan,
		DeviceRecipient:   st.DeviceRecipient,
		RecoveryRecipient: st.RecoveryRecipient,
	})
	return list, notes, scan
}

func (s *Server) build(r *http.Request, base, page string, expires time.Time) pageData {
	st := s.status()
	d := pageData{
		Base:    base,
		Status:  st,
		Expires: expires.Format("15:04"),
		Nav: []nav{
			{"inicio", "Início", base},
			{"projetos", "Projetos", base + "/projetos"},
			{"auditoria", "Auditoria", base + "/auditoria"},
			{"recuperacao", "Recuperação e recipients", base + "/recuperacao"},
			{"configuracao", "Configuração", base + "/configuracao"},
		},
	}
	switch page {
	case "":
		d.Page, d.Title = "inicio", "Início"
		list, notes, _ := s.index(st, "")
		d.Notes = notes
		s.summarize(&d, list)
		if count, err := audit.Verify(s.AuditPath); err != nil {
			if os.IsNotExist(err) {
				d.VerifyOK, d.VerifyMsg = true, "Sem eventos ainda"
			} else {
				d.VerifyMsg = "Cadeia quebrada: " + err.Error()
			}
		} else {
			d.VerifyOK = true
			d.VerifyMsg = fmt.Sprintf("Cadeia íntegra: %d eventos", count)
		}
		if events, err := audit.ReadAll(s.AuditPath); err == nil && len(events) > 0 {
			ev := events[len(events)-1]
			d.LastEvent = ev.Time.Local().Format("02/01 15:04") + " · " + ev.Type
			if s.Summary != nil {
				if sum := s.Summary(ev); sum != "" {
					d.LastEvent += " · " + sum
				}
			}
		}
	case "/projetos":
		d.Page, d.Title = "projetos", "Projetos"
		q := r.URL.Query()
		d.Query = strings.TrimSpace(q.Get("q"))
		d.Filter = q.Get("filtro")
		d.Folder = strings.TrimSpace(q.Get("pasta"))
		list, notes, scanned := s.index(st, d.Folder)
		d.Notes, d.Scanned, d.Total = notes, scanned, len(list)
		s.summarize(&d, list)
		for _, p := range list {
			rw := toRow(p)
			if d.Filter == "aviso" && len(rw.Warn) == 0 {
				continue
			}
			if d.Query != "" && !matches(p, d.Query) {
				continue
			}
			d.Rows = append(d.Rows, rw)
		}
	case "/recuperacao":
		d.Page, d.Title = "recuperacao", "Recuperação e recipients"
		list, notes, _ := s.index(st, "")
		d.Notes = notes
		s.summarize(&d, list)
		for _, p := range list {
			if p.Missing || p.Problem != "" {
				continue
			}
			if st.RecoveryRecipient != "" && !p.Recovery {
				d.MissingRecovery++
			}
			if st.DeviceRecipient != "" && !p.Device {
				d.MissingDevice++
			}
			d.Rows = append(d.Rows, toRow(p))
		}
	case "/configuracao":
		d.Page, d.Title = "configuracao", "Configuração"
	}
	return d
}

func (s *Server) summarize(d *pageData, list []projects.Project) {
	roots := map[string]bool{}
	for _, p := range list {
		if !p.Missing {
			roots[p.Root] = true
			d.Files++
		}
		if len(p.Warnings()) > 0 {
			d.WithWarning++
		}
		if p.PlainEnv {
			d.PlainEnv++
		}
	}
	d.Projects = len(roots)
}

func toRow(p projects.Project) row {
	rw := row{Project: p, Warn: p.Warnings()}
	if !p.LastTime.IsZero() {
		rw.Last = p.LastTime.Local().Format("02/01 15:04")
		if p.LastOp != "" {
			rw.Last += " · " + p.LastOp
		}
	}
	if !p.Missing && p.Problem == "" {
		rw.EditCmd = "cd " + shellQuote(p.Root) + " && envguard edit " + shellQuote(filepath.ToSlash(p.Rel))
	}
	return rw
}

func matches(p projects.Project, q string) bool {
	q = strings.ToLower(q)
	for _, s := range []string{p.Name, p.Rel, p.Root, p.Remote} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	for _, v := range p.Vars {
		if strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}

// shellQuote quotes a path for a POSIX shell only when needed.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r == '/' || r == '.' || r == '_' || r == '-' || r == ':' || r == '\\' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func randomHex(chars int) (string, error) {
	b := make([]byte, chars/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
