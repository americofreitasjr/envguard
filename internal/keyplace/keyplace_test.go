package keyplace

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/install"
)

func mk(t *testing.T, parts ...string) string {
	t.Helper()
	d := filepath.Join(parts...)
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func names(ps []Place) (out []string) {
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// T327 (doc 06 §56): só aparece o que o computador tem; o pendrive vem
// primeiro, recomendado; sem pendrive, nada sincronizado é recomendado.
func TestT327Places(t *testing.T) {
	home, drive, g := t.TempDir(), t.TempDir(), t.TempDir()
	s := System{OS: "windows", Home: home, Env: func(string) string { return "" }}
	if got := s.Places(); len(got) != 1 || got[0].Path != home || got[0].Recommended {
		t.Fatalf("sem nada: %+v", got)
	}
	down, one, my := mk(t, home, "Downloads"), mk(t, home, "OneDrive"), mk(t, g, "Meu Drive")
	s.Fixed = func() []string { return []string{g} }
	s.Env = func(k string) string {
		if k == "OneDrive" || k == "OneDriveConsumer" {
			return one
		}
		return ""
	}
	got := s.Places()
	if len(got) != 3 || got[0].Path != my || got[1].Path != one || got[2].Path != down {
		t.Fatalf("nuvens: %+v", got)
	}
	for _, p := range got {
		if p.Recommended {
			t.Fatalf("recomendou %s", p.Name)
		}
	}
	s.Drives = func() []Place { return []Place{{Name: "Pendrive KINGSTON (E:)", Path: drive}} }
	got = s.Places()
	if got[0].Path != drive || !got[0].Recommended || got[0].Kind != Removable {
		t.Fatalf("pendrive: %+v", got[0])
	}
	for p, want := range map[string]Kind{filepath.Join(drive, "a.txt"): Removable, filepath.Join(one, "x", "a.txt"): Cloud, filepath.Join(down, "a.txt"): Local, one + "-outra": Local} {
		if k := s.KindOf(p); k != want {
			t.Errorf("%s: %s, want %s", p, k, want)
		}
	}
	// A place that is not there is not offered.
	s.Env = func(string) string { return filepath.Join(home, "sumiu") }
	if n := names(s.Places()); slices.Contains(n, "sumiu") {
		t.Fatalf("ofereceu pasta que não existe: %v", n)
	}
}

// T333 (doc 06 §56): o WSL sozinho oferece e procura nas pastas do Windows; o
// ligado pelo Windows as deixa para ele.
func TestT333WSL(t *testing.T) {
	home, win := t.TempDir(), t.TempDir()
	desk, one := mk(t, win, "Desktop"), mk(t, win, "OneDrive")
	docs := mk(t, one, "Documentos")
	asked := 0
	s := System{OS: "linux", Home: home, Env: func(string) string { return "" }, Profile: func() string { asked++; return win }}
	p := s.Places()
	if p[0].Path != desk || p[0].Kind != Windows || !p[0].Recommended || p[1].Path != one {
		t.Fatalf("lugares: %+v", p)
	}
	if got := s.Search(); !slices.Contains(got, docs) || !slices.Contains(got, filepath.Join(win, "Downloads")) || !slices.Contains(got, home) {
		t.Fatalf("procura: %v", got)
	}
	if k := s.KindOf(filepath.Join(win, "x.txt")); k != Windows {
		t.Fatalf("tipo: %s", k)
	}
	asked = 0
	for _, d := range s.OnlyHere().Search() {
		if strings.HasPrefix(d, win) {
			t.Fatalf("o WSL ligado olhou %s", d)
		}
	}
	if asked != 0 {
		t.Fatal("o WSL ligado perguntou a pasta ao Windows")
	}
}

// T328 (doc 06 §56): o nome diz a versão, o computador, o lado, a data e a
// hora; nunca o de um arquivo que existe; os nomes antigos continuam valendo.
func TestT328Name(t *testing.T) {
	at := time.Date(2026, 12, 28, 10, 16, 0, 0, time.Local)
	for _, c := range []struct {
		i    install.Info
		test bool
		want string
	}{
		{install.Info{ID: "windows", Host: "NOTE-ANA"}, false, "recuperacao-envguard-release-NOTE-ANA-windows-2026-12-28-1016.txt"},
		{install.Info{ID: "windows", Host: "NOTE-ANA"}, true, "recuperacao-envguard-rc-NOTE-ANA-windows-2026-12-28-1016.txt"},
		{install.Info{ID: "wsl:Ubuntu-24.04", Host: "NOTE-ANA"}, false, "recuperacao-envguard-release-NOTE-ANA-wsl-ubuntu-24-04-2026-12-28-1016.txt"},
		{install.Info{ID: "darwin", Host: "mac da Ana.local"}, false, "recuperacao-envguard-release-mac-da-Ana-local-mac-2026-12-28-1016.txt"},
		{install.Info{ID: "linux", Host: "../é/"}, false, "recuperacao-envguard-release-computador-linux-2026-12-28-1016.txt"},
	} {
		if got := Name(c.i, c.test, at); got != c.want || !IsName(got) {
			t.Errorf("%s, want %s", got, c.want)
		}
	}
	for n, want := range map[string]bool{"recuperacao-envguard.txt": true, "recuperacao-envguard-2.txt": true, "recuperacao-envguard-rc-wsl.txt": true, "notas.txt": false} {
		if IsName(n) != want {
			t.Errorf("IsName(%s) = %v", n, !want)
		}
	}
	dir := t.TempDir()
	a, err := NewFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(a, nil, 0o600)
	b, err := NewFile(dir)
	if err != nil || a == b || !IsName(filepath.Base(b)) {
		t.Fatalf("%s e %s: %v", a, b, err)
	}
	if g := Glob(dir); len(g) != 1 || g[0] != a {
		t.Fatalf("Glob: %v", g)
	}
	if Glob(filepath.Join(dir, "não há")) != nil {
		t.Fatal("pasta que não existe")
	}
}

// Com outra pasta pessoal (testes, ambiente isolado), as unidades e as nuvens
// da conta não são olhadas.
func TestCurrentIsolated(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	s := Current()
	if s.Home != os.Getenv("HOME") || s.Drives != nil || s.Fixed != nil || s.Profile != nil {
		t.Fatalf("%+v", s)
	}
}
