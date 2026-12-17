package vault

import (
	"os"
	"path/filepath"
	"testing"
)

// T98 (file): padroes.json keeps folder -> file name only; invalid entries
// are dropped; a folder reached through a link is the same folder.
func TestDefaults(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "loja")
	_ = os.MkdirAll(proj, 0o755)
	p := DefaultsPath(filepath.Join(dir, "audit.jsonl"))
	d, err := LoadDefaults(p)
	if err != nil || len(d) != 0 {
		t.Fatalf("arquivo ausente: %v %v", d, err)
	}
	if old := d.Set(proj, "dev.env.enc"); old != "" {
		t.Fatalf("anterior = %q", old)
	}
	if err := d.Save(p); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "atalho")
	if os.Symlink(proj, link) == nil && d.Get(link) != "dev.env.enc" {
		t.Error("pasta por link não encontrada")
	}
	if old := d.Set(proj, "prd.env.enc"); old != "dev.env.enc" || len(d) != 1 {
		t.Fatalf("troca: anterior %q, %d entradas", old, len(d))
	}
	_ = os.WriteFile(p, []byte(`{"relativa":"a.env.enc","`+filepath.ToSlash(proj)+`":"../x.enc","/ok":"b.env.enc"}`), 0o600)
	d, err = LoadDefaults(p)
	if err != nil || len(d) != 1 || d["/ok"] != "b.env.enc" {
		if filepath.Separator == '/' {
			t.Fatalf("entradas inválidas mantidas: %v %v", d, err)
		}
	}
}
