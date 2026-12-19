// Command releasepkg writes the Homebrew formula and the Scoop manifest of a
// release from its SHA256SUMS (doc 06 §28). It uses only the Go standard
// library and runs in the "pacotes" job of the release workflow.
//
//	go run ./cmd/releasepkg -sums SHA256SUMS -version v0.6.0 \
//	  -base https://github.com/americofreitasjr/envguard/releases/download/v0.6.0 \
//	  -formula homebrew-tap/Formula/envguard.rb -scoop scoop-bucket/bucket/envguard.json
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Repo is the GitHub repository of the releases (checkver and homepage).
const Repo = "americofreitasjr/envguard"

// Release asset names, as built by .github/workflows/release.yml.
const (
	darwinAMD64  = "envguard-darwin-amd64"
	darwinARM64  = "envguard-darwin-arm64"
	linuxAMD64   = "envguard-linux-amd64"
	linuxARM64   = "envguard-linux-arm64"
	windowsAMD64 = "envguard-windows-amd64.exe"
	windowsARM64 = "envguard-windows-arm64.exe"
	// The window build (doc 06 §27.6): no console on Windows.
	windowsWAMD64 = "envguardw-windows-amd64.exe"
	windowsWARM64 = "envguardw-windows-arm64.exe"
)

// Required lists every file the packages need; a missing one is an error.
var Required = []string{
	darwinAMD64, darwinARM64, linuxAMD64, linuxARM64,
	windowsAMD64, windowsARM64, windowsWAMD64, windowsWARM64,
}

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("releasepkg", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sums := fs.String("sums", "", "arquivo SHA256SUMS do release")
	tag := fs.String("version", "", "tag do release (ex.: v0.6.0)")
	base := fs.String("base", "", "endereço base dos downloads do release")
	formula := fs.String("formula", "", "onde gravar a fórmula do Homebrew (Formula/envguard.rb)")
	scoop := fs.String("scoop", "", "onde gravar o manifesto do Scoop (bucket/envguard.json)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sums == "" || *tag == "" || *base == "" || (*formula == "" && *scoop == "") || fs.NArg() > 0 {
		return fmt.Errorf("uso: releasepkg -sums SHA256SUMS -version vX.Y.Z -base URL [-formula arquivo.rb] [-scoop arquivo.json]")
	}
	data, err := os.ReadFile(*sums)
	if err != nil {
		return err
	}
	rel, err := New(*tag, *base, data)
	if err != nil {
		return err
	}
	if *formula != "" {
		if err := write(*formula, []byte(rel.Formula())); err != nil {
			return err
		}
	}
	if *scoop != "" {
		m, err := rel.Scoop()
		if err != nil {
			return err
		}
		if err := write(*scoop, m); err != nil {
			return err
		}
	}
	return nil
}

func write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Release is what the packages need from one release.
type Release struct {
	Version string            // without the leading "v"
	Base    string            // download base, without the trailing "/"
	Hash    map[string]string // file name -> lowercase SHA-256
}

// New reads SHA256SUMS ("<hash>  <file>" or "<hash> *<file>" per line) and
// checks that every file in Required is there.
func New(tag, base string, sums []byte) (*Release, error) {
	version := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	if version == "" || strings.ContainsAny(version, " \t\"'\\") {
		return nil, fmt.Errorf("versão inválida: %q", tag)
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !strings.HasPrefix(base, "https://") {
		return nil, fmt.Errorf("endereço base precisa começar com https://: %q", base)
	}
	hashes, err := ParseSums(sums)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, name := range Required {
		if _, ok := hashes[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("faltam no SHA256SUMS: %s", strings.Join(missing, ", "))
	}
	return &Release{Version: version, Base: base, Hash: hashes}, nil
}

// ParseSums reads the output of sha256sum.
func ParseSums(data []byte) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		h, name, ok := strings.Cut(line, " ")
		name = strings.TrimPrefix(strings.TrimLeft(name, " "), "*")
		if raw, err := hex.DecodeString(h); !ok || err != nil || len(raw) != 32 || name == "" {
			return nil, fmt.Errorf("SHA256SUMS, linha %d: formato inválido", n)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("SHA256SUMS, linha %d: %s repetido", n, name)
		}
		out[name] = strings.ToLower(h)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Release) url(name string) string { return r.Base + "/" + name }

const description = "Protege arquivos .env: segredos cifrados, liberados com a sua aprovação"

// Formula is Formula/envguard.rb for the tap americofreitasjr/homebrew-tap.
func (r *Release) Formula() string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	p("# Gerado por cmd/releasepkg (github.com/%s) a cada versão estável. Não edite à mão.\n", Repo)
	p("class Envguard < Formula\n")
	p("  desc %q\n", description)
	p("  homepage \"https://github.com/%s\"\n", Repo)
	p("  version %q\n", r.Version)
	p("  license \"Apache-2.0\"\n\n")
	block := func(os, intel, arm string) {
		p("  on_%s do\n", os)
		p("    on_intel do\n      url %q\n      sha256 %q\n    end\n", r.url(intel), r.Hash[intel])
		p("    on_arm do\n      url %q\n      sha256 %q\n    end\n", r.url(arm), r.Hash[arm])
		p("  end\n\n")
	}
	block("macos", darwinAMD64, darwinARM64)
	block("linux", linuxAMD64, linuxARM64)
	p("  def install\n")
	p("    bin.install Dir[\"envguard-*\"].first => \"envguard\"\n")
	p("  end\n\n")
	p("  test do\n")
	p("    assert_match version.to_s, shell_output(\"#{bin}/envguard version\")\n")
	p("  end\nend\n")
	return b.String()
}

type scoopArch struct {
	URL  []string `json:"url"`
	Hash []string `json:"hash,omitempty"`
}

type scoopManifest struct {
	Version      string               `json:"version"`
	Description  string               `json:"description"`
	Homepage     string               `json:"homepage"`
	License      string               `json:"license"`
	Architecture map[string]scoopArch `json:"architecture"`
	Bin          []string             `json:"bin"`
	Checkver     map[string]string    `json:"checkver"`
	Autoupdate   struct {
		Architecture map[string]scoopArch `json:"architecture"`
		Hash         map[string]string    `json:"hash"`
	} `json:"autoupdate"`
}

// Scoop is bucket/envguard.json for americofreitasjr/scoop-bucket: both
// executables (envguard.exe for the terminal, envguardw.exe for the Start
// menu and the notice link) renamed on download with "#/".
func (r *Release) Scoop() ([]byte, error) {
	m := scoopManifest{
		Version:     r.Version,
		Description: description,
		Homepage:    "https://github.com/" + Repo,
		License:     "Apache-2.0",
		Bin:         []string{"envguard.exe", "envguardw.exe"},
		Checkver:    map[string]string{"github": "https://github.com/" + Repo},
	}
	arch := func(base string, cli, win string) scoopArch {
		return scoopArch{URL: []string{base + "/" + cli + "#/envguard.exe", base + "/" + win + "#/envguardw.exe"}}
	}
	m.Architecture = map[string]scoopArch{}
	m.Autoupdate.Architecture = map[string]scoopArch{}
	auto := "https://github.com/" + Repo + "/releases/download/v$version"
	for key, files := range map[string][2]string{
		"64bit": {windowsAMD64, windowsWAMD64},
		"arm64": {windowsARM64, windowsWARM64},
	} {
		a := arch(r.Base, files[0], files[1])
		a.Hash = []string{r.Hash[files[0]], r.Hash[files[1]]}
		m.Architecture[key] = a
		m.Autoupdate.Architecture[key] = arch(auto, files[0], files[1])
	}
	m.Autoupdate.Hash = map[string]string{"url": "$baseurl/SHA256SUMS"}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "    ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
