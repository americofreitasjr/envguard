// Package keyplace knows where a recovery key file can be kept and how it is
// named (doc 06 §56): the pendrives, the folders of Google Drive and OneDrive
// and, in the WSL, the folders of Windows. It never reads a key.
package keyplace

import (
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/notify"
)

// Kind says what a place means for the key left there.
type Kind string

const (
	Removable Kind = "pendrive"
	Cloud     Kind = "nuvem"
	Windows   Kind = "windows" // a folder of Windows, seen from the WSL
	Local     Kind = "local"
)

// Place is a folder offered for the key.
type Place struct {
	Kind        Kind
	Name, Path  string
	Text        string
	Recommended bool
}

// System is what the machine has; tests make their own.
type System struct {
	OS   string
	Home string
	// Drives are the removable volumes: name and root.
	Drives func() []Place
	// Fixed are the other drives, only to find the one of Google Drive.
	Fixed func() []string
	Env   func(string) string
	// Profile is the folder of the current Windows user, in the WSL; "".
	Profile func() string
}

// windowsProfile asks Windows for the folder of its user once, in the
// background: a Windows that does not answer never holds the page.
var windowsProfile struct {
	sync.Once
	done chan struct{}
	dir  string
}

const profileWait = 2 * time.Second

func askProfile() string {
	w := &windowsProfile
	w.Do(func() {
		w.done = make(chan struct{})
		go func() {
			defer close(w.done)
			if p, err := notify.WindowsUserProfile(); err == nil && filepath.IsAbs(p) {
				w.dir = p
			}
		}()
	})
	select {
	case <-w.done:
		return w.dir
	case <-time.After(profileWait):
		return ""
	}
}

// Current is this machine. With another home folder than the account's
// (tests, an isolated environment), only that folder counts: the drives and
// the cloud folders of the account are not looked at.
func Current() System {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	s := System{OS: runtime.GOOS, Home: home, Env: func(string) string { return "" }}
	if home == "" || flag.Lookup("test.v") != nil {
		return s
	}
	if u, err := user.Current(); err != nil || !sameFolder(u.HomeDir, home) {
		return s
	}
	s.Env, s.Drives, s.Fixed = os.Getenv, removable, fixed
	if install.Current().WSL {
		s.Profile = askProfile
	}
	return s
}

func sameFolder(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// clouds are the folders of Google Drive and OneDrive that exist here.
func (s System) clouds() []Place {
	var out []Place
	seen := map[string]bool{}
	add := func(name, p string) {
		if p == "" || !filepath.IsAbs(p) || seen[strings.ToLower(filepath.Clean(p))] || !isDir(p) {
			return
		}
		seen[strings.ToLower(filepath.Clean(p))] = true
		out = append(out, Place{Kind: Cloud, Name: name, Path: filepath.Clean(p),
			Text: "A pasta também abre neste computador. Prefira uma que fique trancada."})
	}
	if s.Fixed != nil {
		for _, root := range s.Fixed() {
			for _, my := range []string{"Meu Drive", "My Drive"} {
				add("Google Drive ("+strings.TrimRight(root, `\/`)+")", filepath.Join(root, my))
			}
		}
	}
	for _, home := range []string{s.Home, s.profile()} {
		if home == "" {
			continue
		}
		for _, n := range []string{"Google Drive", "GoogleDrive"} {
			add("Google Drive", filepath.Join(home, n))
		}
		if s.OS == "darwin" {
			m, _ := filepath.Glob(filepath.Join(home, "Library", "CloudStorage", "GoogleDrive-*", "M* Drive"))
			for _, p := range m {
				add("Google Drive", p)
			}
			m, _ = filepath.Glob(filepath.Join(home, "Library", "CloudStorage", "OneDrive-*"))
			for _, p := range m {
				add("OneDrive", p)
			}
		}
	}
	for _, k := range []string{"OneDriveConsumer", "OneDriveCommercial", "OneDrive"} {
		add(oneDriveName(s.Env(k)), s.Env(k))
	}
	for _, home := range []string{s.Home, s.profile()} {
		if home == "" {
			continue
		}
		m, _ := filepath.Glob(filepath.Join(home, "OneDrive*"))
		for _, p := range m {
			add(oneDriveName(p), p)
		}
	}
	return out
}

// oneDriveName is "OneDrive" or the name of the account's folder.
func oneDriveName(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if n := p[strings.LastIndex(p, "/")+1:]; strings.HasPrefix(n, "OneDrive") {
		return n
	}
	return "OneDrive"
}

func (s System) profile() string {
	if s.Profile == nil {
		return ""
	}
	return s.Profile()
}

func (s System) drives() []Place {
	if s.Drives == nil {
		return nil
	}
	var out []Place
	for _, d := range s.Drives() {
		d.Kind, d.Text = Removable, "Fica fora do computador quando você tirar."
		out = append(out, d)
	}
	return out
}

// OnlyHere is s without the folders of Windows: the WSL that follows the
// Windows leaves them to it (doc 06 §56).
func (s System) OnlyHere() System {
	s.Profile = nil
	return s
}

// Places are the folders offered for a new key, the recommended one first.
func (s System) Places() []Place {
	out := s.drives()
	if p := s.profile(); p != "" {
		for _, n := range desktops {
			if d := filepath.Join(p, n); isDir(d) {
				out = append(out, Place{Kind: Windows, Name: "Área de Trabalho do Windows", Path: d,
					Text: "De lá, leve para um pendrive ou gerenciador de senhas."})
				break
			}
		}
	}
	out = append(out, s.clouds()...)
	if d := s.Downloads(); d != "" {
		out = append(out, Place{Kind: Local, Name: "Downloads", Path: d, Text: "Fica neste computador até você levar para outro lugar."})
	}
	if len(out) > 0 && (out[0].Kind == Removable || out[0].Kind == Windows) {
		out[0].Recommended = true
	}
	return out
}

// Downloads is the folder of Downloads, or the personal one without it.
func (s System) Downloads() string {
	if s.Home == "" {
		return ""
	}
	if d := filepath.Join(s.Home, "Downloads"); isDir(d) {
		return d
	}
	return s.Home
}

var (
	desktops  = []string{"Desktop", "Área de Trabalho"}
	documents = []string{"Documents", "Documentos"}
	vaults    = []string{"Personal Vault", "Cofre Pessoal"}
)

// Search are the folders where a recovery key left behind is looked for:
// Downloads, the personal folder, the desktop, the documents and the same
// ones of the cloud folders; in the WSL, also those of Windows.
func (s System) Search() []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, home := range []string{s.Home, s.profile()} {
		if home == "" {
			continue
		}
		add(filepath.Join(home, "Downloads"))
		add(home)
		for _, n := range append(append([]string{}, desktops...), documents...) {
			add(filepath.Join(home, n))
		}
	}
	for _, c := range s.clouds() {
		add(c.Path)
		for _, list := range [][]string{desktops, documents, vaults} {
			for _, n := range list {
				add(filepath.Join(c.Path, n))
			}
		}
	}
	return out
}

// KindOf says what kind of place the file (or folder) p is in.
func (s System) KindOf(p string) Kind {
	for _, list := range [][]Place{s.drives(), s.clouds()} {
		for _, d := range list {
			if within(p, d.Path) {
				return d.Kind
			}
		}
	}
	if w := s.profile(); w != "" && within(p, w) {
		return Windows
	}
	return Local
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// prefix starts the name of every recovery key file, of every version.
const prefix = "recuperacao-envguard"

// IsName: recuperacao-envguard.txt (until v0.6.0-rc.2) and the names of now.
func IsName(name string) bool {
	ok, _ := filepath.Match(prefix+"*.txt", name)
	return ok
}

// Glob matches the recovery key files of dir.
func Glob(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if IsName(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// Name is the file name of a key made now by this installation: release or
// rc, the computer, the side, the date and the time.
func Name(i install.Info, test bool, now time.Time) string {
	kind := "release"
	if test {
		kind = "rc"
	}
	host := plain(i.Host)
	if host == "" {
		host = "computador"
	}
	return strings.Join([]string{prefix, kind, host, strings.ToLower(plain(strings.ReplaceAll(i.ID, "darwin", "mac"))), now.Format("2006-01-02-1504")}, "-") + ".txt"
}

// plain keeps letters, digits and hyphens, at most 40.
func plain(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && (r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// NewFile is a free path in dir for a key made now. It never names a file
// that exists.
func NewFile(dir string) (string, error) {
	name := strings.TrimSuffix(Name(install.Current(), instance.Test(), time.Now()), ".txt")
	for i := 1; i < 100; i++ {
		n := name + ".txt"
		if i > 1 {
			n = fmt.Sprintf("%s-%d.txt", name, i)
		}
		p := filepath.Join(dir, n)
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p, nil
		} else if err != nil {
			return "", fmt.Errorf("a pasta %s não abre", dir)
		}
	}
	return "", fmt.Errorf("não foi possível escolher um nome para a chave de recuperação em %s", dir)
}
