package registry

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// T382 (registry): the application is of the project and the folder, of each
// computer; both are signed, and the file is version 4 only while some exist.
func TestT382FilesSignedAndVersioned(t *testing.T) {
	r, me := New(), signer(t, "age1a")
	m := r.Section(me)
	id, api := NewID(), filepath.Join(t.TempDir(), "api")
	p := &Project{Name: "Loja", Entry: "local/loja"}
	r.Projects[id] = p
	p.SetApp("dev.env.enc", "")
	if p.Files != nil {
		t.Error("sem aplicação, o arquivo entrou no registro")
	}
	r.Sign(me, id)
	p.SetApp("dev.env.enc", "site")
	p.SetApp("prd.env.enc", "api")
	p.SetApp("hml.env.enc", "api")
	if r.ProjectOK(id) {
		t.Error("a assinatura do projeto não cobre a aplicação")
	}
	if !p.HasApps() || p.App("prd.env.enc") != "api" || !slices.Equal(p.Apps(), []string{"api", "site"}) {
		t.Errorf("aplicações: %v", p.Apps())
	}
	r.SetFileFolder(m, id, "prd.env.enc", api+string(filepath.Separator))
	r.SetFileFolder(m, id, "solto.env.enc", "")
	r.Sign(me, id)
	data, _ := r.Marshal()
	got, err := Parse(data)
	if err != nil || !strings.Contains(string(data), `"versao": 4`) || !got.ProjectOK(id) {
		t.Fatalf("%v\n%s", err, data)
	}
	gm, err := got.Mine(me)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := got.FileFolder(gm, id, "prd.env.enc"); !ok || f != api {
		t.Errorf("pasta: %q %v", f, ok)
	}
	if f, ok := got.FileFolder(gm, id, "solto.env.enc"); !ok || f != "" {
		t.Error("deixar sem pasta não foi guardado")
	}
	if _, ok := got.FileFolder(gm, id, "dev.env.enc"); ok {
		t.Error("um arquivo sem pasta própria tem uma")
	}
	if got.FolderOwner(gm, api) != id || got.FolderOwner(gm, filepath.Dir(api)) != "" || gm.HasFolder(api) {
		t.Error("de quem é a pasta")
	}
	if !slices.Equal(got.PlacedAt(gm, id, api), []string{"prd.env.enc"}) || !slices.Equal(got.FileFolders(gm, id), []string{api}) || got.PlacedAt(gm, "x", api) != nil || got.FileFolders(gm, "x") != nil {
		t.Error("arquivos por pasta")
	}
	// Renamed, the file keeps its application and its folder.
	gp := got.Projects[id]
	if !gp.MoveFile("prd.env.enc", "dev.env.enc") || gp.App("dev.env.enc") != "api" || gp.App("prd.env.enc") != "" || gp.MoveFile("nada", "nada2") {
		t.Error("renomear")
	}
	if f, _ := got.FileFolder(gm, id, "dev.env.enc"); f != api {
		t.Error("renomear perdeu a pasta")
	}
	gp.TakeFile("dev.env.enc", FileInfo{ID: "x", App: "outra"})
	gp.TakeFile("novo.env.enc", FileInfo{ID: "y", App: "fila"})
	if gp.App("dev.env.enc") != "api" || gp.App("novo.env.enc") != "fila" {
		t.Error("juntar trocou uma aplicação que já havia")
	}
	got.FollowProject(gm, id, "dev.env.enc")
	got.FollowProject(gm, id, "solto.env.enc")
	if gm.Files != nil {
		t.Errorf("sobrou %v", gm.Files)
	}
	for f := range gp.Files {
		gp.DropFile(f)
	}
	if gp.Files != nil || gp.HasApps() || gp.DropFile("nada") {
		t.Error("tirar")
	}
	got.Sign(me, id)
	if data, _ = got.Marshal(); !strings.Contains(string(data), `"versao": 1`) {
		t.Errorf("sem aplicações, a versão não volta:\n%s", data)
	}
}

// T394 (registry): the secure files of a project are signed; one in the vault
// is enough for the older versions to refuse the file.
func TestT394SafeSignedAndVersioned(t *testing.T) {
	r, me := New(), signer(t, "age1a")
	r.Section(me)
	id := NewID()
	p := &Project{Name: "Loja", Entry: "local/loja"}
	r.Projects[id] = p
	r.Sign(me, id)
	p.AttachSafe("b", "a", "b", "")
	if !slices.Equal(p.Safe, []string{"a", "b"}) || r.ProjectOK(id) {
		t.Errorf("anexar: %v, assinatura vale: %v", p.Safe, r.ProjectOK(id))
	}
	r.Sign(me, id)
	if data, _ := r.Marshal(); !strings.Contains(string(data), `"versao": 4`) {
		t.Error("versão com arquivos seguros no projeto")
	}
	if !p.DetachSafe("a") || p.DetachSafe("a") || !p.DetachSafe("b") || p.Safe != nil {
		t.Error("tirar")
	}
	r.Safe = true
	r.Sign(me, id)
	data, _ := r.Marshal()
	if got, err := Parse(data); err != nil || !got.Safe || !strings.Contains(string(data), `"versao": 4`) {
		t.Errorf("%v\n%s", err, data)
	}
}
