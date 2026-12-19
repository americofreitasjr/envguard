package request

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
)

func parseEncT(t *testing.T, data []byte) *envfile.File {
	t.Helper()
	f, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// diffVars lists the variables in name order, every time: with 15 keys a map
// order would almost never come out sorted.
func TestDiffVarsSortedWithManyKeys(t *testing.T) {
	var headKV, curKV []string
	var want []string
	for i := 0; i < 15; i++ {
		k := fmt.Sprintf("K%02d", i)
		switch i % 3 {
		case 0: // changed
			headKV = append(headKV, k, "antes"+k)
			curKV = append(curKV, k, "depois"+k)
			want = append(want, "~"+k)
		case 1: // removed
			headKV = append(headKV, k, "antes"+k)
			want = append(want, "-"+k)
		case 2: // added
			curKV = append(curKV, k, "depois"+k)
			want = append(want, "+"+k)
		}
	}
	// Same keys, same values: not listed.
	headKV = append(headKV, "IGUAL", "x")
	curKV = append(curKV, "IGUAL", "x")
	head := parseEncT(t, encFile("", headKV...))
	cur := parseEncT(t, encFile("", curKV...))
	for run := 0; run < 20; run++ {
		if got := diffVars(head, cur); !reflect.DeepEqual(got, want) {
			t.Fatalf("rodada %d: diffVars = %v\nquero %v", run, got, want)
		}
	}
}

// captureStd runs fn with os.Stdout and os.Stderr pointing to a pipe and
// returns everything written there.
func captureStd(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()
	defer func() {
		os.Stdout, os.Stderr = oldOut, oldErr
	}()
	fn()
	os.Stdout, os.Stderr = oldOut, oldErr
	w.Close()
	out := <-done
	r.Close()
	return string(out)
}

// Building a request and writing it to the audit never prints anything: the
// file's content (here a canary value) must not reach the terminal.
func TestNothingPrinted(t *testing.T) {
	const canary = "ENVGUARD_CANARY_pedido_7f3a"
	repo := gitRepo(t)
	file := filepath.Join(repo, "app", ".env.enc")
	writeT(t, file, encFile("dev", "SEGREDO", canary, "OUTRO", "1"))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "inicial")
	writeT(t, file, encFile("dev", "SEGREDO", canary+"_novo", "NOVA", canary))
	writeT(t, filepath.Join(repo, "app", ".env"), []byte("SEGREDO="+canary+"\n"))
	other := filepath.Join(t.TempDir(), ".env.enc")
	writeT(t, other, encFile("hml", "SEGREDO", canary))
	auditPath := filepath.Join(t.TempDir(), "auditoria", "audit.jsonl")

	var fields []map[string]any
	out := captureStd(t, func() {
		r, err := New("run", file, []string{"envguard", "run"})
		if err != nil {
			t.Error(err)
			return
		}
		b, err := NewBatch("export", []string{file, other}, []string{"envguard", "export"})
		if err != nil {
			t.Error(err)
			return
		}
		r.SetProject(filepath.Join(repo, "app"), file, "app/.env.enc")
		fields = append(fields, r.AuditFields(), b.AuditFields())
		log := audit.Open(auditPath)
		for _, f := range fields {
			if err := log.Append("requested", r.ID, f); err != nil {
				t.Error(err)
			}
		}
	})
	if out != "" {
		t.Fatalf("saída no terminal: %q", out)
	}
	if t.Failed() {
		return
	}
	for _, f := range fields {
		j, _ := json.Marshal(f)
		if bytes.Contains(j, []byte(canary)) {
			t.Fatalf("valor canário nos campos da auditoria: %s", j)
		}
	}
	data, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(canary)) {
		t.Fatal("valor canário no arquivo da auditoria")
	}
	if n, err := audit.Verify(auditPath); err != nil || n != 2 {
		t.Fatalf("Verify = %d, %v", n, err)
	}
}

// A link inside the repository to a file outside it: the file is not in the
// repository, so there is nothing to compare with the last commit.
func TestNewFileOutsideRepository(t *testing.T) {
	repo := gitRepo(t)
	writeT(t, filepath.Join(repo, "main.go"), []byte("package main\n"))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "inicial")
	outside := filepath.Join(t.TempDir(), ".env.enc")
	writeT(t, outside, encFile("", "A", "1"))
	link := filepath.Join(repo, ".env.enc")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("sem link simbólico: %v", err)
	}
	r, err := New("run", link, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !sameDir(t, r.ProjectRoot, repo) {
		t.Fatalf("ProjectRoot = %q", r.ProjectRoot)
	}
	if r.EncUncommitted || r.ChangedVars != nil {
		t.Fatalf("arquivo fora do repositório tratado como dentro: EncUncommitted=%v ChangedVars=%v", r.EncUncommitted, r.ChangedVars)
	}
}

// SetProject shows at most 20 dirty files, like New.
func TestSetProjectDirtyLimit(t *testing.T) {
	repo := gitRepo(t)
	writeT(t, filepath.Join(repo, "main.go"), []byte("package main\n"))
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "inicial")
	for i := 0; i < 25; i++ {
		writeT(t, filepath.Join(repo, "sujo"+strconv.Itoa(i)+".txt"), []byte("x"))
	}
	r := &Request{}
	r.SetProject(repo, "", "p/.env.enc")
	if !r.GitDirty || len(r.DirtyFiles) != 20 {
		t.Fatalf("GitDirty = %v, DirtyFiles = %d", r.GitDirty, len(r.DirtyFiles))
	}
}
