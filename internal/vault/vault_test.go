package vault

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

func needGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
}

func TestNormalizeRemote(t *testing.T) {
	same := []string{
		"git@github.com:Voce/api.git",
		"https://github.com/Voce/api.git",
		"https://user:tok@GitHub.com/Voce/api",
		"ssh://git@github.com:22/Voce/api.git",
		"github.com:Voce/api/",
	}
	for _, s := range same {
		if got := NormalizeRemote(s); got != "github.com/Voce/api" {
			t.Errorf("NormalizeRemote(%q) = %q", s, got)
		}
	}
	if got := NormalizeRemote("https://gitlab.com/g/sub/proj.git"); got != "gitlab.com/g/sub/proj" {
		t.Errorf("subgrupo: %q", got)
	}
	for _, s := range []string{"", "/srv/git/api.git", `C:\repos\api`, "../api", "file:///srv/api", "https://host/../x", "https://host"} {
		if got := NormalizeRemote(s); got != "" {
			t.Errorf("NormalizeRemote(%q) = %q, want empty", s, got)
		}
	}
	if !ValidEntry("github.com/voce/api") || ValidEntry("local/..") || ValidEntry("x") || ValidEntry("a//b") {
		t.Error("ValidEntry")
	}
	if LocalEntry("meus scripts") != "local/meus_scripts" || LocalEntry("..") != "" {
		t.Error("LocalEntry")
	}
}

func TestLinks(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "proj")
	_ = os.MkdirAll(filepath.Join(proj, "sub"), 0o700)
	path := filepath.Join(dir, "state", "ligacoes.json")
	l, err := LoadLinks(path)
	if err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	l["local/proj"] = proj
	l["../fora"] = proj // ignorada ao carregar
	if err := l.Save(path); err != nil {
		t.Fatal(err)
	}
	l2, err := LoadLinks(path)
	if err != nil || len(l2) != 1 {
		t.Fatal(l2, err)
	}
	if e, f := l2.EntryFor(filepath.Join(proj, "sub")); e != "local/proj" || f != proj {
		t.Errorf("EntryFor = %q %q", e, f)
	}
	if e, _ := l2.EntryFor(dir); e != "" {
		t.Errorf("EntryFor fora = %q", e)
	}
}

func encFile(t *testing.T, recips []age.Recipient, strs []string, kv ...string) *envfile.File {
	t.Helper()
	f := &envfile.File{Recipients: strs}
	for i := 0; i < len(kv); i += 2 {
		if err := f.Set(kv[i], kv[i+1], recips); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestMergeEnc(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	rs := []age.Recipient{id.Recipient()}
	strs := []string{id.Recipient().String()}
	base := encFile(t, rs, strs, "A", "EGCAN-0000000000000001", "B", "EGCAN-0000000000000002", "C", "EGCAN-0000000000000003")
	baseB := base.MarshalEnc()

	ours, _ := envfile.ParseEnc(baseB)
	_ = ours.Set("A", "EGCAN-00000000000000a1", rs)
	theirs, _ := envfile.ParseEnc(baseB)
	_ = theirs.Set("B", "EGCAN-00000000000000b2", rs)
	theirs.Delete("C")
	_ = theirs.Set("D", "EGCAN-00000000000000d4", rs)

	merged, c := MergeEnc(baseB, ours.MarshalEnc(), theirs.MarshalEnc())
	if c != nil {
		t.Fatalf("conflito inesperado: %+v", c)
	}
	m, err := envfile.ParseEnc(merged)
	if err != nil {
		t.Fatal(err)
	}
	kvs, err := m.DecryptAll(id)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range kvs {
		got[kv.Key] = kv.Value
	}
	want := map[string]string{"A": "EGCAN-00000000000000a1", "B": "EGCAN-00000000000000b2", "D": "EGCAN-00000000000000d4"}
	if len(got) != len(want) {
		t.Fatalf("merge = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("merge = %v", got)
		}
	}

	// Same variable on both sides: conflict naming only the variable.
	t2, _ := envfile.ParseEnc(baseB)
	_ = t2.Set("A", "EGCAN-00000000000000a9", rs)
	_, c = MergeEnc(baseB, ours.MarshalEnc(), t2.MarshalEnc())
	if c == nil || len(c.Vars) != 1 || c.Vars[0] != "A" {
		t.Fatalf("conflito = %+v", c)
	}
	if strings.Contains(c.Why+strings.Join(c.Vars, ""), "EGCAN") {
		t.Fatal("valor no conflito")
	}

	// Different recipients with both sides changed: conflict.
	id2, _ := age.GenerateX25519Identity()
	t3, _ := envfile.ParseEnc(baseB)
	if err := t3.Reencrypt(id, append(strs, id2.Recipient().String())); err != nil {
		t.Fatal(err)
	}
	if _, c = MergeEnc(baseB, ours.MarshalEnc(), t3.MarshalEnc()); c == nil {
		t.Fatal("recipients diferentes deveriam conflitar")
	}
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(context.Background(), dir, nil, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func writeEnc(t *testing.T, r *Repo, rel string, f *envfile.File) string {
	t.Helper()
	p := filepath.Join(r.Dir, filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, f.MarshalEnc(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// T57, T58, T59: push on commit, explicit URL, merge by variable and conflicts.
func TestSyncTwoMachines(t *testing.T) {
	needGit(t)
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	run(t, "", "init", "-q", "--bare", bare)

	a := &Repo{Dir: filepath.Join(tmp, "a"), Remote: bare}
	if err := a.Ensure(); err != nil {
		t.Fatal(err)
	}
	if st := a.Status(); st.Pending == 0 || st.LastCommit != "criar cofre" {
		t.Fatalf("status inicial: %+v", st)
	}
	id, _ := age.GenerateX25519Identity()
	rs := []age.Recipient{id.Recipient()}
	strs := []string{id.Recipient().String()}
	rel := "github.com/voce/api/.env.enc"
	f := encFile(t, rs, strs, "A", "EGCAN-0000000000000001", "B", "EGCAN-0000000000000002")
	writeEnc(t, a, rel, f)
	if err := a.Commit("init "+rel, []string{rel}); err != nil {
		t.Fatal(err)
	}
	if err := a.PushQuiet(); err != nil {
		t.Fatal(err)
	}
	if st := a.Status(); st.Pending != 0 {
		t.Fatalf("pendente após push: %d", st.Pending)
	}
	// The message names the operation and path only.
	if msg := run(t, a.Dir, "log", "-1", "--format=%B"); strings.Contains(msg, "EGCAN") || strings.Contains(msg, "A") && strings.Contains(msg, "B=") {
		t.Fatalf("mensagem de commit: %q", msg)
	}

	// T58: a remote planted in .git/config is ignored.
	decoy := filepath.Join(tmp, "decoy.git")
	run(t, "", "init", "-q", "--bare", decoy)
	run(t, a.Dir, "remote", "add", "origin", decoy)

	bDir := filepath.Join(tmp, "b")
	if err := Clone(context.Background(), bare, bDir); err != nil {
		t.Fatal(err)
	}
	b := &Repo{Dir: bDir, Remote: bare}

	// Different variables on each machine: joined.
	fa, _ := envfile.ParseEnc(f.MarshalEnc())
	_ = fa.Set("A", "EGCAN-00000000000000a1", rs)
	writeEnc(t, a, rel, fa)
	_ = a.Commit("edit "+rel, []string{rel})
	if err := a.PushQuiet(); err != nil {
		t.Fatal(err)
	}
	fb, _ := envfile.ParseEnc(f.MarshalEnc())
	_ = fb.Set("B", "EGCAN-00000000000000b2", rs)
	writeEnc(t, b, rel, fb)
	_ = b.Commit("edit "+rel, []string{rel})
	if err := b.Push(context.Background()); err == nil {
		t.Fatal("push sem sincronizar deveria ser recusado")
	}
	if st := b.Status(); st.Pending == 0 {
		t.Fatal("alteração deveria ficar pendente")
	}
	// PushQuiet (commits of the home: names, dar acesso) joins and pushes
	// instead of leaving the change behind (achado A1 do manual).
	if err := b.PushQuiet(); err != nil {
		t.Fatalf("PushQuiet deveria juntar e enviar: %v", err)
	}
	if st := b.Status(); st.Pending != 0 {
		t.Fatalf("pendente após PushQuiet: %d", st.Pending)
	}
	var err error
	if _, err := a.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(a.Dir, rel))
	m, _ := envfile.ParseEnc(data)
	kvs, _ := m.DecryptAll(id)
	if len(kvs) != 2 || kvs[0].Value != "EGCAN-00000000000000a1" || kvs[1].Value != "EGCAN-00000000000000b2" {
		t.Fatalf("depois do sync: %v", kvs)
	}
	if out := run(t, "", "-C", decoy, "rev-list", "--all", "--count"); out != "0" {
		t.Fatalf("push foi para o remote do .git/config: %s commits", out)
	}

	// Same variable on both machines: abort, nothing changes.
	cur, _ := envfile.ParseEnc(data)
	ca, _ := envfile.ParseEnc(cur.MarshalEnc())
	_ = ca.Set("A", "EGCAN-00000000000000a2", rs)
	writeEnc(t, a, rel, ca)
	_ = a.Commit("edit "+rel, []string{rel})
	_ = a.PushQuiet()
	cb, _ := envfile.ParseEnc(cur.MarshalEnc())
	_ = cb.Set("A", "EGCAN-00000000000000a3", rs)
	writeEnc(t, b, rel, cb)
	_ = b.Commit("edit "+rel, []string{rel})
	head := run(t, b.Dir, "rev-parse", "HEAD")
	before, _ := os.ReadFile(filepath.Join(b.Dir, rel))
	_, err = b.Sync(context.Background())
	var ce *ConflictError
	if !errors.As(err, &ce) || len(ce.Conflicts) != 1 || ce.Conflicts[0].File != rel || len(ce.Conflicts[0].Vars) != 1 || ce.Conflicts[0].Vars[0] != "A" {
		t.Fatalf("conflito esperado, veio %v", err)
	}
	if strings.Contains(err.Error(), "EGCAN") {
		t.Fatal("valor na mensagem de conflito")
	}
	after, _ := os.ReadFile(filepath.Join(b.Dir, rel))
	if run(t, b.Dir, "rev-parse", "HEAD") != head || string(after) != string(before) {
		t.Fatal("o conflito alterou o cofre")
	}
	if out := run(t, b.Dir, "status", "--porcelain"); out != "" {
		t.Fatalf("cofre sujo depois do conflito: %q", out)
	}
	// PushQuiet never resolves a conflict on its own.
	if err := b.PushQuiet(); err == nil || run(t, b.Dir, "rev-parse", "HEAD") != head {
		t.Fatalf("PushQuiet num conflito: %v", err)
	}
}

// T56 (vault side): commits include only the files of the operation.
func TestCommitOnlyNamedFiles(t *testing.T) {
	needGit(t)
	r := &Repo{Dir: filepath.Join(t.TempDir(), "cofre")}
	if err := r.Ensure(); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(r.Dir, "x"), 0o700)
	_ = os.WriteFile(filepath.Join(r.Dir, "x", ".env.enc"), []byte("A=1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(r.Dir, "y.enc"), []byte("B=2\n"), 0o644)
	if err := r.Commit("init x/.env.enc", []string{filepath.Join(r.Dir, "x", ".env.enc")}); err != nil {
		t.Fatal(err)
	}
	st := r.Status()
	if len(st.Dirty) != 1 || st.Dirty[0] != "y.enc" {
		t.Fatalf("dirty = %v", st.Dirty)
	}
	if len(st.Files) != 1 || st.Files[0] != "x/.env.enc" {
		t.Fatalf("files = %v", st.Files)
	}
	if _, ok := r.Contains(filepath.Join(r.Dir, "..", "fora")); ok {
		t.Fatal("Contains fora do cofre")
	}
}

func TestMergeEncPrefer(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	rs := []age.Recipient{id.Recipient()}
	base := encFile(t, rs, []string{id.Recipient().String()}, "A", "EGCAN-0000000000000001", "B", "EGCAN-0000000000000002")
	bb := base.MarshalEnc()
	o, _ := envfile.ParseEnc(bb)
	_ = o.Set("A", "EGCAN-00000000000000a1", rs)
	tt, _ := envfile.ParseEnc(bb)
	_ = tt.Set("A", "EGCAN-00000000000000a2", rs)
	_ = tt.Set("B", "EGCAN-00000000000000b2", rs)
	for prefer, want := range map[string]string{PreferOurs: "EGCAN-00000000000000a1", PreferTheirs: "EGCAN-00000000000000a2"} {
		m, c := MergeEncPrefer(bb, o.MarshalEnc(), tt.MarshalEnc(), prefer)
		if c != nil {
			t.Fatal(c)
		}
		f, _ := envfile.ParseEnc(m)
		kvs, _ := f.DecryptAll(id)
		if kvs[0].Value != want || kvs[1].Value != "EGCAN-00000000000000b2" {
			t.Fatalf("%s: %v", prefer, kvs)
		}
	}
}

// A file removed from a vault reached through a link (macOS /var, Windows short
// names) is still inside the vault, so its removal goes into the commit.
func TestContainsRemovedFileThroughLink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "cofre")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("sem links simbólicos aqui")
	}
	_ = os.MkdirAll(filepath.Join(real, "a-organizar"), 0o700)
	f := filepath.Join(link, "a-organizar", "dev.env.enc")
	_ = os.WriteFile(f, []byte("x"), 0o644)
	r := &Repo{Dir: real}
	if rel, ok := r.Contains(f); !ok || rel != "a-organizar/dev.env.enc" {
		t.Fatalf("antes de remover: %q %v", rel, ok)
	}
	_ = os.Remove(f)
	if rel, ok := r.Contains(f); !ok || rel != "a-organizar/dev.env.enc" {
		t.Fatalf("depois de remover: %q %v", rel, ok)
	}
}

// Achado A1 do manual: the new computer writes its name, the other gives
// access and writes another name; the sync joins both.
func TestMergeNames(t *testing.T) {
	base := []byte(`{"age1a":"DEV"}`)
	ours := []byte(`{"age1a":"DEV","age1b":"NOTEBOOK","recuperacao":"age1r"}`)
	theirs := []byte(`{"age1a":"DEV","age1b":"NOTE-CASA"}`)
	var got map[string]string
	if err := json.Unmarshal(mergeNames(base, ours, theirs), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["age1b"] != "NOTEBOOK" || got["recuperacao"] != "age1r" {
		t.Fatalf("junção = %v", got)
	}
	// A name removed on the other side (tirar acesso) goes away here too.
	got = nil
	_ = json.Unmarshal(mergeNames([]byte(`{"age1a":"DEV","age1c":"X"}`), []byte(`{"age1a":"DEV","age1c":"X","age1d":"Y"}`), []byte(`{"age1a":"DEV"}`)), &got)
	if _, ok := got["age1c"]; ok || got["age1d"] != "Y" {
		t.Fatalf("remoção = %v", got)
	}
}

// Achado A11 do manual: the git error names what failed, not git's advice.
func TestGitErrorLine(t *testing.T) {
	in := "fatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n"
	if got := gitErrorLine(in); got != "Could not read from remote repository." {
		t.Fatalf("got %q", got)
	}
	if got := gitErrorLine("hint: x\n ! [rejected] main -> main (fetch first)\nerror: failed to push some refs\n"); got != "! [rejected] main -> main (fetch first)" {
		t.Fatalf("got %q", got)
	}
	if got := gitErrorLine("algo\n"); got != "algo" {
		t.Fatalf("got %q", got)
	}
}

// A path reached by a link to a file that does not exist yet, in folders
// that do not exist yet, is inside the vault (/var -> /private/var on macOS).
func TestContainsThroughLinkNotYetCreated(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("sem link simbólico: %v", err)
	}
	r := &Repo{Dir: filepath.Join(real, "cofre")}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(link, "cofre", "github.com", "voce", "api", "web", ".env.enc")
	if rel, ok := r.Contains(p); !ok || rel != "github.com/voce/api/web/.env.enc" {
		t.Fatalf("Contains = %q, %v", rel, ok)
	}
}

// T166 (doc 06 §30.4): só um repositório sem nenhuma ref é vazio; um com só
// outras branches, ou com o main de um projeto, tem conteúdo; o main de um
// cofre é um cofre. Nada é enviado ao repositório.
func TestT166RemoteKind(t *testing.T) {
	needGit(t)
	tmp := t.TempDir()
	bare := func(name string) string {
		p := filepath.Join(tmp, name+".git")
		run(t, "", "init", "-q", "--bare", p)
		return p
	}
	push := func(remote, branch string, files map[string]string) {
		work := filepath.Join(tmp, "work-"+filepath.Base(remote)+"-"+branch)
		run(t, "", "init", "-q", work)
		for name, body := range files {
			p := filepath.Join(work, filepath.FromSlash(name))
			_ = os.MkdirAll(filepath.Dir(p), 0o700)
			_ = os.WriteFile(p, []byte(body), 0o600)
		}
		run(t, work, "add", "-A")
		run(t, work, append(append([]string{}, commitConfig...), "commit", "-q", "-m", "x")...)
		run(t, work, "push", "-q", remote, "HEAD:refs/heads/"+branch)
	}
	ctx := context.Background()
	empty := bare("vazio")
	if k, err := RemoteKind(ctx, empty); err != nil || k != RemoteEmpty {
		t.Fatalf("vazio: %v %v", k, err)
	}
	onlyDev := bare("so-dev")
	push(onlyDev, "dev", map[string]string{"README.md": "x"})
	if k, err := RemoteKind(ctx, onlyDev); err != nil || k != RemoteContent {
		t.Fatalf("só outra branch: %v %v", k, err)
	}
	project := bare("projeto")
	push(project, Branch, map[string]string{"package.json": "{}", "src/index.js": ""})
	if k, err := RemoteKind(ctx, project); err != nil || k != RemoteContent {
		t.Fatalf("projeto: %v %v", k, err)
	}
	cofre := bare("cofre")
	push(cofre, Branch, map[string]string{"LEIA-ME.txt": "x", "computadores.json": "{}", "github.com/voce/api/.env.enc": "x"})
	if k, err := RemoteKind(ctx, cofre); err != nil || k != RemoteVault {
		t.Fatalf("cofre: %v %v", k, err)
	}
	if out := run(t, "", "ls-remote", "--", empty); out != "" {
		t.Fatalf("o vazio recebeu algo: %q", out)
	}
	if _, err := RemoteKind(ctx, filepath.Join(tmp, "nao-existe.git")); err == nil {
		t.Fatal("endereço inexistente sem erro")
	}
}

// T347: when two computers decide about the same key at once, the newest
// decision stays, whoever joins the two versions (doc 06 §58).
func TestT347NewestAccessNoteWins(t *testing.T) {
	const old, late = `{"age1a":"ANA","acesso:age1x":"{\"ato\":\"entra\",\"em\":1}"}`, `{"age1a":"ANA","acesso:age1x":"{\"ato\":\"sai\",\"em\":2}"}`
	base := []byte(`{"age1a":"ANA"}`)
	for _, c := range [][2]string{{old, late}, {late, old}} {
		if got := string(mergeNames(base, []byte(c[0]), []byte(c[1]))); !strings.Contains(got, "sai") || strings.Contains(got, "entra") {
			t.Errorf("a decisão antiga venceu: %s", got)
		}
	}
	// A plain name still keeps this computer's.
	if got := string(mergeNames(base, []byte(`{"age1a":"{\"em\":1}"}`), []byte(`{"age1a":"{\"em\":2}"}`))); !strings.Contains(got, `1}`) {
		t.Errorf("nome: %s", got)
	}
}
