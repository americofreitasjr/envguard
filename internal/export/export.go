// Package export serves the export page that follows an approved export request
// (doc 01 §10.8). The user picks the format: a zip encrypted with a passphrase
// (age scrypt, the default) or plain text. The file is built in memory and sent
// once as the HTTP response; nothing is written to disk by the CLI.
package export

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/webui"
)

// Formats recorded in the audit.
const (
	FormatEncrypted = "cifrado"
	FormatPlain     = "texto_puro"
)

// MinPassphrase is the shortest passphrase accepted for the encrypted format.
const MinPassphrase = 10

// ErrCancelled is returned when the user cancels on the export page.
var ErrCancelled = errors.New("cópia cancelada")

// ErrExpired is returned when the page stays open longer than the timeout.
var ErrExpired = errors.New("a cópia expirou sem baixar")

// Item is one decrypted file. Values live only in memory.
type Item struct {
	ZipPath string // path inside the zip, e.g. "api/.env.staging"
	Source  string // the .env.enc it came from (shown on the page)
	Values  []envfile.KV
	// Inherited are the variables that come from other projects and Values
	// does not have (doc 06 §54).
	Inherited []envfile.KV
}

type Session struct {
	Items []Item
	// File, instead of Items, is a secure file (doc 06 §62): its page has no
	// format to choose.
	File *File
	// InheritedFrom names the origins of the inherited variables ("comuns ·
	// dev"); WithInherited says, when Done is called, that the person kept
	// them in the copy. Notes are the origins left out, and why.
	InheritedFrom []string
	WithInherited bool
	Notes         []string
	// Single exports one file without a zip (from the editor).
	Single  bool
	Timeout time.Duration // 0 => 10 minutes
	Now     func() time.Time
	// Done records the export before any byte is sent; an error aborts it.
	Done func(format, filename string) error
	// Back is the home's address when the export started on the home and its
	// approval came in the home's window (doc 06 §27.3): the page has "Voltar
	// à home", a link to it, and canceling goes back there. Fixed by the
	// process, never read from the page.
	Back string
	// scryptWorkFactor overrides the age default (tests only).
	scryptWorkFactor int

	csrf string
	once sync.Once
	done chan error
}

//go:embed export.html
var pageHTML string

var pageTmpl = template.Must(template.New("export").Funcs(webui.Funcs()).Parse(pageHTML))

// CSP of the export page: only the script of the webui package, by its hash
// (the "baixar" behavior, achado 59 da bateria de QA).
var CSP = webui.CSP()

//go:embed file.html
var fileHTML string

var fileTmpl = template.Must(template.New("file").Funcs(webui.Funcs()).Parse(fileHTML))

// FormatFile is the download of a secure file, as it was sent.
const FormatFile = "arquivo"

// File is a secure file to download once, as it is (doc 06 §62).
type File struct {
	Name, Size string
	Data       []byte
}

type fileRow struct {
	ZipPath, Source string
	Count           int
}

type pageData struct {
	FileName, FileSize string
	Back               string
	Base               string
	Csrf               string
	Files              []fileRow
	Single             bool
	Error              string
	Plain              bool // plain text selected when the page is shown again after an error
	Min                int
	// Inherited counts the inherited variables, From names their origins;
	// NoInherited: the person had unchecked them before an error.
	Inherited   int
	From        string
	NoInherited bool
	Notes       []string
	// Generated is the passphrase made by the server for "Gerar senha"
	// without script (doc 06 §33.3): only in this one response.
	Generated string
}

// passAlphabet is Crockford's base32 in lower case: 32 symbols, 5 bits each,
// without i, l, o and u.
const passAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// GeneratePassphrase makes a passphrase of 100 bits from crypto/rand, in
// groups: "k7m2q-9xw4f-…" (doc 06 §33.3).
func GeneratePassphrase() (string, error) {
	var b [20]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	out := make([]byte, 0, 23)
	for i, c := range b {
		if i > 0 && i%5 == 0 {
			out = append(out, '-')
		}
		out = append(out, passAlphabet[c&31])
	}
	clear(b[:])
	return string(out), nil
}

func (s *Session) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Session) finish(err error) { s.once.Do(func() { s.done <- err }) }

// Continue implements release.Continuation.
func (s *Session) Continue(ctx context.Context, _ *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
	if len(s.Items) == 0 && s.File == nil {
		return "", nil, errors.New("nada para baixar")
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	s.csrf = hex.EncodeToString(b)
	s.done = make(chan error, 1)
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	var mu sync.Mutex
	closed := false
	downloaded, at := "", ""
	timer := time.AfterFunc(timeout, func() {
		// Closed first, like the editor (QA achado 56): a download that
		// arrives while the server is still up is neither served nor
		// recorded after the terminal said the export expired.
		mu.Lock()
		closed = true
		mu.Unlock()
		s.finish(ErrExpired)
	})
	go func() {
		<-ctx.Done()
		mu.Lock()
		ok := downloaded != ""
		mu.Unlock()
		if ok {
			s.finish(nil) // already exported and recorded
			return
		}
		s.finish(ctx.Err())
	}()
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if closed && downloaded != "" {
				// The page does not change after the download (no script):
				// reloading it, or clicking Baixar or Cancelar again,
				// confirms the download, with "Voltar ao EnvGuard" in the home's
				// window (achado A13 do manual; QA achados 58 e 59). A new
				// Baixar or Cancelar gets the same page with 410 Gone.
				status := http.StatusOK
				if r.Method != http.MethodGet {
					status = http.StatusGone
				}
				s.renderDone(w, base, downloaded, at, status)
				return
			}
			if closed {
				http.Error(w, "cópia encerrada", http.StatusGone)
				return
			}
			h(w, r)
		}
	}
	mount("", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.render(w, base, "", false, http.StatusOK)
	}))
	mount("/baixar", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		format := r.PostFormValue("formato")
		s.WithInherited = r.PostFormValue("herdadas") == "sim"
		var data []byte
		var name string
		var err error
		if s.File != nil {
			format = FormatFile
		}
		switch format {
		case FormatFile:
			data, name = s.File.Data, s.File.Name
		case FormatEncrypted:
			pw, pw2 := r.PostFormValue("senha"), r.PostFormValue("senha2")
			switch {
			case len([]rune(pw)) < MinPassphrase:
				s.render(w, base, "A senha precisa ter pelo menos 10 caracteres.", false, http.StatusBadRequest)
				return
			case pw != pw2:
				s.render(w, base, "As duas senhas não são iguais.", false, http.StatusBadRequest)
				return
			}
			data, name, err = s.encrypted(pw)
		case FormatPlain:
			if r.PostFormValue("entendo") != "sim" {
				s.render(w, base, "Para baixar em texto puro, marque a confirmação do alerta.", true, http.StatusBadRequest)
				return
			}
			data, name, err = s.plain()
		default:
			s.render(w, base, "Escolha o formato.", false, http.StatusBadRequest)
			return
		}
		if err == nil && s.Done != nil {
			err = s.Done(format, name)
		}
		closed = true
		timer.Stop()
		if err != nil {
			http.Error(w, "Não foi possível baixar a cópia: "+err.Error(), http.StatusInternalServerError)
			s.finish(err)
			return
		}
		h := w.Header()
		h.Set("Content-Type", contentType(name))
		h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
		if s.File != nil { // any type and any name: never opened in the window
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		}
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		if s.File != nil {
			clear(s.File.Data)
		}
		downloaded, at = name, time.Now().Format("15:04")
		// The export ends with the download, also in the home's window
		// (doc 06 §29.9): the home's operation ends now, and "Voltar à
		// home" is a link to the home, which needs no page of this server.
		s.finish(nil)
	}))
	// Gerar senha without script (doc 06 §33.3): the server makes it and
	// answers the page with it, once; it is not kept, logged or audited.
	mount("/gerar-senha", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		pw, err := GeneratePassphrase()
		if err != nil {
			s.render(w, base, "Não foi possível gerar a senha; escreva uma.", false, http.StatusInternalServerError)
			return
		}
		s.WithInherited = r.PostFormValue("herdadas") == "sim"
		s.renderWith(w, base, pageData{Generated: pw, NoInherited: !s.WithInherited}, http.StatusOK)
	}))
	mount("/cancelar", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		closed = true
		timer.Stop()
		s.writeEnd(w, "Cópia cancelada. Nada foi baixado.")
		s.finish(ErrCancelled)
	}))
	return base, s.done, nil
}

var doneTmpl = template.Must(template.New("done").Funcs(webui.Funcs()).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>EnvGuard · Arquivo baixado</title>` + appwindow.HeadTags + `
<style>
{{egStyle}}
.card { max-width:520px; margin:72px auto; padding:32px; text-align:center; box-shadow:var(--shadow-lg); }
h1 { font-size:18px; margin-bottom:6px; } p { color:var(--muted); margin:0 0 16px; }
@media (max-width:560px) { .card { margin:16px; padding:24px 16px; } }
</style></head><body><div class="card"><h1>{{.Name}} foi baixado às {{.At}}</h1>
<p>{{if .File}}Foi para a pasta Downloads, aberto, como qualquer arquivo. Apague depois de usar.{{else}}Ele está em Downloads e não pode ser baixado de novo.{{end}}{{if not .Back}} Pode fechar esta janela.{{end}}</p>
{{if .Back}}<a class="btn primary" href="{{.Back}}">Voltar ao EnvGuard</a>{{end}}
</div></body></html>`))

// renderDone is the page after the download, for a reload or another click.
func (s *Session) renderDone(w http.ResponseWriter, base, name, at string, status int) {
	w.Header().Set("Content-Security-Policy", CSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = doneTmpl.Execute(w, struct {
		Name, At, Back, Base, Csrf string
		File                       bool
	}{name, at, s.Back, base, s.csrf, s.File != nil})
}

var endTmpl = template.Must(template.New("end").Funcs(webui.Funcs()).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">{{if .Back}}<meta http-equiv="refresh" content="1;url={{.Back}}">{{end}}<title>EnvGuard · Cópia dos segredos</title>` + appwindow.HeadTags + `
<style>
{{egStyle}}
.card { max-width:520px; margin:72px auto; padding:32px; text-align:center; box-shadow:var(--shadow-lg); }
h1 { font-size:18px; margin-bottom:6px; } p { color:var(--muted); margin:0; } .back { margin-top:14px; } .back a { color:var(--primary); }
@media (max-width:560px) { .card { margin:16px; padding:24px 16px; } }
</style></head><body><div class="card"><h1>{{.Text}}</h1>
{{if .Back}}<p class="back">Voltando ao EnvGuard… <a href="{{.Back}}">Voltar ao EnvGuard</a></p>{{else}}<p>Pode fechar esta janela.</p>{{end}}
</div></body></html>`))

// writeEnd is the page after the export, in the look of the other pages
// (doc 06 §27.2; achado 29 da QA): "Pode fechar esta janela" or, in the
// home's window, back to the home by itself (meta refresh, not a form
// submission, so the form-action of the CSP does not apply) with the link.
func (s *Session) writeEnd(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = endTmpl.Execute(w, struct{ Text, Back string }{text, s.Back})
}

func (s *Session) checkPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return false
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	got := r.PostFormValue("csrf")
	if len(got) != len(s.csrf) || subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return false
	}
	return true
}

func (s *Session) render(w http.ResponseWriter, base, errMsg string, plain bool, status int) {
	s.renderWith(w, base, pageData{Error: errMsg, Plain: plain, NoInherited: errMsg != "" && !s.WithInherited}, status)
}

func (s *Session) renderWith(w http.ResponseWriter, base string, d pageData, status int) {
	d.Back, d.Base, d.Csrf, d.Single, d.Min = s.Back, base, s.csrf, s.Single, MinPassphrase
	tmpl := pageTmpl
	if s.File != nil {
		d.FileName, d.FileSize, tmpl = s.File.Name, s.File.Size, fileTmpl
	}
	for _, it := range s.Items {
		d.Files = append(d.Files, fileRow{ZipPath: it.ZipPath, Source: it.Source, Count: len(it.Values)})
		d.Inherited += len(it.Inherited)
	}
	d.From, d.Notes = strings.Join(s.InheritedFrom, ", "), s.Notes
	w.Header().Set("Content-Security-Policy", CSP)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = tmpl.Execute(w, d)
}

// values are the variables of it that go in the copy.
func (s *Session) values(it Item) []envfile.KV {
	if !s.WithInherited {
		return it.Values
	}
	return append(slices.Clone(it.Values), it.Inherited...)
}

// payload is the plain content: one dotenv for Single, otherwise a zip.
func (s *Session) payload() ([]byte, error) {
	if s.Single {
		return envfile.FormatPlain(s.values(s.Items[0])), nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]bool{}
	mod := s.now()
	for _, it := range s.Items {
		name := uniqueName(it.ZipPath, used)
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod})
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(envfile.FormatPlain(s.values(it))); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Session) baseName() string {
	if s.Single {
		return SingleName(s.Items[0].ZipPath)
	}
	return "envguard-export-" + s.now().Format("20060102-1504") + ".zip"
}

// SingleName is the name of a one-file export without its extension (doc
// 06 §33.2): "<projeto>.<nome do arquivo>", e.g. "loja-api/.env.prd" ->
// "loja-api.env.prd" and "A organizar/.env.dev" -> "A-organizar.env.dev";
// never a bare ".env". Only letters, digits, ".", "-" and "_" are kept.
func SingleName(zipPath string) string {
	p := path.Clean(strings.ReplaceAll(zipPath, "\\", "/"))
	proj, file := "", path.Base(p)
	if i := strings.Index(p, "/"); i > 0 {
		proj = p[:i]
	}
	proj = strings.Trim(safeName(proj), ".-")
	if proj == "" {
		proj = "projeto"
	}
	file = safeName(file)
	if !strings.HasPrefix(file, ".") {
		file = "." + file
	}
	return proj + file
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		}
		return '-'
	}, s)
}

func (s *Session) plain() ([]byte, string, error) {
	data, err := s.payload()
	if err != nil {
		return nil, "", err
	}
	name := s.baseName()
	if s.Single {
		name += ".txt"
	}
	return data, name, nil
}

func (s *Session) encrypted(passphrase string) ([]byte, string, error) {
	data, err := s.payload()
	if err != nil {
		return nil, "", err
	}
	rcp, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, "", err
	}
	if s.scryptWorkFactor > 0 {
		rcp.SetWorkFactor(s.scryptWorkFactor)
	}
	var out bytes.Buffer
	wc, err := age.Encrypt(&out, rcp)
	if err != nil {
		return nil, "", err
	}
	if _, err := wc.Write(data); err != nil {
		return nil, "", err
	}
	if err := wc.Close(); err != nil {
		return nil, "", err
	}
	return out.Bytes(), s.baseName() + ".age", nil
}

// uniqueName keeps zip entries distinct when two projects share a name.
func uniqueName(name string, used map[string]bool) string {
	name = path.Clean(strings.TrimLeft(strings.ReplaceAll(name, "\\", "/"), "/"))
	if name == "." || strings.HasPrefix(name, "..") {
		name = "arquivo.env"
	}
	cand := name
	for i := 2; used[cand]; i++ {
		dir, file := path.Split(name)
		cand = strings.TrimSuffix(dir, "/") + "-" + strconv.Itoa(i) + "/" + file
		if dir == "" {
			cand = strconv.Itoa(i) + "-" + file
		}
	}
	used[cand] = true
	return cand
}

func contentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".zip"):
		return "application/zip"
	case strings.HasSuffix(name, ".txt"):
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}
