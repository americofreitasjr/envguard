package vault

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Defaults maps a folder of this computer to the name of the protected file
// that run and edit use there without a tag (doc 06 §22.2, §22.3). It is
// configuration of this computer, not a secret: no value, no key. It never goes
// to the vault. With ligacoes.json, the second exception to "no new state"
// (doc 05, C7).
type Defaults map[string]string

// DefaultsPath is the defaults file next to the audit log.
func DefaultsPath(auditPath string) string {
	return filepath.Join(filepath.Dir(auditPath), "padroes.json")
}

// ValidDefaultName accepts only the base name of a protected file.
func ValidDefaultName(name string) bool {
	return name != "" && name == filepath.Base(name) && !strings.ContainsAny(name, `/\`) &&
		strings.HasSuffix(name, ".enc") && len(name) <= 128 && name != ".enc"
}

// LoadDefaults reads the defaults file; a missing file is an empty map.
// Entries that are not an absolute folder and a file name are dropped.
func LoadDefaults(path string) (Defaults, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults{}, nil
	}
	if err != nil {
		return nil, err
	}
	d := Defaults{}
	if err := jsonUnmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("%s inválido: %w", path, err)
	}
	for dir, name := range d {
		if !filepath.IsAbs(dir) || !ValidDefaultName(name) {
			delete(d, dir)
		}
	}
	return d, nil
}

// Save writes the defaults file atomically, readable only by the user.
func (d Defaults) Save(path string) error {
	data, err := jsonMarshal(d)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Get returns the default file name of dir, comparing folders after resolving
// links (and ignoring case on Windows); "" when none is marked.
func (d Defaults) Get(dir string) string {
	if dir == "" {
		return ""
	}
	if name, ok := d[filepath.Clean(dir)]; ok {
		return name
	}
	c := canon(dir)
	for k, name := range d {
		if canon(k) == c {
			return name
		}
	}
	return ""
}

// Set marks name as the default of dir and returns the name marked before
// ("" if none). The key is the folder with its links resolved.
func (d Defaults) Set(dir, name string) string {
	old := d.Get(dir)
	c := canon(dir)
	for k := range d {
		if canon(k) == c {
			delete(d, k)
		}
	}
	d[realPath(dir)] = name
	return old
}

// SameFolder reports whether a and b are the same folder, after resolving
// links (and ignoring case on Windows).
func SameFolder(a, b string) bool {
	return a != "" && b != "" && canon(a) == canon(b)
}
