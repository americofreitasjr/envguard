package request

import (
	"path/filepath"
	"reflect"
	"testing"
)

// fakeGit answers like the home's cache: what it knows, and nothing else.
type fakeGit struct {
	repos map[string]GitRepo
	heads map[string][]byte // root + "|" + rel; a nil value: not in HEAD
	asked int
}

func (f *fakeGit) Repo(dir string) (GitRepo, bool) {
	f.asked++
	r, ok := f.repos[dir]
	return r, ok
}

func (f *fakeGit) HeadFile(root, rel string) ([]byte, bool) {
	f.asked++
	d, ok := f.heads[root+"|"+rel]
	return d, ok
}

// NewWith and SetProjectWith take the git details from the Git given (the
// home's cache, doc 06 §25.8): with an answer, the request carries it; with
// none, it goes without the details, never asking git. T206–T207.
func TestNewWithGivenGit(t *testing.T) {
	dir := t.TempDir()
	real, _ := filepath.EvalSymlinks(dir)
	file := filepath.Join(dir, ".env.enc")
	cur := encFile("", "A", "1", "B", "2")
	writeT(t, file, cur)
	restore := SetAround(func(func()) { t.Fatal("perguntou ao git") })
	defer restore()

	// Nothing known: no git details, no comparison.
	r, err := NewWith("edit", file, nil, &fakeGit{})
	if err != nil || r.ProjectRoot != "" || r.GitRemote != "" || r.EncUncommitted || r.FileSHA256 == "" {
		t.Fatalf("sem resposta: %+v, %v", r, err)
	}

	dirty := make([]string, 25)
	for i := range dirty {
		dirty[i] = "f"
	}
	g := &fakeGit{
		repos: map[string]GitRepo{dir: {Root: real, Remote: "git@github.com:acme/loja.git", Head: "abc", Dirty: dirty}},
		heads: map[string][]byte{real + "|.env.enc": encFile("", "A", "1", "B", "3", "C", "4")},
	}
	r, err = NewWith("edit", file, nil, g)
	if err != nil {
		t.Fatal(err)
	}
	if r.ProjectRoot != real || r.GitRemote != "git@github.com:acme/loja.git" || r.GitHead != "abc" || !r.GitDirty || len(r.DirtyFiles) != 20 {
		t.Fatalf("detalhes do git: %+v", r)
	}
	if !r.EncUncommitted || !reflect.DeepEqual(r.ChangedVars, []string{"~B", "-C"}) {
		t.Fatalf("comparação com o último commit: %v %v", r.EncUncommitted, r.ChangedVars)
	}
	// The same content as the last commit; and a file not in it.
	g.heads[real+"|.env.enc"] = cur
	if r, _ = NewWith("edit", file, nil, g); r.EncUncommitted {
		t.Fatal("igual ao último commit e dado como alterado")
	}
	g.heads = map[string][]byte{real + "|.env.enc": nil}
	if r, _ = NewWith("edit", file, nil, g); !r.EncUncommitted {
		t.Fatal("fora do último commit e dado como commitado")
	}

	// SetProjectWith: the project's folder, known or not.
	proj := t.TempDir()
	r.SetProjectWith(proj, "", "x/.env.enc", &fakeGit{})
	if r.ProjectRoot != proj || r.GitRemote != "" || r.GitHead != "" || r.GitDirty {
		t.Fatalf("projeto sem resposta: %+v", r)
	}
	r.SetProjectWith(proj, "", "x/.env.enc", &fakeGit{repos: map[string]GitRepo{proj: {Root: proj, Remote: "r", Head: "h"}}})
	if r.GitRemote != "r" || r.GitHead != "h" || !r.EncUncommitted {
		t.Fatalf("projeto com resposta: %+v", r)
	}

	// NewBatchWith uses the Git given too.
	b, err := NewBatchWith("delete", []string{file}, nil, g)
	if err != nil || b.GitRemote != "git@github.com:acme/loja.git" || len(b.Files) != 1 {
		t.Fatalf("lote: %+v, %v", b, err)
	}
}
