package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
)

// Tests never write to the real Windows Event Log.
// Nor to the user's real vault: tests that do not set App.VaultPath use a
// throwaway folder. Nor to the real profile of the EnvGuard window.
func TestMain(m *testing.M) {
	audit.MirrorEnabled = false
	dir, err := os.MkdirTemp("", "envguard-cofre-teste")
	if err != nil {
		panic(err)
	}
	os.Setenv("ENVGUARD_VAULT", dir)
	prof, err := os.MkdirTemp("", "envguard-janela-teste")
	if err != nil {
		panic(err)
	}
	os.Setenv(appwindow.ProfileEnv, filepath.Join(prof, "navegador"))
	code := m.Run()
	os.RemoveAll(dir)
	os.RemoveAll(prof)
	os.Exit(code)
}
