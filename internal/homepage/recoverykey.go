package homepage

import (
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Onde guardar e conferir a chave de recuperação (doc 06 §56).

// ErrOtherRecovery and ErrOldRecovery: the key given is a recovery key, but
// not the one of now.
var (
	ErrOtherRecovery    = errors.New("esta chave não é a desta instalação. Ela pode ser da versão de teste ou de outro cofre. Não a apague: ela pode abrir outro cofre")
	ErrOldRecovery      = errors.New("esta é uma chave anterior desta instalação. Ela não abre os arquivos de agora, só as versões antigas do histórico. Procure o arquivo com a data mais nova")
	ErrPreviousRecovery = errors.New("esta é a chave anterior. Ela ainda abre o cofre, até você fechar. Falta conferir a nova: procure o arquivo com a data mais nova")
)

// maxKeyForm bounds the form of Conferir a chave.
const maxKeyForm = 64 << 10

// otherPlace is "Outra pasta…": the folder is chosen in the picker.
const otherPlace = "outra"

// recoveryDir is the folder chosen for the key: one of the places offered, or
// a folder of the picker. "Outra pasta…" answers with the picker.
func (s *Server) recoveryDir(w http.ResponseWriter, r *http.Request, base, picker string) (string, error) {
	dir := r.PostFormValue("lugar")
	switch dir {
	case "":
		return "", nil // Downloads
	case otherPlace:
		http.Redirect(w, r, base+"/configuracao?escolher="+picker+"#seletor", http.StatusSeeOther)
		return "", errAnswered
	}
	if s.RecoveryPlaces != nil {
		for _, p := range s.RecoveryPlaces() {
			if p.Path == dir {
				return dir, nil
			}
		}
	}
	return CheckFolder(dir)
}

// CheckFolder checks a folder chosen in the picker for the recovery key.
func CheckFolder(dir string) (string, error) {
	d, err := pickerDir(dir)
	if err != nil {
		return "", err
	}
	return d, pickerSafe(d)
}

// Folders is a listing of the picker, for the page of the setup.
type Folders struct {
	Dir, Up, Error string
	Crumbs, Dirs   []Folder
	More           int
}

// Folder is a name and its path.
type Folder struct{ Name, Path string }

// Browse lists the folders of dir (the personal one, when empty) with the
// rules of the picker: only names, no hidden folders, no links.
func Browse(dir string) Folders {
	pv := (&Server{}).buildPicker(url.Values{"escolher": {"chave"}, "em": {dir}})
	f := Folders{Dir: pv.Dir, Up: pv.Up, Error: pv.Error, More: pv.More}
	for _, c := range pv.Shortcuts {
		f.Crumbs = append(f.Crumbs, Folder(c))
	}
	for _, d := range pv.Dirs {
		f.Dirs = append(f.Dirs, Folder{d.Name, d.Path})
	}
	return f
}

// checkRecovery is Conferir a chave: a file or the text pasted, read from the
// request as a stream (never through a temporary file) and wiped.
func (s *Server) checkRecovery(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if s.RecoveryCheck == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxKeyForm)
		mr, err := r.MultipartReader()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		part, err := mr.NextPart()
		if err != nil || part.FormName() != "csrf" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		got, _ := io.ReadAll(io.LimitReader(part, 256))
		if len(got) != len(s.csrf) || subtle.ConstantTimeCompare(got, []byte(s.csrf)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		buf := make([]byte, maxKeyForm) // one buffer: nothing is copied while it grows
		defer wipe(buf)
		var text []byte
		for {
			part, err = mr.NextPart()
			if err != nil {
				break
			}
			if n := part.FormName(); n != "arquivo" && n != "chave" {
				continue
			}
			n, rerr := io.ReadFull(part, buf)
			if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
				err = rerr
				break
			}
			if n > 0 {
				text = buf[:n]
				break
			}
		}
		switch {
		case len(text) > 0:
			err = s.RecoveryCheck(text)
		case err != nil && err != io.EOF:
			err = errors.New("o arquivo é grande demais para ser a chave de recuperação")
		default:
			err = errors.New("escolha o arquivo da chave ou cole a chave")
		}
		if err == nil {
			s.redirectAfter(w, r, base, "/configuracao", "Chave conferida: é a que abre os seus segredos. O EnvGuard não guardou a chave.")
			return
		}
		d := s.build(r, base, "/configuracao", time.Time{})
		d.CheckError = sentenceOf(err.Error())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = pageTmpl.Execute(w, d)
	}
}
