package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRelease struct {
	tag  string
	pre  bool
	bin  []byte
	sums []byte // nil: computed from bin
	sig  []byte // nil: signed with key for tag
}

func publish(t *testing.T, key ed25519.PrivateKey, rels ...fakeRelease) *httptest.Server {
	t.Helper()
	files := map[string][]byte{}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]any
		for _, rel := range rels {
			var assets []map[string]string
			for _, n := range []string{AssetName(), sumsName, sigName} {
				assets = append(assets, map[string]string{"name": n, "browser_download_url": srv.URL + "/d/" + rel.tag + "/" + n})
			}
			out = append(out, map[string]any{"tag_name": rel.tag, "prerelease": rel.pre, "assets": assets})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/d/", func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/d/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for _, rel := range rels {
		sums := rel.sums
		if sums == nil {
			h := sha256.Sum256(rel.bin)
			sums = []byte(hex.EncodeToString(h[:]) + "  " + AssetName() + "\n")
		}
		sig := rel.sig
		if sig == nil {
			sig = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, SignedMessage(rel.tag, sums))))
		}
		files[rel.tag+"/"+AssetName()] = rel.bin
		files[rel.tag+"/"+sumsName] = sums
		files[rel.tag+"/"+sigName] = sig
	}
	API = srv.URL + "/releases"
	return srv
}

func withKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	oldKey, oldAPI := PublicKey, API
	PublicKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { PublicKey, API = oldKey, oldAPI })
	return priv
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.3.0", "0.2.9", 1}, {"0.3.0", "0.3.0-rc.7", 1}, {"0.3.0-rc.10", "0.3.0-rc.9", 1},
		{"0.3.0-rc.1", "0.3.0-rc.1", 0}, {"1.0.0", "0.10.0", 1}, {"0.2.0", "0.10.0", -1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d", c.a, c.b, got)
		}
	}
}

// A test version sees test versions; a stable one, only stable ones.
func TestLatestFollowsChannel(t *testing.T) {
	key := withKey(t)
	srv := publish(t, key,
		fakeRelease{tag: "v0.3.0-rc.8", pre: true, bin: []byte("rc8")},
		fakeRelease{tag: "v0.2.0", bin: []byte("old")},
		fakeRelease{tag: "v0.2.1", bin: []byte("new")},
	)
	c := srv.Client()
	if r, err := Latest(context.Background(), c, "0.3.0-rc.7"); err != nil || r == nil || r.Version != "0.3.0-rc.8" {
		t.Fatalf("teste: %+v %v", r, err)
	}
	if r, err := Latest(context.Background(), c, "0.2.0"); err != nil || r == nil || r.Version != "0.2.1" {
		t.Fatalf("estável: %+v %v", r, err)
	}
	if r, err := Latest(context.Background(), c, "0.2.1"); err != nil || r != nil {
		t.Fatalf("já na mais nova: %+v %v", r, err)
	}
}

// T63–T65: the binary is accepted only with a valid signature for its
// version, a matching hash, and a version above the installed one.
func TestDownloadVerifies(t *testing.T) {
	key := withKey(t)
	_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	good := []byte("binario-bom")
	h := sha256.Sum256([]byte("outro"))
	wrongSums := []byte(hex.EncodeToString(h[:]) + "  " + AssetName() + "\n")
	gh := sha256.Sum256(good)
	goodSums := []byte(hex.EncodeToString(gh[:]) + "  " + AssetName() + "\n")
	// v0.1.5 carries v0.1.4's valid signature: an old release served as new.
	oldSig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, SignedMessage("v0.1.4", goodSums))))
	srv := publish(t, key,
		fakeRelease{tag: "v0.2.0", bin: good},
		fakeRelease{tag: "v0.2.1", bin: good, sig: []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(otherKey, SignedMessage("v0.2.1", goodSums))))},
		fakeRelease{tag: "v0.2.2", bin: good, sums: wrongSums},
		fakeRelease{tag: "v0.1.5", bin: good, sums: goodSums, sig: oldSig},
	)
	c := srv.Client()
	rel := func(tag string) *Release {
		r := &Release{Version: strings.TrimPrefix(tag, "v"), Tag: tag, Assets: map[string]string{}}
		for _, n := range []string{AssetName(), sumsName, sigName} {
			r.Assets[n] = srv.URL + "/d/" + tag + "/" + n
		}
		return r
	}
	if b, err := Download(context.Background(), c, rel("v0.2.0"), "0.1.0"); err != nil || string(b) != string(good) {
		t.Fatalf("válida recusada: %v", err)
	}
	for tag, want := range map[string]string{"v0.2.1": "assinatura inválida", "v0.2.2": "hash", "v0.1.5": "assinatura inválida"} {
		if _, err := Download(context.Background(), c, rel(tag), "0.1.0"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: esperava %q, obteve %v", tag, want, err)
		}
	}
	if _, err := Download(context.Background(), c, rel("v0.2.0"), "0.2.0"); err == nil || !strings.Contains(err.Error(), "não é mais nova") {
		t.Errorf("versão igual aceita: %v", err)
	}
	PublicKey = ""
	if _, err := Download(context.Background(), c, rel("v0.2.0"), "0.1.0"); err == nil {
		t.Error("sem chave embutida, instalou mesmo assim")
	}
}

func TestInstallKeepsOld(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "envguard")
	_ = os.WriteFile(exe, []byte("v1"), 0o755)
	old, err := Install(exe, []byte("v2"))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "v2" {
		t.Fatal("não trocou")
	}
	if b, _ := os.ReadFile(old); filepath.Base(old) != "envguard.old" || string(b) != "v1" {
		t.Fatalf("anterior não guardado: %s", old)
	}
	if _, err := Install(exe, []byte("v3")); err != nil {
		t.Fatal("segunda atualização falhou:", err)
	}
	if b, _ := os.ReadFile(old); string(b) != "v2" {
		t.Fatal("o .old deveria ser a versão anterior")
	}
}

// T120: on Windows the update downloads, checks and swaps both executables,
// envguard.exe and envguardw.exe, against the same signed SHA256SUMS.
func TestT120DownloadAndInstallBoth(t *testing.T) {
	key := withKey(t)
	cliName, winName := "envguard-windows-amd64.exe", "envguardw-windows-amd64.exe"
	if got := WindowAssetNameFor("windows", "amd64"); got != winName {
		t.Fatalf("windowAssetName = %q", got)
	}
	if WindowAssetNameFor("linux", "amd64") != "" || WindowAssetNameFor("darwin", "arm64") != "" {
		t.Fatal("executável de janela fora do Windows")
	}
	files := map[string][]byte{cliName: []byte("terminal-v2"), winName: []byte("janela-v2")}
	var sums strings.Builder
	for _, n := range []string{cliName, winName} {
		h := sha256.Sum256(files[n])
		sums.WriteString(hex.EncodeToString(h[:]) + "  " + n + "\n")
	}
	tampered := map[string][]byte{cliName: files[cliName], winName: []byte("trocado")}
	serve := func(content map[string][]byte) *Release {
		mux := http.NewServeMux()
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, SignedMessage("v0.6.0", []byte(sums.String()))))
		mux.HandleFunc("/"+sumsName, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sums.String())) })
		mux.HandleFunc("/"+sigName, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sig)) })
		for n, b := range content {
			mux.HandleFunc("/"+n, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(b) })
		}
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		rel := &Release{Version: "0.6.0", Tag: "v0.6.0", Assets: map[string]string{}}
		for _, n := range []string{cliName, winName, sumsName, sigName} {
			rel.Assets[n] = srv.URL + "/" + n
		}
		return rel
	}
	ctx := context.Background()
	got, err := DownloadFiles(ctx, http.DefaultClient, serve(files), "0.5.0", []string{cliName, winName})
	if err != nil || string(got[cliName]) != "terminal-v2" || string(got[winName]) != "janela-v2" {
		t.Fatalf("download dos dois: %v %q", err, got)
	}
	if got, err := DownloadFiles(ctx, http.DefaultClient, serve(tampered), "0.5.0", []string{cliName, winName}); err == nil || got != nil || !strings.Contains(err.Error(), winName) {
		t.Fatalf("envguardw.exe trocado aceito: %v", err)
	}

	dir := t.TempDir()
	cliExe, winExe := filepath.Join(dir, "envguard.exe"), filepath.Join(dir, "envguardw.exe")
	_ = os.WriteFile(cliExe, []byte("terminal-v1"), 0o755)
	_ = os.WriteFile(winExe, []byte("janela-v1"), 0o755)
	olds, err := InstallAll([]Target{{cliExe, got[cliName]}, {winExe, got[winName]}})
	if err != nil || len(olds) != 2 {
		t.Fatalf("InstallAll: %v %q", err, olds)
	}
	for p, want := range map[string]string{cliExe: "terminal-v2", winExe: "janela-v2", olds[0]: "terminal-v1", olds[1]: "janela-v1"} {
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Errorf("%s = %q, quero %q", p, b, want)
		}
	}
	if filepath.Base(olds[1]) != "envguardw.old.exe" {
		t.Errorf("anterior da janela = %s", olds[1])
	}

	// A failure in the second swaps the first back: never two versions.
	_ = os.WriteFile(cliExe, []byte("terminal-v2"), 0o755)
	if _, err := InstallAll([]Target{{cliExe, []byte("terminal-v3")}, {filepath.Join(dir, "falta", "envguardw.exe"), []byte("janela-v3")}}); err == nil {
		t.Fatal("falha não relatada")
	}
	if b, _ := os.ReadFile(cliExe); string(b) != "terminal-v2" {
		t.Fatalf("envguard.exe não voltou: %q", b)
	}

	// An installation made before envguardw.exe gets it on the update.
	fresh := filepath.Join(t.TempDir(), "envguardw.exe")
	if old, err := Install(fresh, []byte("janela-v2")); err != nil || old != "" {
		t.Fatalf("Install sem o anterior: %q %v", old, err)
	}
}

// Achado 83 da bateria de QA: sem rede, a mensagem é em português e sem
// detalhes técnicos (endereços, texto do Go).
func TestLatestOfflineInPortuguese(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there any more
	old := API
	t.Cleanup(func() { API = old })
	API = url
	_, err := Latest(context.Background(), http.DefaultClient, "0.1.0")
	if !errors.Is(err, ErrOffline) || strings.Contains(err.Error(), "dial") {
		t.Fatalf("erro: %v", err)
	}
}
