package gitinfo

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeLive answers like git would and counts the questions.
type fakeLive struct{ asked int }

func (f *fakeLive) Toplevel(dir string) string { f.asked++; return "/top" }
func (f *fakeLive) Origin(dir string) string   { f.asked++; return "git@github.com:acme/loja.git" }
func (f *fakeLive) Hooks(dir string) string    { f.asked++; return "/top/.git/hooks" }
func (f *fakeLive) FilesState(root string, rels []string) State {
	f.asked++
	st := State{Uncommitted: map[string]bool{}, Ignored: map[string]bool{}, Untracked: map[string]bool{}}
	for _, r := range rels {
		st.Uncommitted[Key(r)] = true
	}
	return st
}

// The book never asks git when a page asks it: a question it has no answer
// for gets a neutral answer and is asked by Refresh, in the worker (doc 06
// §25.8). Sure asks what is missing through the worker and keeps it.
func TestBookAnswersWithoutGit(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	live := &fakeLive{}
	missed := 0
	b := &Book{live: live, Asked: func(m bool) {
		if m {
			missed++
		}
	}}
	real, _ := filepath.EvalSymlinks(dir)
	if got := b.Toplevel(dir); got != real {
		t.Fatalf("antes de perguntar ao git: %q, quer a pasta com .git", got)
	}
	if b.Origin(dir) != "" || b.FilesState(dir, []string{".env.enc"}).Uncommitted[".env.enc"] || b.Hooks(dir) != filepath.Join(real, ".git", "hooks") {
		t.Fatal("resposta não neutra antes de perguntar ao git")
	}
	if live.asked != 0 || missed != 4 {
		t.Fatalf("perguntas ao git: %d, sem resposta: %d", live.asked, missed)
	}
	if b.Answered(dir, ".env.enc") {
		t.Fatal("respondido antes de perguntar")
	}
	b.Refresh()
	if live.asked != 4 {
		t.Fatalf("Refresh perguntou %d vezes, quer 4", live.asked)
	}
	if b.Toplevel(dir) != "/top" || b.Origin(dir) == "" || !b.FilesState(dir, []string{".env.enc"}).Uncommitted[".env.enc"] || !b.Answered(dir, ".env.enc") {
		t.Fatal("as respostas do Refresh não chegaram")
	}
	if live.asked != 4 || missed != 4 {
		t.Fatalf("depois do Refresh, perguntou ao git: %d, sem resposta: %d", live.asked, missed)
	}
	ran := 0
	s := b.Sure(func(_ string, ask func()) { ran++; ask() })
	if s.Origin("/outra") == "" || ran != 1 || s.Origin("/outra") == "" || ran != 1 {
		t.Fatalf("Sure: perguntou %d vezes pelo worker, quer 1", ran)
	}
}

// Live answers what git says: the untracked, the ignored and the changed
// files; the hooks folder, also with core.hooksPath; and the book, after
// Refresh with Live, says the same.
func TestLiveAndBookWithGit(t *testing.T) {
	needGit(t)
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	write(t, filepath.Join(dir, ".gitignore"), "ign/\n")
	write(t, filepath.Join(dir, "a.enc"), "1")
	gitT(t, dir, "add", ".")
	gitT(t, dir, "commit", "-q", "-m", "i")
	write(t, filepath.Join(dir, "a.enc"), "2")
	write(t, filepath.Join(dir, "novo.enc"), "1")
	write(t, filepath.Join(dir, "ign", "x.enc"), "1")
	write(t, filepath.Join(dir, "limpo.enc"), "1")
	gitT(t, dir, "add", "limpo.enc")
	gitT(t, dir, "commit", "-q", "-m", "limpo")
	rels := []string{"a.enc", "novo.enc", "ign/x.enc", "limpo.enc"}
	st := Live{}.FilesState(dir, rels)
	if !st.Uncommitted["a.enc"] || st.Untracked["a.enc"] || !st.Untracked["novo.enc"] || !st.Ignored["ign/x.enc"] || st.Uncommitted["limpo.enc"] || st.Untracked["limpo.enc"] {
		t.Fatalf("estado: %+v", st)
	}
	// A failed call (a folder that is not a repository) is asked file by
	// file, and says nothing.
	if st := (Live{}).FilesState(t.TempDir(), []string{"x.enc"}); st.Uncommitted["x.enc"] || st.Ignored["x.enc"] {
		t.Fatalf("fora do git: %+v", st)
	}
	real, _ := filepath.EvalSymlinks(dir)
	if h := (Live{}).Hooks(dir); h != filepath.Join(real, ".git", "hooks") {
		t.Fatalf("hooks: %q", h)
	}
	gitT(t, dir, "config", "core.hooksPath", "meus-hooks")
	if h := (Live{}).Hooks(dir); !strings.HasSuffix(h, "meus-hooks") {
		t.Fatalf("hooks com core.hooksPath: %q", h)
	}
	if (Live{}).Hooks(t.TempDir()) != "" || Hooks(filepath.Join(dir, "não existe")) != "" {
		t.Fatal("hooks fora do git")
	}
	b := &Book{}
	b.FilesState(dir, rels)
	b.Hooks(dir)
	b.Toplevel(dir)
	b.Origin(dir)
	b.Refresh()
	if got := b.FilesState(dir, rels); !reflect.DeepEqual(got.Untracked, map[string]bool{"a.enc": false, "novo.enc": true, "ign/x.enc": false, "limpo.enc": false}) {
		t.Fatalf("livro: %+v", got)
	}
	if !strings.HasSuffix(b.Hooks(dir), "meus-hooks") || b.Toplevel(dir) != real {
		t.Fatal("o livro não guardou as respostas do git")
	}
	s := b.Sure(func(_ string, ask func()) { ask() })
	if s.Toplevel(dir) != real || !strings.HasSuffix(s.Hooks(dir), "meus-hooks") || s.Origin(dir) != "" {
		t.Fatal("Sure com as respostas já guardadas")
	}
	if st := s.FilesState(dir, []string{"novo.enc"}); !st.Untracked["novo.enc"] {
		t.Fatalf("Sure com resposta: %+v", st)
	}
	write(t, filepath.Join(dir, "outro.enc"), "1")
	if st := s.FilesState(dir, []string{"outro.enc"}); !st.Untracked["outro.enc"] {
		t.Fatalf("Sure sem resposta pergunta ao git: %+v", st)
	}
	other := t.TempDir()
	if s.Toplevel(other) != "" || s.Hooks(other) != "" {
		t.Fatal("Sure fora do git")
	}
}

// Each Refresh asks again: a file committed or changed since the last one,
// or a remote added, shows with its new state (a change made outside the
// home appears within a round, doc 06 §25.8).
func TestBookRefreshSeesChanges(t *testing.T) {
	needGit(t)
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "a.enc"), "1")
	b := &Book{}
	b.FilesState(dir, []string{"a.enc"})
	b.Origin(dir)
	b.Refresh()
	if st := b.FilesState(dir, []string{"a.enc"}); !st.Untracked["a.enc"] || !st.Uncommitted["a.enc"] {
		t.Fatalf("antes do commit: %+v", st)
	}
	gitT(t, dir, "add", "a.enc")
	gitT(t, dir, "commit", "-q", "-m", "a")
	gitT(t, dir, "remote", "add", "origin", "git@github.com:acme/loja.git")
	b.Refresh()
	if st := b.FilesState(dir, []string{"a.enc"}); st.Untracked["a.enc"] || st.Uncommitted["a.enc"] {
		t.Fatalf("depois do commit, o livro ainda diz: %+v", st)
	}
	if b.Origin(dir) != "git@github.com:acme/loja.git" {
		t.Fatalf("origin depois do Refresh: %q", b.Origin(dir))
	}
}

// RefreshWhere asks only the folders keep accepts and adds the answers to
// those kept: the local lane of the home answers the project folders without
// asking about the vault's (doc 06 §32.6). Sure tells run which folder the
// question is about. T189.
func TestBookRefreshWhere(t *testing.T) {
	live := &fakeLive{}
	b := &Book{live: live}
	b.Origin("/cofre")
	b.Toplevel("/projeto")
	b.Origin("/projeto")
	b.Hooks("/projeto")
	b.FilesState("/projeto", []string{".env.enc"})
	b.FilesState("/cofre", []string{"a/.env.enc"})
	b.RefreshWhere(func(dir string) bool { return dir != "/cofre" })
	if live.asked != 4 {
		t.Fatalf("perguntas ao git: %d, quer 4 (só a pasta do projeto)", live.asked)
	}
	if b.Origin("/projeto") == "" || b.Toplevel("/projeto") != "/top" || b.Hooks("/projeto") != "/top/.git/hooks" || !b.Answered("/projeto", ".env.enc") {
		t.Fatal("as respostas da pasta do projeto não chegaram")
	}
	if b.Answered("/cofre", "a/.env.enc") || b.Origin("/cofre") != "" {
		t.Fatal("a pasta do cofre foi perguntada")
	}
	// A later RefreshWhere keeps what the other one answered.
	b.RefreshWhere(func(dir string) bool { return false })
	if b.Origin("/projeto") == "" {
		t.Fatal("RefreshWhere apagou respostas")
	}
	b.RefreshWhere(nil) // nil: every folder
	if b.Origin("/cofre") == "" {
		t.Fatal("RefreshWhere(nil) não perguntou tudo")
	}
	var dirs []string
	s := (&Book{live: live}).Sure(func(dir string, ask func()) { dirs = append(dirs, dir); ask() })
	s.Origin("/a")
	s.FilesState("/b", []string{".env.enc"})
	if !reflect.DeepEqual(dirs, []string{"/a", "/b"}) {
		t.Fatalf("Sure passou as pastas %v", dirs)
	}
}
