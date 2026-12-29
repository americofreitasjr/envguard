// Package safefiles keeps files of any type in the vault, encrypted (doc 06
// §62). Each one is a protected file like the others, with a single value: the
// keys, the recovery and the access of the vault hold for it as they are. The
// content never goes to a command, the editor or a page: it is only downloaded.
package safefiles

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

const (
	// Dir is the folder of the vault with the secure files.
	Dir = "seguros"
	// MaxSize is the limit of one file.
	MaxSize = 10 << 20
	// MaxEnc is the limit of the encrypted file: base64, the age headers of
	// every key and the lines of the header.
	MaxEnc = MaxSize*4/3 + 1<<20

	varName  = "ARQUIVO"
	marker   = "envguard-arquivo:v1:"
	metaLine = "# envguard:arquivo "
	maxHead  = 256 << 10
	maxName  = 120
)

var idRegex = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Meta is what is visible of a secure file. It is not signed, like the names of
// the variables.
type Meta struct {
	Name string `json:"nome"`
	Size int64  `json:"tamanho"`
	Sent string `json:"enviado"` // AAAA-MM-DD
}

// File is a secure file of the vault.
type File struct {
	ID, Path string
	Meta
	Recipients []string
}

// EncFile is the path of the file inside the vault, with slashes.
func EncFile(id string) string { return Dir + "/" + id + ".env.enc" }

// IDOf is the id of a path inside the vault, "" when it is not a secure file.
func IDOf(rel string) string {
	id := strings.TrimSuffix(path.Base(rel), ".env.enc")
	if path.Dir(rel) != Dir || !idRegex.MatchString(id) || rel != EncFile(id) {
		return ""
	}
	return id
}

// InDir says whether a file is in the folder of the secure files, by the name
// of its folder alone: it only widens the limit of what is read.
func InDir(file string) bool { return filepath.Base(filepath.Dir(file)) == Dir }

// IsSecret says whether a decrypted value is the content of a secure file.
func IsSecret(value string) bool { return strings.HasPrefix(value, marker) }

// CleanName is the name kept and offered in the download: the last part of
// what was sent, without control or invisible characters nor the ones that a
// system refuses.
func CleanName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	for len(name) > maxName {
		r := []rune(name)
		ext := path.Ext(name)
		if base := strings.TrimSuffix(name, ext); len(ext) < 16 && base != "" {
			b := []rune(base)
			name = string(b[:len(b)-1]) + ext
			continue
		}
		name = string(r[:len(r)-1])
	}
	name = strings.Trim(name, " ")
	if strings.Trim(name, ".") == "" {
		return ""
	}
	return strings.TrimRight(name, ". ")
}

// Seal encrypts data as the file id. The id goes inside, so the content of one
// file does not pass for another's.
func Seal(id string, m Meta, data []byte, keys []string, to []age.Recipient) ([]byte, error) {
	if len(data) > MaxSize {
		return nil, ErrTooBig
	}
	plain := make([]byte, 0, len(marker)+len(id)+1+len(data))
	plain = append(append(append(plain, marker...), id...), '\n')
	plain = append(plain, data...)
	defer clear(plain)
	v, err := envfile.EncryptValue(string(plain), to)
	if err != nil {
		return nil, err
	}
	f := &envfile.File{Recipients: keys, Lines: []envfile.Line{{IsVar: true, Key: varName, Value: v, Encrypted: true}}}
	if err := setMeta(f, m); err != nil {
		return nil, err
	}
	return f.MarshalEnc(), nil
}

// ErrTooBig is the refusal of a file over the limit.
var ErrTooBig = fmt.Errorf("passa do limite de %d MB", MaxSize>>20)

// Open is the content of the file id. The caller wipes it.
func Open(f *envfile.File, id string, key age.Identity) ([]byte, error) {
	vars := f.Vars()
	if len(vars) != 1 || vars[0].Key != varName || !vars[0].Encrypted {
		return nil, errChanged
	}
	v, err := envfile.DecryptValue(vars[0].Value, key)
	if err != nil {
		return nil, errors.New("este computador não abre este arquivo")
	}
	data, ok := strings.CutPrefix(v, marker+id+"\n")
	if !ok || len(data) > MaxSize {
		return nil, errChanged
	}
	return []byte(data), nil
}

var errChanged = errors.New("este arquivo do cofre foi alterado fora do EnvGuard; nada foi baixado")

func setMeta(f *envfile.File, m Meta) error {
	m.Name = CleanName(m.Name)
	if m.Name == "" {
		return errors.New("escreva o nome do arquivo")
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	lines := []envfile.Line{{Raw: metaLine + string(b)}}
	for _, l := range f.Lines {
		if l.IsVar || !strings.HasPrefix(l.Raw, metaLine) {
			lines = append(lines, l)
		}
	}
	f.Lines = lines
	return nil
}

// Rename changes the visible name, without opening the content.
func Rename(data []byte, name string) ([]byte, error) {
	f, err := envfile.ParseEnc(data)
	if err != nil {
		return nil, err
	}
	m := metaOf(f)
	m.Name = name
	if err := setMeta(f, m); err != nil {
		return nil, err
	}
	return f.MarshalEnc(), nil
}

func metaOf(f *envfile.File) Meta {
	var m Meta
	for _, l := range f.Lines {
		if s, ok := strings.CutPrefix(l.Raw, metaLine); ok && !l.IsVar {
			_ = json.Unmarshal([]byte(s), &m)
			break
		}
	}
	if m.Name = CleanName(m.Name); m.Name == "" {
		m.Name = "sem nome"
	}
	if len(m.Sent) != len("2006-01-02") {
		m.Sent = ""
	}
	m.Size = max(m.Size, 0)
	return m
}

// Head reads the keys and the visible data of a file, without its content.
func Head(file string) (*envfile.File, Meta, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, Meta{}, err
	}
	defer f.Close()
	var head bytes.Buffer
	r := bufio.NewReader(io.LimitReader(f, maxHead))
	for {
		line, err := r.ReadSlice('\n')
		if len(line) == 0 || line[0] != '#' || err != nil && !errors.Is(err, io.EOF) {
			break // the content starts here
		}
		head.Write(line)
		if err != nil {
			break
		}
	}
	enc, err := envfile.ParseEnc(head.Bytes())
	if err != nil {
		return nil, Meta{}, err
	}
	return enc, metaOf(enc), nil
}

// List are the secure files of the vault, by name.
func List(vaultDir string) []File {
	entries, err := os.ReadDir(filepath.Join(vaultDir, Dir))
	if err != nil {
		return nil
	}
	var out []File
	for _, e := range entries {
		if f, err := Load(vaultDir, IDOf(Dir+"/"+e.Name())); err == nil {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b File) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

// Load is one secure file of the vault.
func Load(vaultDir, id string) (File, error) {
	if !idRegex.MatchString(id) {
		return File{}, errGone
	}
	p := filepath.Join(vaultDir, filepath.FromSlash(EncFile(id)))
	if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
		return File{}, errGone
	}
	enc, m, err := Head(p)
	if err != nil {
		return File{}, err
	}
	return File{ID: id, Path: p, Meta: m, Recipients: enc.Recipients}, nil
}

var errGone = errors.New("este arquivo não está mais no cofre")
