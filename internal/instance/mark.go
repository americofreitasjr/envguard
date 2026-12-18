package instance

import (
	"bytes"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// Banner is the strip on top of every page of the test installation
// (doc 06 §23.3), so that its approvals are never taken for the main one's.
const Banner = `<div role="note" style="position:sticky;top:0;z-index:1000;background:#B45309;color:#fff;font:600 13px/1.4 system-ui,-apple-system,'Segoe UI',sans-serif;padding:6px 16px;text-align:center">Versão de teste · EnvGuard RC · use só dados de teste e um repositório de cofre separado; esta instalação não mexe na principal</div>`

var bodyTag = regexp.MustCompile(`(?i)<body[^>]*>`)

// where is the name of this installation ("DEV-2024 · WSL (Ubuntu)"), set by
// the program at start: with Windows and WSL open on the same computer, the
// title tells the windows apart (issue #17).
var where string

// SetWhere sets the installation name shown in the title of every page.
func SetWhere(name string) { where = name }

// MarkHTML puts the installation in the title ("EnvGuard RC · DEV-2024 ·
// WSL (Ubuntu) · Início") and, in the test installation, the banner after
// <body>.
func MarkHTML(page []byte) []byte {
	if !test && where == "" {
		return page
	}
	title := "<title>" + Display()
	if where != "" {
		title += " · " + html.EscapeString(where)
	}
	page = bytes.Replace(page, []byte("<title>EnvGuard"), []byte(title), 1)
	if !test {
		return page
	}
	if loc := bodyTag.FindIndex(page); loc != nil {
		out := make([]byte, 0, len(page)+len(Banner))
		out = append(out, page[:loc[1]]...)
		out = append(out, Banner...)
		return append(out, page[loc[1]:]...)
	}
	return page
}

// Mark wraps the handler of a local page server: HTML responses get
// MarkHTML; everything else (downloads, JSON) passes untouched. In the main
// installation without a name it returns h itself.
func Mark(h http.Handler) http.Handler {
	if !test && where == "" {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mw := &markWriter{ResponseWriter: w}
		h.ServeHTTP(mw, r)
		mw.finish()
	})
}

type markWriter struct {
	http.ResponseWriter
	decided, html bool
	status        int
	buf           bytes.Buffer
}

func (m *markWriter) decide(first []byte) {
	if m.decided {
		return
	}
	m.decided = true
	ct := m.Header().Get("Content-Type")
	if ct == "" && first != nil {
		ct = http.DetectContentType(first)
	}
	m.html = strings.HasPrefix(ct, "text/html") && m.Header().Get("Content-Disposition") == ""
	if !m.html {
		if m.status != 0 {
			m.ResponseWriter.WriteHeader(m.status)
		}
	}
}

func (m *markWriter) WriteHeader(code int) {
	if m.decided {
		if !m.html {
			m.ResponseWriter.WriteHeader(code)
		} else {
			m.status = code
		}
		return
	}
	m.status = code
	if m.Header().Get("Content-Type") != "" || code == http.StatusNoContent || (code >= 300 && code < 400) {
		m.decide(nil)
	}
}

func (m *markWriter) Write(p []byte) (int, error) {
	m.decide(p)
	if m.html {
		return m.buf.Write(p)
	}
	return m.ResponseWriter.Write(p)
}

func (m *markWriter) finish() {
	if !m.decided {
		m.decide(nil)
	}
	if !m.html {
		return
	}
	out := MarkHTML(m.buf.Bytes())
	m.Header().Del("Content-Length")
	m.Header().Set("Content-Length", strconv.Itoa(len(out)))
	if m.status != 0 {
		m.ResponseWriter.WriteHeader(m.status)
	}
	_, _ = m.ResponseWriter.Write(out)
}
