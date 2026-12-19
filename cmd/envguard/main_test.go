package main

import (
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// T120: the release builds envguardw.exe for Windows amd64 and arm64 as an
// application without a terminal (-H windowsgui), marked as the window mode,
// with the same name pattern as the other files, in SHA256SUMS and in the
// provenance attestation.
func TestT120ReleaseBuildsWindowExe(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		`if [ "$os" = windows ]; then`,
		`-ldflags "-s -w -H windowsgui -X main.windowMode=1 -X main.version=${version} $oauth"`,
		`-o "dist/envguardw-${os}-${arch}${ext}" ./cmd/envguard`,
		`sha256sum envguard-* envguardw-* `,
		"dist/envguardw-*",
		"for target in linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64; do",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("release.yml sem %q", want)
		}
	}
}

// T120: with the flags of the release, the Windows binary is a GUI
// application (no console window); without them, a console one.
func TestT120WindowsSubsystem(t *testing.T) {
	if testing.Short() {
		t.Skip("compila para Windows")
	}
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go fora do PATH")
	}
	dir := t.TempDir()
	build := func(name, ldflags string) uint16 {
		out := filepath.Join(dir, name)
		cmd := exec.Command(gobin, "build", "-trimpath", "-ldflags", ldflags, "-o", out, ".")
		cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, msg)
		}
		f, err := pe.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		h, ok := f.OptionalHeader.(*pe.OptionalHeader64)
		if !ok {
			t.Fatal("cabeçalho PE inesperado")
		}
		return h.Subsystem
	}
	if got := build("envguardw.exe", "-s -w -H windowsgui -X main.windowMode=1"); got != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		t.Errorf("envguardw.exe com subsistema %d, quero janela (%d)", got, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	}
	if got := build("envguard.exe", "-s -w"); got != pe.IMAGE_SUBSYSTEM_WINDOWS_CUI {
		t.Errorf("envguard.exe com subsistema %d, quero terminal (%d)", got, pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	}
}
