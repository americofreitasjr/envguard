// Package editor serves the visual .env.enc editor in the approval tab, after a
// valid grant. Values live only in memory and in the browser page while it is open.
package editor

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/release"
)

// ErrCancelled is returned when the user cancels the edit.
var ErrCancelled = errors.New("edição cancelada")

// ErrExpired is returned when the editor stays open longer than the timeout.
var ErrExpired = errors.New("edição expirou sem salvar")

// NewRows is the number of empty rows offered for new variables.
const NewRows = 3

// Changes lists variable names only; never values.
type Changes struct {
	Added, Changed, Removed []string
}

func (c Changes) Empty() bool { return len(c.Added)+len(c.Changed)+len(c.Removed) == 0 }

type Session struct {
	FileLabel string
	File      *envfile.File     // parsed approved content
	Values    map[string]string // decrypted values, by name
	Recips    []age.Recipient
	Timeout   time.Duration // 0 => 10 minutes
	// Save receives the new .env.enc content; it must check the file was not changed meanwhile.
	Save func(data []byte, ch Changes) error

	csrf string
	once sync.Once
	done chan error
}

//go:embed editor.html
var pageHTML string

var pageTmpl = template.Must(template.New("editor").Parse(pageHTML))

type row struct {
	Index int
	Key   string
	Value string
	Show  bool
}

type pageData struct {
	FileLabel string
	Rows      []row
	NewRows   []int
	Csrf      string
	Base      string
	Error     string
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Session) finish(err error) {
	s.once.Do(func() { s.done <- err })
}

// Continue implements release.Continuation.
func (s *Session) Continue(ctx context.Context, _ *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
	csrf, err := randomHex(32)
	if err != nil {
		return "", nil, err
	}
	s.csrf = csrf
	s.done = make(chan error, 1)
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	timer := time.AfterFunc(timeout, func() { s.finish(ErrExpired) })
	go func() {
		<-ctx.Done()
		s.finish(ctx.Err())
	}()

	var mu sync.Mutex
	closed := false
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if closed {
				http.Error(w, "edição encerrada", http.StatusGone)
				return
			}
			h(w, r)
		}
	}
	closeWith := func(w http.ResponseWriter, title, msg string, err error) {
		closed = true
		timer.Stop()
		writeResult(w, title, msg)
		s.finish(err)
	}

	mount("", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		s.render(w, base, r.URL.Query().Get("show"), "", http.StatusOK)
	}))
	mount("/save", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		data, ch, err := s.apply(r)
		if err != nil {
			s.render(w, base, "", err.Error(), http.StatusBadRequest)
			return
		}
		if ch.Empty() {
			closeWith(w, "Nada alterado", "Nenhuma alteração. Pode fechar esta aba.", nil)
			return
		}
		if err := s.Save(data, ch); err != nil {
			closeWith(w, "Erro", "Não foi salvo: "+err.Error(), err)
			return
		}
		closeWith(w, "Salvo", "Alterações salvas no "+s.FileLabel+". Pode fechar esta aba.", nil)
	}))
	mount("/cancel", guard(func(w http.ResponseWriter, r *http.Request) {
		if !s.checkPost(w, r) {
			return
		}
		closeWith(w, "Cancelado", "Edição cancelada. Nada foi alterado.", ErrCancelled)
	}))
	return base, s.done, nil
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

func (s *Session) render(w http.ResponseWriter, base, show, errMsg string, status int) {
	data := pageData{FileLabel: s.FileLabel, Csrf: s.csrf, Base: base, Error: errMsg}
	for i, l := range s.File.Vars() {
		data.Rows = append(data.Rows, row{Index: i, Key: l.Key, Value: s.Values[l.Key], Show: show != "" && show == l.Key})
	}
	for j := 0; j < NewRows; j++ {
		data.NewRows = append(data.NewRows, j)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = pageTmpl.Execute(w, data)
}

// apply builds the new file from the form. Unchanged values keep their ciphertext.
func (s *Session) apply(r *http.Request) ([]byte, Changes, error) {
	f := &envfile.File{Recipients: s.File.Recipients, Lines: append([]envfile.Line(nil), s.File.Lines...)}
	var ch Changes
	present := map[string]bool{}
	vars := s.File.Vars()
	for i, l := range vars {
		idx := strconv.Itoa(i)
		if r.PostFormValue("o"+idx) != l.Key {
			return nil, ch, errors.New("formulário inconsistente; recarregue a página")
		}
		if r.PostFormValue("d"+idx) != "" {
			f.Delete(l.Key)
			ch.Removed = append(ch.Removed, l.Key)
			continue
		}
		key := strings.TrimSpace(r.PostFormValue("k" + idx))
		val := r.PostFormValue("v" + idx)
		if key != l.Key {
			if key == "" {
				return nil, ch, fmt.Errorf("o nome da variável %s não pode ficar vazio (marque remover)", l.Key)
			}
			f.Delete(l.Key)
			if err := f.Set(key, val, s.Recips); err != nil {
				return nil, ch, err
			}
			ch.Removed = append(ch.Removed, l.Key)
			ch.Added = append(ch.Added, key)
			present[key] = true
			continue
		}
		present[key] = true
		if val != s.Values[l.Key] {
			if err := f.Set(key, val, s.Recips); err != nil {
				return nil, ch, err
			}
			ch.Changed = append(ch.Changed, key)
		}
	}
	for j := 0; j < NewRows; j++ {
		idx := strconv.Itoa(j)
		key := strings.TrimSpace(r.PostFormValue("nk" + idx))
		if key == "" {
			continue
		}
		if present[key] {
			return nil, ch, fmt.Errorf("a variável %s já existe", key)
		}
		if err := f.Set(key, r.PostFormValue("nv"+idx), s.Recips); err != nil {
			return nil, ch, err
		}
		present[key] = true
		ch.Added = append(ch.Added, key)
	}
	// A renamed key may collide with another existing key.
	seen := map[string]int{}
	for _, l := range f.Vars() {
		seen[l.Key]++
	}
	for k, n := range seen {
		if n > 1 {
			return nil, ch, fmt.Errorf("a variável %s aparece mais de uma vez", k)
		}
	}
	sort.Strings(ch.Added)
	sort.Strings(ch.Changed)
	sort.Strings(ch.Removed)
	return f.MarshalEnc(), ch, nil
}

func writeResult(w http.ResponseWriter, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "<!doctype html><html lang=\"pt-BR\"><head><meta charset=\"utf-8\"><title>%s</title></head><body><h2>%s</h2><p>%s</p></body></html>",
		template.HTMLEscapeString(title), template.HTMLEscapeString(title), template.HTMLEscapeString(msg))
}
