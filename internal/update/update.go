// Package update checks GitHub releases and installs a new envguard binary
// only when it is signed by the project's release key (doc 06 §10, risk R26).
//
// The release workflow signs "envguard <version>\n" followed by SHA256SUMS with
// an Ed25519 key (standard library); the public half is embedded in the
// binary at build time. The version is part of the signed message, so an old
// release cannot be served as a new one.
package update

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// PublicKey is the base64 Ed25519 public key of the release signing key, set
// with -ldflags "-X .../internal/update.PublicKey=...". Empty: the binary
// can check for a new version but not install it.
var PublicKey = ""

// API is the GitHub releases endpoint.
var API = "https://api.github.com/repos/americofreitasjr/envguard/releases?per_page=30"

const (
	sumsName = "SHA256SUMS"
	sigName  = "SHA256SUMS.sig"
	maxBin   = 200 << 20
	maxText  = 1 << 20
	// The list of releases grows with their files: about 38 KB each, 30 a page.
	maxList = 16 << 20
)

// Release is one published version.
type Release struct {
	Version string            // without the leading v
	Tag     string            // as published, e.g. v0.3.0
	Assets  map[string]string // name → download URL
}

// CanInstall reports whether this binary can verify and install releases.
func CanInstall() bool { return PublicKey != "" }

// AssetName is the binary for this system in a release.
func AssetName() string { return AssetNameFor(runtime.GOOS, runtime.GOARCH) }

// AssetNameFor is the binary for goos/goarch in a release.
func AssetNameFor(goos, goarch string) string {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	return fmt.Sprintf("envguard-%s-%s%s", goos, goarch, ext)
}

// JanelaAssetNameFor is the window program of goos/goarch in a release
// (envguard-janela, doc 06 §39.2).
func JanelaAssetNameFor(goos, goarch string) string {
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	return fmt.Sprintf("envguard-janela-%s-%s%s", goos, goarch, ext)
}

// WindowAssetName is the window executable of this system in a release,
// envguardw.exe built with -H windowsgui (doc 06 §27.6); "" outside Windows.
func WindowAssetName() string { return WindowAssetNameFor(runtime.GOOS, runtime.GOARCH) }

// WindowAssetNameFor is the window executable for goos/goarch ("" outside
// Windows).
func WindowAssetNameFor(goos, goarch string) string {
	if goos != "windows" {
		return ""
	}
	return fmt.Sprintf("envguardw-%s-%s.exe", goos, goarch)
}

// Latest returns the newest release above current, or nil when current is the
// newest. A test version (with a hyphen) or the test installation follows
// test versions; a stable one, only stable versions.
func Latest(ctx context.Context, c *http.Client, current string) (*Release, error) {
	body, err := get(ctx, c, API, maxList)
	if err != nil {
		return nil, err
	}
	var list []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("resposta inesperada do GitHub: %w", err)
	}
	cur := strings.TrimPrefix(current, "v")
	// The test installation (doc 06 §23) always follows test versions too.
	testing := strings.Contains(cur, "-") || instance.Test()
	var best *Release
	for _, r := range list {
		v := strings.TrimPrefix(r.Tag, "v")
		if r.Draft || !valid(v) || (strings.Contains(v, "-") && !testing) {
			continue
		}
		if Compare(v, cur) <= 0 || (best != nil && Compare(v, best.Version) <= 0) {
			continue
		}
		rel := &Release{Version: v, Tag: r.Tag, Assets: map[string]string{}}
		for _, a := range r.Assets {
			rel.Assets[a.Name] = a.URL
		}
		best = rel
	}
	return best, nil
}

// Download fetches this system's binary from rel and returns it only if the
// signature of SHA256SUMS verifies with PublicKey for rel's version, the
// binary's hash matches, and the version is newer than current.
func Download(ctx context.Context, c *http.Client, rel *Release, current string) ([]byte, error) {
	files, err := DownloadFiles(ctx, c, rel, current, []string{AssetName()})
	if err != nil {
		return nil, err
	}
	return files[AssetName()], nil
}

// DownloadFiles fetches the files names of rel (on Windows, envguard.exe and
// envguardw.exe, doc 06 §27.6), each checked like Download against the one
// signed SHA256SUMS. Any failure returns no file at all.
func DownloadFiles(ctx context.Context, c *http.Client, rel *Release, current string, names []string) (map[string][]byte, error) {
	if !CanInstall() {
		return nil, errors.New("esta versão não tem a chave de verificação; atualize pelo instalador")
	}
	if Compare(rel.Version, strings.TrimPrefix(current, "v")) <= 0 {
		return nil, fmt.Errorf("a versão %s não é mais nova que a instalada (%s)", rel.Version, current)
	}
	if len(names) == 0 {
		return nil, errors.New("nenhum arquivo pedido")
	}
	for _, n := range append([]string{sumsName, sigName}, names...) {
		if rel.Assets[n] == "" {
			return nil, fmt.Errorf("a versão %s não tem o arquivo %s", rel.Version, n)
		}
	}
	sums, err := get(ctx, c, rel.Assets[sumsName], maxText)
	if err != nil {
		return nil, err
	}
	sig, err := get(ctx, c, rel.Assets[sigName], maxText)
	if err != nil {
		return nil, err
	}
	if err := Verify(rel.Version, sums, sig); err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, name := range names {
		want, err := sumFor(sums, name)
		if err != nil {
			return nil, err
		}
		bin, err := get(ctx, c, rel.Assets[name], maxBin)
		if err != nil {
			return nil, err
		}
		got := sha256.Sum256(bin)
		if hex.EncodeToString(got[:]) != want {
			return nil, fmt.Errorf("o hash de %s não confere com o SHA256SUMS assinado", name)
		}
		out[name] = bin
	}
	return out, nil
}

// SignedMessage is what the release key signs.
func SignedMessage(version string, sums []byte) []byte {
	return append([]byte("envguard "+strings.TrimPrefix(version, "v")+"\n"), sums...)
}

// Verify checks the base64 signature of sums for version with PublicKey.
func Verify(version string, sums, sig []byte) error {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(PublicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("chave de verificação embutida inválida")
	}
	if !SignedByProject(SignedMessage(version, sums), sig) {
		return errors.New("assinatura inválida: a versão não foi publicada pelo EnvGuard; nada foi trocado")
	}
	return nil
}

// SignedByProject reports whether sig (base64) is the signature of message by
// the release key. Each use has its own first line, so a signature of one
// never serves another: "envguard <version>" for a release (SignedMessage),
// "envguard-pagina-celular" for the page of the phone (phone.PageManifest).
func SignedByProject(message, sig []byte) bool {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(PublicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	return err == nil && ed25519.Verify(ed25519.PublicKey(pub), message, s)
}

func sumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("%s não está no SHA256SUMS", name)
}

// ErrOffline is a request to GitHub that did not reach it.
var ErrOffline = errors.New("sem conexão com a internet, ou o GitHub não respondeu; tente mais tarde")

func get(ctx context.Context, c *http.Client, url string, limit int64) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://127.0.0.1:") {
		return nil, fmt.Errorf("endereço recusado: %s", url)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json, application/octet-stream")
	req.Header.Set("User-Agent", "envguard")
	resp, err := c.Do(req)
	if err != nil {
		// DNS, no network, timeout: the details (addresses, Go's text in
		// English) mean nothing to people.
		return nil, ErrOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("o GitHub não atendeu agora (código %d); tente mais tarde", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GET %s: arquivo grande demais", url)
	}
	return b, nil
}

// Install replaces exe with bin. The previous binary is kept next to it as
// envguard.old (envguard.old.exe on Windows, where the running executable can
// be renamed but not overwritten). When exe does not exist yet (envguardw.exe
// in an installation made before it), bin is just written there and old is "".
func Install(exe string, bin []byte) (old string, err error) {
	dir := filepath.Dir(exe)
	ext := filepath.Ext(exe)
	old = filepath.Join(dir, strings.TrimSuffix(filepath.Base(exe), ext)+".old"+ext)
	tmp, err := os.CreateTemp(dir, ".envguard-novo-*")
	if err != nil {
		return "", fmt.Errorf("gravar a versão nova em %s: %w", dir, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(exe); os.IsNotExist(err) {
		if err := os.Rename(tmp.Name(), exe); err != nil {
			return "", fmt.Errorf("instalar a versão nova: %w", err)
		}
		return "", nil
	}
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return "", fmt.Errorf("guardar a versão atual como %s: %w", old, err)
	}
	if err := os.Rename(tmp.Name(), exe); err != nil {
		_ = os.Rename(old, exe)
		return "", fmt.Errorf("instalar a versão nova: %w", err)
	}
	return old, nil
}

// Target is one executable to replace and its new content.
type Target struct {
	Path string
	Data []byte
}

// InstallAll replaces every target like Install (on Windows, envguard.exe and
// envguardw.exe, doc 06 §27.6). If one fails, the ones already replaced go
// back to the previous version, so the two never end up in different
// versions. It returns the previous versions kept.
func InstallAll(targets []Target) (olds []string, err error) {
	type done struct{ path, old string }
	var did []done
	for _, t := range targets {
		old, err := Install(t.Path, t.Data)
		if err != nil {
			for i := len(did) - 1; i >= 0; i-- {
				d := did[i]
				_ = os.Remove(d.path)
				if d.old != "" {
					_ = os.Rename(d.old, d.path)
				}
			}
			return nil, err
		}
		did = append(did, done{t.Path, old})
		if old != "" {
			olds = append(olds, old)
		}
	}
	return olds, nil
}

// Compare orders versions "X.Y.Z[-pre]": -1, 0 or 1. A version without
// pre-release is above the same one with it; "rc.10" is above "rc.9".
func Compare(a, b string) int {
	ac, ap, _ := strings.Cut(a, "-")
	bc, bp, _ := strings.Cut(b, "-")
	if c := compareDots(ac, bc); c != 0 {
		return c
	}
	switch {
	case ap == bp:
		return 0
	case ap == "":
		return 1
	case bp == "":
		return -1
	}
	return compareDots(ap, bp)
}

func compareDots(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		if i >= len(as) {
			return -1
		}
		if i >= len(bs) {
			return 1
		}
		an, aerr := strconv.Atoi(as[i])
		bn, berr := strconv.Atoi(bs[i])
		switch {
		case aerr == nil && berr == nil && an != bn:
			if an < bn {
				return -1
			}
			return 1
		case (aerr != nil || berr != nil) && as[i] != bs[i]:
			if as[i] < bs[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func valid(v string) bool {
	core, _, _ := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if _, err := strconv.Atoi(p); err != nil {
			return false
		}
	}
	return true
}
