// Package homepage serves envguard home: a local, read-only page with the device
// state, the index of projects, the audit log, recovery and configuration.
// 127.0.0.1, random path, Host checked, no scripts. It never decrypts: editing and
// exporting start a request of their own, approved in a new tab like any other.
package homepage

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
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
	"sync"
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
	// Export and Edit run in the background and open their own approval tab;
	// they return when the operation ends. Nil hides the action.
	Export func(files []string)
	Edit   func(file string)

	csrf    string
	expires time.Time
	mu      sync.Mutex
	busy    bool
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

	Csrf      string
	CanExport bool
	CanEdit   bool
	Notice    string
	Error     string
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
	if s.csrf, err = randomHex(64); err != nil {
		return err
	}
	url := "http://" + host + base
	s.expires = time.Now().Add(timeout)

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
			d := s.build(r, base, page, time.Time{})
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = pageTmpl.Execute(w, d)
		})
	}

	mux.HandleFunc(base+"/exportar", s.action(host, base, func(r *http.Request) (string, error) {
		if s.Export == nil {
			return "", errNotFound
		}
		files, err := validFiles(r.PostForm["f"])
		if err != nil {
			return "", err
		}
		return "A aprovação da exportação abriu numa nova aba. O formato (cifrado com senha ou texto puro) é escolhido depois de aprovar.", s.start(func() { s.Export(files) })
	}))
	mux.HandleFunc(base+"/editar", s.action(host, base, func(r *http.Request) (string, error) {
		if s.Edit == nil {
			return "", errNotFound
		}
		files, err := validFiles([]string{r.PostFormValue("editar")})
		if err != nil {
			return "", err
		}
		return "A aprovação da edição abriu numa nova aba.", s.start(func() { s.Edit(files[0]) })
	}))

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(l) }()
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(c)
		cancel()
		_ = l.Close() // Serve may not have started yet; then Shutdown leaves l open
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

var errNotFound = fmt.Errorf("ação indisponível")

// errBusy is shown when another action is still waiting for its approval.
var errBusy = fmt.Errorf("outra operação ainda está aberta; conclua ou negue a aprovação dela antes")

// start runs fn in the background, one action at a time.
func (s *Server) start(fn func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return errBusy
	}
	s.busy = true
	go func() {
		defer func() {
			s.mu.Lock()
			s.busy = false
			s.mu.Unlock()
		}()
		fn()
	}()
	return nil
}

// action handles a POST from the index: Host, anti-CSRF, then fn. The answer is the
// index again, with a notice or an error.
func (s *Server) action(host, base string, fn func(r *http.Request) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		logpage.SetHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		got := r.PostFormValue("csrf")
		if len(got) != len(s.csrf) || subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		msg, err := fn(r)
		if err == errNotFound {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		d := s.build(r, base, "/projetos", time.Time{})
		status := http.StatusOK
		if err != nil {
			d.Error, status = err.Error(), http.StatusBadRequest
		} else {
			d.Notice = msg
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_ = pageTmpl.Execute(w, d)
	}
}

// validFiles accepts only absolute paths of existing regular .env.enc files.
func validFiles(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, f := range in {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if !filepath.IsAbs(f) || !projects.IsEncName(filepath.Base(f)) {
			return nil, fmt.Errorf("arquivo inválido: %s", f)
		}
		f = filepath.Clean(f)
		info, err := os.Lstat(f)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("arquivo não encontrado ou não é um arquivo comum: %s", f)
		}
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("marque pelo menos um arquivo")
	}
	if len(out) > 200 {
		return nil, fmt.Errorf("no máximo 200 arquivos por exportação")
	}
	return out, nil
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
		Base:      base,
		Status:    st,
		Expires:   s.expires.Format("15:04"),
		Csrf:      s.csrf,
		CanExport: s.Export != nil && st.Configured,
		CanEdit:   s.Edit != nil && st.Configured,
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
