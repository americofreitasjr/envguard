// Package testinv holds the invariants checked by every test of the CLI, the
// home and the approval page: no canary value of a secret in an output, in
// the audit, in a leftover file or in an HTTP response (CLAUDE.md, G3). Only
// tests import it.
package testinv

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// Canary matches the fictitious secret values the tests use.
var Canary = regexp.MustCompile(`ENVGUARD_CANARY\w*|EGCAN-[\w-]+|FICTICIO_canario_\w*`)

// IsPlainEnvName reports whether name is a plain-text .env (not .enc): such a
// file is a test's input, never something EnvGuard writes.
func IsPlainEnvName(name string) bool {
	return (name == ".env" || strings.HasPrefix(name, ".env.")) && !strings.HasSuffix(name, ".enc")
}

// ScanFiles looks for canary values in the files under root. Plain .env
// files, the paths in skip and git objects (compressed) are left out.
func ScanFiles(root string, skip map[string]bool) []string {
	var errs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == "objects" && filepath.Base(filepath.Dir(p)) == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || IsPlainEnvName(d.Name()) || skip[p] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 8<<20 {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if m := Canary.Find(data); m != nil {
			errs = append(errs, fmt.Sprintf("valor canário %q gravado em %s", m, p))
		}
		return nil
	})
	return errs
}

// IsDownload reports whether resp is a file the user asked to download (the
// export, doc 01 §10.8): the only response allowed to carry values.
func IsDownload(resp *http.Response) bool {
	return strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Disposition")), "attachment")
}

// Transport wraps the HTTP client of the tests and records every response
// that carries a canary value, unless Allow says it is one of the exceptions.
type Transport struct {
	Base  http.RoundTripper
	Allow func(req *http.Request, resp *http.Response, body []byte) bool

	mu         sync.Mutex
	violations []string
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Base.RoundTrip(req)
	if err != nil || resp.Body == nil {
		return resp, err
	}
	body, rerr := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if rerr != nil {
		return resp, nil
	}
	if m := Canary.Find(body); m != nil && !IsDownload(resp) && (t.Allow == nil || !t.Allow(req, resp, body)) {
		t.mu.Lock()
		t.violations = append(t.violations, fmt.Sprintf("%s %s: resposta com o valor canário %q", req.Method, req.URL.Path, m))
		t.mu.Unlock()
	}
	return resp, nil
}

// Take returns the violations recorded since the last call.
func (t *Transport) Take() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.violations
	t.violations = nil
	return v
}

// Install puts a Transport in front of http.DefaultTransport, which every
// client of the tests without its own transport uses.
func Install(allow func(*http.Request, *http.Response, []byte) bool) *Transport {
	t := &Transport{Base: http.DefaultTransport, Allow: allow}
	http.DefaultTransport = t
	return t
}

// Main runs the tests with the HTTP invariant on and fails the package if any
// response carried a canary value. Use it in TestMain.
func Main(m *testing.M, allow func(*http.Request, *http.Response, []byte) bool) int {
	tr := Install(allow)
	home := SnapshotHome()
	code := m.Run()
	if v := home.Changed(); len(v) > 0 {
		fmt.Fprintln(os.Stderr, "FALHA do invariante: a suíte mexeu na pasta pessoal real (issue #30):")
		for _, s := range v {
			fmt.Fprintln(os.Stderr, "  "+s)
		}
		if code == 0 {
			code = 1
		}
	}
	if v := tr.Take(); len(v) > 0 {
		fmt.Fprintln(os.Stderr, "FALHA do invariante: valores canário em respostas HTTP:")
		for _, s := range v {
			fmt.Fprintln(os.Stderr, "  "+s)
		}
		if code == 0 {
			code = 1
		}
	}
	return code
}

// HomeFiles are the files of the real personal folder that no test may
// change (issue #30): the shell's start files.
var HomeFiles = []string{".bashrc", ".zshrc", ".profile", ".bash_profile", ".bash_aliases"}

// HomeSnapshot is the hash of each of HomeFiles, taken before the tests.
type HomeSnapshot struct {
	dir  string
	sums map[string]string
}

// SnapshotHome reads HomeFiles in the real personal folder: the one of the
// system account (os/user), never $HOME, which tests change.
func SnapshotHome() HomeSnapshot {
	s := HomeSnapshot{sums: map[string]string{}}
	u, err := user.Current()
	if err != nil || u.HomeDir == "" {
		return s
	}
	s.dir = u.HomeDir
	for _, n := range HomeFiles {
		s.sums[n] = fileSum(filepath.Join(s.dir, n))
	}
	return s
}

// Changed lists the files of the snapshot that changed, appeared or went.
func (s HomeSnapshot) Changed() []string {
	var out []string
	for _, n := range HomeFiles {
		if s.dir == "" {
			break
		}
		if got := fileSum(filepath.Join(s.dir, n)); got != s.sums[n] {
			out = append(out, filepath.Join(s.dir, n)+" mudou durante os testes")
		}
	}
	return out
}

func fileSum(p string) string {
	data, err := os.ReadFile(p)
	if err != nil {
		return "ausente"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
