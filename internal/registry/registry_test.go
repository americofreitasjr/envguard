package registry

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signer(t *testing.T, recipient string) Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Signer{Recipient: recipient, Key: key}
}

// T105: projects, folders per machine and files with tag; names and paths
// only; each machine writes its own section.
func TestRegistryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	win, wsl := signer(t, "age1windows"), signer(t, "age1wsl")
	r := New()
	id := NewID()
	r.Projects[id] = &Project{Name: "Loja", Entry: "github.com/ana/loja", Default: "dev.env.enc"}
	r.Section(win).AddFolder(`/c/src/loja`, id)
	r.Sign(win, id)
	r.Section(wsl).AddFolder("/home/ana/src/loja", id)
	r.Sign(wsl)
	if err := r.Save(dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, File))
	for _, want := range []string{`"nome": "Loja"`, `"entrada": "github.com/ana/loja"`, `"padrao": "dev.env.enc"`, strings.ReplaceAll(filepath.Clean("/home/ana/src/loja"), `\`, `\\`)} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("faltou %s em %s", want, data)
		}
	}
	back, exists, err := Load(dir)
	if err != nil || !exists {
		t.Fatal(err)
	}
	for _, s := range []Signer{win, wsl} {
		m, err := back.Mine(s)
		if err != nil || m == nil || len(m.Folders) != 1 {
			t.Fatalf("%s: %+v %v", s.Recipient, m, err)
		}
	}
	if !back.ProjectOK(id) {
		t.Fatal("assinatura do projeto não confere")
	}
	// One machine's write keeps the other's signature valid.
	back.Section(wsl).AddFolder("/home/ana/src/loja-2", id)
	back.Sign(wsl)
	if _, err := back.Mine(win); err != nil {
		t.Fatalf("seção do Windows quebrou com a escrita do WSL: %v", err)
	}
	if _, _, err := Load(t.TempDir()); err != nil {
		t.Fatal("registro ausente deveria ser vazio")
	}
}

// T107: a section changed outside EnvGuard, or signed with the key written in
// the file instead of this machine's, is refused.
func TestRegistryTamper(t *testing.T) {
	me := signer(t, "age1me")
	r := New()
	dev, prod := NewID(), NewID()
	r.Projects[dev] = &Project{Name: "Loja", Entry: "github.com/ana/loja"}
	r.Projects[prod] = &Project{Name: "Produção", Entry: "github.com/ana/prod"}
	r.Section(me).AddFolder("/src/loja", dev)
	r.Sign(me, dev, prod)

	r.Machines["age1me"].Folders["/src/loja"] = prod
	if _, err := r.Mine(me); !errors.Is(err, ErrTampered) {
		t.Fatalf("pasta trocada não foi notada: %v", err)
	}
	// The attacker re-signs with a key of their own and writes it in the file.
	attacker := signer(t, "age1me")
	r.Sign(attacker)
	if _, err := r.Mine(me); !errors.Is(err, ErrTampered) {
		t.Fatalf("assinatura com outra chave foi aceita: %v", err)
	}
	// A project changed outside EnvGuard only warns.
	r2 := New()
	r2.Projects[dev] = &Project{Name: "Loja", Entry: "github.com/ana/loja"}
	r2.Section(me)
	r2.Sign(me, dev)
	r2.Projects[dev].Default = "prd.env.enc"
	if r2.ProjectOK(dev) {
		t.Fatal("padrão trocado fora do EnvGuard passou na conferência")
	}
	if m, err := New().Mine(me); m != nil || err != nil {
		t.Fatal("sem seção deveria ser nil, nil")
	}
}

// T106: the most specific folder of this machine wins (monorepo).
func TestFolderFor(t *testing.T) {
	root := t.TempDir()
	api := filepath.Join(root, "api")
	_ = os.MkdirAll(filepath.Join(api, "src"), 0o755)
	r, m := New(), &Machine{Folders: map[string]string{}}
	m.AddFolder(root, "aaaaaaaaaaaaaaaa")
	m.AddFolder(api, "bbbbbbbbbbbbbbbb")
	if f, id := r.FolderFor(m, filepath.Join(api, "src")); f != api || id != "bbbbbbbbbbbbbbbb" {
		t.Fatalf("api/src → %s %s", f, id)
	}
	if f, id := r.FolderFor(m, root); f != root || id != "aaaaaaaaaaaaaaaa" {
		t.Fatalf("raiz → %s %s", f, id)
	}
	if f, _ := r.FolderFor(m, root+"-outra"); f != "" {
		t.Fatal("pasta com o mesmo prefixo não é a mesma")
	}
	if !m.RemoveFolder(api) || m.RemoveFolder(api) {
		t.Fatal("remover")
	}
}

func TestResolveAndClean(t *testing.T) {
	r := New()
	a, b := NewID(), NewID()
	r.Projects[a] = &Project{Name: "A", Entry: "local/a"}
	r.Projects[b] = &Project{Name: "B", Entry: "local/a", Into: a}
	if id, p := r.Resolve(b); id != a || p.Name != "A" {
		t.Fatalf("juntado: %s", id)
	}
	if r.ByEntry("local/a") != a {
		t.Fatal("ByEntry pegou o juntado")
	}
	r.Projects[a].Into = b
	if id, _ := r.Resolve(a); id != "" {
		t.Fatal("ciclo deveria dar vazio")
	}
	if got := CleanName("  Lo\nja\x00 "); got != "Loja" {
		t.Fatalf("CleanName = %q", got)
	}
	if _, err := Parse([]byte(`{"versao":5}`)); err == nil {
		t.Fatal("versão nova aceita")
	}
	r2, err := Parse([]byte(`{"versao":1,"projetos":{"x":{"nome":"a","entrada":"local/a"}},"maquinas":{"k":null}}`))
	if err != nil || len(r2.Projects) != 0 || len(r2.Machines) != 0 {
		t.Fatalf("entradas inválidas ficaram: %+v %v", r2, err)
	}
}

// Achado 99 da bateria de QA: Remover do cofre takes the project out of the
// registry, with the projects joined into it and this machine's folders.
func TestRemoveProject(t *testing.T) {
	r := New()
	r.Projects["aaaaaaaaaaaaaaaa"] = &Project{Name: "relatorios", Entry: "local/relatorios"}
	r.Projects["bbbbbbbbbbbbbbbb"] = &Project{Name: "antigo", Entry: "local/relatorios", Into: "aaaaaaaaaaaaaaaa"}
	r.Projects["cccccccccccccccc"] = &Project{Name: "site", Entry: "local/site"}
	m := &Machine{Folders: map[string]string{"/p/rel": "aaaaaaaaaaaaaaaa", "/p/old": "bbbbbbbbbbbbbbbb", "/p/site": "cccccccccccccccc"}}
	got := r.Remove("aaaaaaaaaaaaaaaa", m)
	if len(got) != 2 || r.Projects["aaaaaaaaaaaaaaaa"] != nil || r.Projects["bbbbbbbbbbbbbbbb"] != nil || r.Projects["cccccccccccccccc"] == nil {
		t.Fatalf("removidos %v, sobrou %v", got, r.Projects)
	}
	if len(m.Folders) != 1 || m.Folders["/p/site"] == "" {
		t.Fatalf("pastas: %v", m.Folders)
	}
	if r.Remove("zzzzzzzzzzzzzzzz", m) != nil {
		t.Fatal("removeu projeto que não existe")
	}
}

// Move takes the section and the projects with a valid signature to the new
// key, and leaves the other computers' (doc 06 §46.1).
func TestMove(t *testing.T) {
	old, other := signer(t, "age1antiga"), signer(t, "age1outro")
	neu := Signer{Recipient: "age1nova", Key: old.Key}
	r := New()
	if r.Move(old, neu) {
		t.Fatal("sem parte deste computador, nada muda")
	}
	mine, his, bad := NewID(), NewID(), NewID()
	for _, id := range []string{mine, his, bad} {
		r.Projects[id] = &Project{Name: id, Entry: "github.com/ana/" + id}
	}
	r.Section(old).AddFolder("/home/ana/loja", mine)
	r.Sign(old, mine, bad)
	r.Section(other).AddFolder("/home/ana/outra", his)
	r.Sign(other, his)
	r.Projects[bad].Name = "trocado por fora"
	if !r.Move(old, neu) {
		t.Fatal("não mudou")
	}
	if m, err := r.Mine(neu); err != nil || m == nil || m.Folders[filepath.Clean("/home/ana/loja")] != mine {
		t.Fatalf("%+v %v", m, err)
	}
	if r.Machines[old.Recipient] != nil || !r.ProjectOK(mine) || r.Projects[mine].SignedBy != neu.Recipient {
		t.Fatal("ficou com a chave antiga")
	}
	if !r.ProjectOK(his) || r.Projects[his].SignedBy != other.Recipient {
		t.Fatal("mexeu no projeto de outro computador")
	}
	if r.ProjectOK(bad) || r.Projects[bad].SignedBy == neu.Recipient {
		t.Fatal("assinou de novo um projeto alterado por fora")
	}
	r.Machines[neu.Recipient].Folders["/x"] = mine
	if r.Move(neu, old) {
		t.Fatal("assinou de novo uma parte alterada por fora")
	}
}
