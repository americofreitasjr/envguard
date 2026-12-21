package install

import (
	"errors"
	"testing"

	"github.com/americofreitasjr/envguard/internal/instance"
)

func TestDetect(t *testing.T) {
	noFile := func(string) ([]byte, error) { return nil, errors.New("não existe") }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		goos string
		env  map[string]string
		proc func(string) ([]byte, error)
		id   string
		name string
		port int
	}{
		{"windows", nil, noFile, "windows", "DEV-2024 · Windows", PortWindows},
		{"linux", map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, noFile, "wsl:Ubuntu", "DEV-2024 · WSL (Ubuntu)", PortWSL},
		{"linux", nil, func(string) ([]byte, error) { return []byte("Linux version 6.1-microsoft-standard-WSL2"), nil }, "wsl:", "DEV-2024 · WSL", PortWSL},
		{"linux", nil, func(string) ([]byte, error) { return []byte("Linux version 6.1-generic"), nil }, "linux", "DEV-2024 · Linux", PortWindows},
		{"darwin", nil, noFile, "darwin", "DEV-2024 · Mac", PortWindows},
	}
	for _, c := range cases {
		i := detect(c.goos, env(c.env), c.proc, "DEV-2024")
		if i.ID != c.id || i.Name() != c.name || i.HomePort() != c.port {
			t.Errorf("%s %v: %q %q %d", c.goos, c.env, i.ID, i.Name(), i.HomePort())
		}
	}
	if (Info{Side: "Linux"}).Name() != "Linux" {
		t.Error("sem nome do computador")
	}
	if (Info{ID: "windows"}).OtherSide() {
		t.Error("o Windows não procura o WSL")
	}
}

// T209: each side has its reserve port, apart from the fixed ones and from
// the other side's.
func TestAltHomePort(t *testing.T) {
	win, wsl := Info{ID: "windows"}, Info{ID: "wsl:Ubuntu", WSL: true}
	if win.AltHomePort() == wsl.AltHomePort() || win.AltHomePort() == win.HomePort() || wsl.AltHomePort() == wsl.HomePort() {
		t.Fatalf("portas reserva: %d %d", win.AltHomePort(), wsl.AltHomePort())
	}
	if w, l := instance.AltPorts(); win.AltHomePort() != w || wsl.AltHomePort() != l {
		t.Fatal("a porta reserva não é a do lado")
	}
}
