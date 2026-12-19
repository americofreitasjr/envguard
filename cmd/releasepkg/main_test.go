package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sampleSums is a SHA256SUMS like the one of the release workflow, with
// made-up hashes (one per file, so a mix-up shows).
func sampleSums(skip string) string {
	files := append([]string{}, Required...)
	files = append(files, "install.sh", "install.ps1", "install-rc.sh", "install-rc.ps1")
	var b strings.Builder
	for i, name := range files {
		if name == skip {
			continue
		}
		h := strings.Repeat(fmt.Sprintf("%02x", i+1), 32)
		if i == 2 {
			h = strings.ToUpper(h) // sha256sum on some systems
			fmt.Fprintf(&b, "%s *%s\n", h, name)
			continue
		}
		fmt.Fprintf(&b, "%s  %s\n", h, name)
	}
	return b.String()
}

func hashOf(name string) string {
	for i, n := range Required {
		if n == name {
			return strings.Repeat(fmt.Sprintf("%02x", i+1), 32)
		}
	}
	panic(name)
}

const base = "https://github.com/americofreitasjr/envguard/releases/download/v0.6.0"

// T122: the generator writes the formula and the manifest from SHA256SUMS
// (hash and address of each platform, version without the "v").
func TestT122FormulaAndManifest(t *testing.T) {
	rel, err := New("v0.6.0", base+"/", []byte(sampleSums("")))
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "0.6.0" {
		t.Fatalf("versão = %q", rel.Version)
	}

	f := rel.Formula()
	for _, want := range []string{
		"class Envguard < Formula\n",
		`version "0.6.0"`,
		`license "Apache-2.0"`,
		`bin.install Dir["envguard-*"].first => "envguard"`,
		`shell_output("#{bin}/envguard version")`,
	} {
		if !strings.Contains(f, want) {
			t.Errorf("fórmula sem %q:\n%s", want, f)
		}
	}
	for _, c := range []struct{ block, inner, file string }{
		{"on_macos", "on_intel", darwinAMD64},
		{"on_macos", "on_arm", darwinARM64},
		{"on_linux", "on_intel", linuxAMD64},
		{"on_linux", "on_arm", linuxARM64},
	} {
		blk := f[strings.Index(f, c.block):]
		blk = blk[:strings.Index(blk, "\n  end\n")]
		inner := blk[strings.Index(blk, c.inner):]
		inner = inner[:strings.Index(inner, "    end")]
		if !strings.Contains(inner, `url "`+base+"/"+c.file+`"`) || !strings.Contains(inner, `sha256 "`+hashOf(c.file)+`"`) {
			t.Errorf("%s/%s não traz %s:\n%s", c.block, c.inner, c.file, inner)
		}
	}
	if strings.Contains(f, "windows") || strings.Contains(f, "v0.6.0\"") {
		t.Errorf("fórmula com Windows ou versão com v:\n%s", f)
	}

	raw, err := rel.Scoop()
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("manifesto não é JSON: %v\n%s", err, raw)
	}
	if m["version"] != "0.6.0" {
		t.Errorf("version = %v", m["version"])
	}
	if got := fmt.Sprint(m["bin"]); got != "[envguard.exe envguardw.exe]" {
		t.Errorf("bin = %s", got)
	}
	if got := fmt.Sprint(m["checkver"]); got != "map[github:https://github.com/americofreitasjr/envguard]" {
		t.Errorf("checkver = %s", got)
	}
	arch := m["architecture"].(map[string]any)
	for key, files := range map[string][2]string{"64bit": {windowsAMD64, windowsWAMD64}, "arm64": {windowsARM64, windowsWARM64}} {
		a := arch[key].(map[string]any)
		wantURL := fmt.Sprint([]string{base + "/" + files[0] + "#/envguard.exe", base + "/" + files[1] + "#/envguardw.exe"})
		if got := fmt.Sprint(a["url"]); got != wantURL {
			t.Errorf("%s url = %s, quero %s", key, got, wantURL)
		}
		if got, want := fmt.Sprint(a["hash"]), fmt.Sprint([]string{hashOf(files[0]), hashOf(files[1])}); got != want {
			t.Errorf("%s hash = %s, quero %s", key, got, want)
		}
	}
	auto := m["autoupdate"].(map[string]any)
	a64 := auto["architecture"].(map[string]any)["64bit"].(map[string]any)
	if got := fmt.Sprint(a64["url"]); !strings.Contains(got, "/releases/download/v$version/envguard-windows-amd64.exe#/envguard.exe") || !strings.Contains(got, "envguardw-windows-amd64.exe#/envguardw.exe") {
		t.Errorf("autoupdate url = %s", got)
	}
	if got := fmt.Sprint(auto["hash"]); got != "map[url:$baseurl/SHA256SUMS]" {
		t.Errorf("autoupdate hash = %s", got)
	}
	// The hash in the file must be lowercase, whatever the SHA256SUMS had.
	if strings.Contains(string(raw), strings.ToUpper(hashOf(linuxAMD64))) {
		t.Error("hash em maiúsculas no manifesto")
	}
}

// T122: a platform missing from SHA256SUMS is an error.
func TestT122MissingPlatform(t *testing.T) {
	for _, name := range Required {
		_, err := New("v0.6.0", base, []byte(sampleSums(name)))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("sem %s: erro = %v", name, err)
		}
	}
}

func TestParseSumsRejectsBadLines(t *testing.T) {
	for _, in := range []string{
		"xyz  envguard-linux-amd64\n",
		strings.Repeat("ab", 31) + "  envguard-linux-amd64\n",
		strings.Repeat("ab", 32) + "\n",
		strings.Repeat("ab", 32) + "  a\n" + strings.Repeat("cd", 32) + "  a\n",
	} {
		if _, err := ParseSums([]byte(in)); err == nil {
			t.Errorf("aceitou %q", in)
		}
	}
	if _, err := New("", base, []byte(sampleSums(""))); err == nil {
		t.Error("aceitou versão vazia")
	}
	if _, err := New("v1.0.0", "http://example.invalid", []byte(sampleSums(""))); err == nil {
		t.Error("aceitou endereço sem https")
	}
}

func TestRunWritesBothFiles(t *testing.T) {
	dir := t.TempDir()
	sums := filepath.Join(dir, "SHA256SUMS")
	if err := os.WriteFile(sums, []byte(sampleSums("")), 0o644); err != nil {
		t.Fatal(err)
	}
	rb := filepath.Join(dir, "tap", "Formula", "envguard.rb")
	js := filepath.Join(dir, "bucket", "bucket", "envguard.json")
	if err := run([]string{"-sums", sums, "-version", "v0.6.0", "-base", base, "-formula", rb, "-scoop", js}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{rb, js} {
		if st, err := os.Stat(p); err != nil || st.Size() == 0 {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := run([]string{"-sums", sums, "-version", "v0.6.0"}, io.Discard); err == nil {
		t.Error("aceitou sem -base")
	}
}

// The names the generator needs are the ones the release workflow builds.
func TestRequiredMatchesWorkflow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`-o "dist/envguard-${os}-${arch}${ext}"`, `-o "dist/envguardw-${os}-${arch}${ext}"`, "go run ./cmd/releasepkg", "secrets.PACKAGES_TOKEN", "::warning::", "!contains(github.ref_name, '-')", "needs: release"} {
		if !strings.Contains(s, want) {
			t.Errorf("release.yml sem %q", want)
		}
	}
	for _, target := range []string{"linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64", "darwin/amd64", "darwin/arm64"} {
		if !strings.Contains(s, target) {
			t.Errorf("release.yml não compila %s", target)
		}
	}
}
