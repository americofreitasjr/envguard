package homepage

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/americofreitasjr/envguard/internal/safefiles"
)

// Apagar o original depois do envio (doc 06 §31.5, R27, decision 68). The
// browser does not tell where a sent file was; the home keeps only the hash
// (SHA-256) and the size of each file stored and, on the Feito screen, looks
// for a file of the same name in Downloads: a regular file (never a link) of
// the same size, read again into memory (up to 256 KB, or the limit of an exported file,
// doc 06 §33.4), compared by the hash
// and wiped. Apagar checks the hash again before deleting, and the audit
// records only the path. Deleting does not overwrite the disk.

// original is what stays of a file stored: its name, size and hash.
type original struct {
	name string
	size int64
	sum  [32]byte
	gone bool // deleted already
}

// originalView is a file found in Downloads with the same content.
type originalView struct {
	I    int    // index among the originals of the upload
	Name string // the file's name
	Dir  string // the folder where it is: "Downloads"
	Path string
}

// originalName is the name looked for: the last component of the name sent,
// without "..", separators or a drive; "" when none is left.
func originalName(name string) string {
	// A drive or stream marker (c:dev.env, dev.env:x) is refused before the
	// name is cleaned: on Windows filepath.Base would drop the drive.
	if strings.Contains(name, ":") {
		return ""
	}
	name = cleanName(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\:`) {
		return ""
	}
	return name
}

// downloadDirs are the folders where originals are looked for.
func (s *Server) downloadDirs() []string {
	if s.Downloads != nil {
		return s.Downloads()
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(h, "Downloads")}
}

// sameContent says whether path is a regular file, not a link, of size and
// hash sum. The content is read only into memory and wiped.
func sameContent(path string, size int64, sum [32]byte) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size || size > max(maxExportAge, safefiles.MaxSize) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	// The file opened is the one checked: not swapped for a link meanwhile.
	if st, err := f.Stat(); err != nil || !os.SameFile(info, st) {
		return false
	}
	// One buffer of the exact size, wiped after: no copies left by growth.
	buf := make([]byte, size)
	defer wipe(buf)
	if _, err := io.ReadFull(f, buf); err != nil {
		return false
	}
	var one [1]byte
	if n, _ := f.Read(one[:]); n != 0 {
		wipe(one[:])
		return false // grew since the Lstat
	}
	got := sha256.Sum256(buf)
	ok := subtle.ConstantTimeCompare(got[:], sum[:]) == 1
	wipe(got[:])
	return ok
}

// findOriginals lists the originals still in Downloads with the same content.
func (s *Server) findOriginals(list []original) []originalView {
	var out []originalView
	dirs := s.downloadDirs()
	for i, o := range list {
		name := originalName(o.name)
		if o.gone || name == "" {
			continue
		}
		for _, d := range dirs {
			p := filepath.Join(d, name)
			if sameContent(p, o.size, o.sum) {
				out = append(out, originalView{I: i, Name: name, Dir: filepath.Base(d), Path: p})
				break
			}
		}
	}
	return out
}

var errOriginalGone = errors.New("o arquivo não está mais em Downloads com o mesmo conteúdo; nada foi apagado")

// removeOriginal is Apagar on the Feito screen: the hash is checked again
// before deleting; the audit records only the path.
func (s *Server) removeOriginal(r *http.Request) (string, error) {
	if !s.canUpload(s.status()) {
		return "", errNotFound
	}
	id := r.URL.Query().Get("envio")
	p := s.claim(id)
	if p == nil {
		return "", errUploadGone
	}
	put := func() {
		left := false
		for _, o := range p.originals {
			left = left || !o.gone
		}
		if left {
			s.put(p)
		} else {
			p.wipe()
		}
	}
	defer put()
	i, err := strconv.Atoi(r.PostFormValue("i"))
	if p.done == nil || err != nil || i < 0 || i >= len(p.originals) || p.originals[i].gone {
		return "", errOriginalGone
	}
	o := p.originals[i]
	found := s.findOriginals([]original{o})
	if len(found) == 0 {
		return "", errOriginalGone
	}
	path := found[0].Path
	if err := os.Remove(path); err != nil {
		return "", errors.New("não foi possível apagar " + found[0].Name + " de " + found[0].Dir)
	}
	p.originals[i].gone = true
	msg := found[0].Name + " foi apagado de " + found[0].Dir + "."
	if s.OriginalRemoved != nil {
		if err := s.OriginalRemoved(path); err != nil {
			return "", errors.New(found[0].Name + " foi apagado de " + found[0].Dir + ", mas a auditoria não registrou: " + err.Error())
		}
	}
	return msg, nil
}
