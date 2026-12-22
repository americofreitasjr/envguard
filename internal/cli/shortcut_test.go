package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/update"
)

// T256 (doc 06 §42): the update and Desinstalar follow only EnvGuard's own
// eg; another program with that name is never replaced nor removed.
func TestT256OwnShortcut(t *testing.T) {
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	cli, eg := filepath.Join(dir, "envguard.exe"), filepath.Join(dir, "eg.exe")
	write(cli, "v1")
	targets := []update.Target{{Path: cli, Data: []byte("v2")}}
	if slices.Contains(programFiles(cli), eg) || len(withShortcut(targets)) != 1 {
		t.Fatal("sem atalho, listou um")
	}
	write(eg, "outro programa")
	if slices.Contains(programFiles(cli), eg) || len(withShortcut(targets)) != 1 {
		t.Fatal("o eg de outro programa entrou na lista")
	}
	write(eg, "v1")
	if !slices.Contains(programFiles(cli), eg) {
		t.Fatalf("programFiles sem o atalho: %q", programFiles(cli))
	}
	got := withShortcut(targets)
	if len(got) != 2 || got[1].Path != eg || string(got[1].Data) != "v2" {
		t.Fatalf("atualização sem o atalho: %v", got)
	}
	if _, err := update.InstallAll(got); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(eg); string(b) != "v2" {
		t.Fatal("o atalho ficou na versão anterior")
	}
	// Run by the short name, it is the same installation.
	if c, _, ok := instance.Executables(eg); !ok || c != cli {
		t.Fatalf("Executables(eg) = %q", c)
	}
	if runtime.GOOS == "windows" {
		return
	}
	unix := t.TempDir()
	cli, eg = filepath.Join(unix, "envguard"), filepath.Join(unix, "eg")
	write(cli, "v1")
	write(eg, "v1") // the same content, but not a link: not EnvGuard's
	if slices.Contains(programFiles(cli), eg) {
		t.Fatal("arquivo comum chamado eg entrou na lista")
	}
	_ = os.Remove(eg)
	if err := os.Symlink("envguard", eg); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(programFiles(cli), eg) {
		t.Fatal("o link eg ficou fora da lista")
	}
	_ = os.Remove(eg)
	if err := os.Symlink("/usr/bin/true", eg); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(programFiles(cli), eg) {
		t.Fatal("link para outro programa entrou na lista")
	}
}
