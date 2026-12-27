package homepage

import (
	"encoding/json"
	"net/http"

	"github.com/americofreitasjr/envguard/internal/webui"
)

// The notice of a new version (doc 06 §51).

// pageCSP is the common CSP plus connect-src 'self': the pages of the home ask
// the home itself, and nobody else, whether a new version was found (the
// "versao-nova" behavior of internal/webui).
var pageCSP = webui.CSP() + "; connect-src 'self'"

// newVersion is the mark on the menu and the notice on top of the pages.
type newVersion struct {
	Current, Latest string
	CanInstall      bool
	Show            bool // the notice; the mark shows whenever there is a Latest
}

// newVersion returns nil when there is nothing to look for or the search is
// off in Configuração.
func (s *Server) newVersion() *newVersion {
	if s.Update == nil {
		return nil
	}
	u := s.Update()
	if !u.CheckOnOpen {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// One thing at a time: not over an open operation.
	return &newVersion{Current: u.Current, Latest: u.Latest, CanInstall: u.CanInstall,
		Show: u.Latest != "" && u.Latest != s.versionLater && s.cur == nil}
}

func (s *Server) newVersionRoutes(mux *http.ServeMux, host, base string) {
	mux.HandleFunc(base+"/atualizacao/aviso", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host { // DNS rebinding
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var out struct {
			Version string `json:"versao"`
			Show    bool   `json:"aviso"`
		}
		if v := s.newVersion(); v != nil {
			out.Version, out.Show = v.Latest, v.Show
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(out)
	})
	// Agora não: in memory only, for the version the person saw.
	mux.HandleFunc(base+"/atualizacao/agora-nao", func(w http.ResponseWriter, r *http.Request) {
		page := r.PostFormValue("pagina")
		if !containsString(homePages, page) {
			page = ""
		}
		s.action(host, base, page, func(r *http.Request) (string, error) {
			if s.Update == nil {
				return "", errNotFound
			}
			s.mu.Lock()
			s.versionLater = r.PostFormValue("versao")
			s.mu.Unlock()
			return "", nil
		})(w, r)
	})
}
