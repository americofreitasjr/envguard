package request

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// encFile is a fictitious .env.enc: the values are opaque text with the
// prefix, never decrypted here.
func encFile(tag string, kv ...string) []byte {
	var b strings.Builder
	b.WriteString("# envguard:v1\n# envguard:recipients age1canario\n")
	if tag != "" {
		b.WriteString("# envguard:tag " + tag + "\n")
	}
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteString(kv[i] + "=envguard:v1:" + kv[i+1] + "\n")
	}
	return []byte(b.String())
}

func writeT(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// gitRepo makes a git repository isolated from the person's configuration.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Ana")
	t.Setenv("GIT_AUTHOR_EMAIL", "ana@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Ana")
	t.Setenv("GIT_COMMITTER_EMAIL", "ana@example.invalid")
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	return dir
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

func TestNewOutsideGit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, ".env.enc")
	writeT(t, file, encFile("qa", "CANARIO", "abc"))
	before := time.Now().UTC().Add(-time.Second)
	r, err := New("run", file, []string{"envguard", "run"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Op != "run" || !filepath.IsAbs(r.File) || filepath.Base(r.File) != ".env.enc" {
		t.Fatalf("op/arquivo: %q %q", r.Op, r.File)
	}
	if h, _ := FileHash(file); r.FileSHA256 != h || len(h) != 64 {
		t.Fatalf("FileSHA256 = %q, quero %q", r.FileSHA256, h)
	}
	if len(r.ID) != 32 || strings.Trim(r.ID, "0123456789abcdef") != "" {
		t.Fatalf("ID = %q", r.ID)
	}
	if r.Created.Location() != time.UTC || r.Created.Nanosecond()%int(time.Millisecond) != 0 || r.Created.Before(before) {
		t.Fatalf("Created = %v", r.Created)
	}
	if r.Tag != "qa" {
		t.Fatalf("Tag = %q", r.Tag)
	}
	if r.PlainEnvPresent || r.ProjectRoot != "" || r.EncUncommitted || r.GitDirty {
		t.Fatalf("fora do git: %+v", r)
	}
	if !reflect.DeepEqual(r.Argv, []string{"envguard", "run"}) || r.User == "" {
		t.Fatalf("argv/usuário: %v %q", r.Argv, r.User)
	}

	// A plain .env next to the .env.enc is shown on the page.
	writeT(t, filepath.Join(dir, ".env"), []byte("CANARIO=canario-texto-puro\n"))
	r2, err := New("run", file, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !r2.PlainEnvPresent {
		t.Fatal("PlainEnvPresent falso com .env ao lado")
	}
	// Each request has its own ID, so its own nonce.
	if r2.ID == r.ID || r2.Hash() == r.Hash() {
		t.Fatal("dois pedidos com o mesmo ID ou hash")
	}
	// A file that is not .env.enc: no tag, and a sibling without suffix is not
	// a plain .env.
	other := filepath.Join(dir, "segredos.txt")
	writeT(t, other, []byte("x"))
	r3, err := New("run", other, nil)
	if err != nil || r3.Tag != "" || r3.PlainEnvPresent {
		t.Fatalf("arquivo comum: %+v, %v", r3, err)
	}
}

func TestNewMissingFile(t *testing.T) {
	if _, err := New("run", filepath.Join(t.TempDir(), "nada.env.enc"), nil); err == nil {
		t.Fatal("New sem arquivo deveria falhar")
	}
}

func TestNewNoFile(t *testing.T) {
	r, err := NewNoFile("config", []string{"envguard", "config"})
	if err != nil {
		t.Fatal(err)
	}
	if r.File != "" || r.FileSHA256 != "" || r.Op != "config" || len(r.ID) != 32 || r.Created.Location() != time.UTC {
		t.Fatalf("%+v", r)
	}
}

func TestNewBatch(t *testing.T) {
	if _, err := NewBatch("export", nil, nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lote vazio: %v", err)
	}
	dir := t.TempDir()
	a := filepath.Join(dir, "a", ".env.enc")
	b := filepath.Join(dir, "b", ".env.enc")
	writeT(t, a, encFile("dev", "A", "1"))
	writeT(t, b, []byte("NAO_CIFRADO=canario\n"))
	r, err := NewBatch("export", []string{a, b}, []string{"envguard", "export"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Files) != 2 || r.File != r.Files[0].Path {
		t.Fatalf("Files = %+v, File = %q", r.Files, r.File)
	}
	if r.Files[0].Tag != "dev" || r.Files[1].Tag != "" {
		t.Fatalf("tags: %+v", r.Files)
	}
	for i, p := range []string{a, b} {
		h, _ := FileHash(p)
		if r.Files[i].SHA256 != h || r.Files[i].Label != "" {
			t.Fatalf("arquivo %d: %+v", i, r.Files[i])
		}
	}
	if _, err := NewBatch("export", []string{a, filepath.Join(dir, "sumiu")}, nil); err == nil {
		t.Fatal("lote com arquivo ausente deveria falhar")
	}
}

func TestNewInGit(t *testing.T) {
	repo := gitRepo(t)
	file := filepath.Join(repo, "app", ".env.enc")
	writeT(t, file, encFile("", "A", "1", "B", "2"))
	gitT(t, repo, "remote", "add", "origin", "https://example.invalid/ana/canario.git")
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "inicial")
	head := gitT(t, repo, "rev-parse", "HEAD")

	r, err := New("run", file, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !sameDir(t, r.ProjectRoot, repo) || r.GitRemote != "https://example.invalid/ana/canario.git" || r.GitHead != head {
		t.Fatalf("git: root=%q remote=%q head=%q", r.ProjectRoot, r.GitRemote, r.GitHead)
	}
	if r.GitDirty || r.EncUncommitted || r.ChangedVars != nil {
		t.Fatalf("limpo: %+v", r)
	}

	// Changed outside EnvGuard: removed A, changed B, added C, sorted by name.
	writeT(t, file, encFile("", "B", "3", "C", "4"))
	r, err = New("run", file, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !r.EncUncommitted || !r.GitDirty {
		t.Fatalf("alterado: %+v", r)
	}
	if want := []string{"-A", "~B", "+C"}; !reflect.DeepEqual(r.ChangedVars, want) {
		t.Fatalf("ChangedVars = %v, quero %v", r.ChangedVars, want)
	}

	// A file the repository never had: not committed, no list of variables.
	novo := filepath.Join(repo, "novo", ".env.enc")
	writeT(t, novo, encFile("", "X", "1"))
	r, err = New("run", novo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !r.EncUncommitted || r.ChangedVars != nil {
		t.Fatalf("novo: %+v", r)
	}

	// At most 20 dirty files on the page.
	for i := 0; i < 25; i++ {
		writeT(t, filepath.Join(repo, "sujo"+strconv.Itoa(i)+".txt"), []byte("x"))
	}
	r, err = New("run", file, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !r.GitDirty || len(r.DirtyFiles) != 20 {
		t.Fatalf("DirtyFiles = %d", len(r.DirtyFiles))
	}
}

func TestSetProject(t *testing.T) {
	r := fixedRequest()
	r.SetProject("", "", "projeto/.env.enc")
	if r.Vault != "projeto/.env.enc" || r.ProjectRoot != "" || r.GitRemote != "" || r.GitHead != "" || r.GitDirty || r.DirtyFiles != nil || r.PlainEnvPresent {
		t.Fatalf("sem pasta: %+v", r)
	}
	// The vault comparison stays.
	if !r.EncUncommitted || len(r.ChangedVars) != 3 {
		t.Fatalf("SetProject mexeu na comparação com o cofre: %+v", r)
	}

	dir := t.TempDir()
	pf := filepath.Join(dir, ".env.enc")
	writeT(t, filepath.Join(dir, ".env"), []byte("A=canario\n"))
	r = fixedRequest()
	r.SetProject(dir, pf, "p/.env.enc")
	if !r.PlainEnvPresent {
		t.Fatal("PlainEnvPresent falso com .env na pasta do projeto")
	}
	if r.ProjectRoot != dir {
		t.Fatalf("pasta fora do git: ProjectRoot = %q", r.ProjectRoot)
	}
	r.SetProject(dir, filepath.Join(dir, "arquivo"), "p")
	if r.PlainEnvPresent {
		t.Fatal("PlainEnvPresent com nome sem .enc")
	}

	repo := gitRepo(t)
	writeT(t, filepath.Join(repo, "main.go"), []byte("package main\n"))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "inicial")
	gitT(t, repo, "remote", "add", "origin", "https://example.invalid/ana/p.git")
	writeT(t, filepath.Join(repo, "solto.txt"), []byte("x"))
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	r = &Request{}
	r.SetProject(sub, "", "p/.env.enc")
	if !sameDir(t, r.ProjectRoot, repo) || r.GitRemote != "https://example.invalid/ana/p.git" || len(r.GitHead) != 40 {
		t.Fatalf("git: %+v", r)
	}
	if !r.GitDirty || !reflect.DeepEqual(r.DirtyFiles, []string{"solto.txt"}) {
		t.Fatalf("sujos: %v", r.DirtyFiles)
	}
}
