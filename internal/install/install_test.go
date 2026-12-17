package install

import (
	"errors"
	"testing"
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
