package cli

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// Tests never write to the real Windows Event Log.
// Nor to the user's real vault: tests that do not set App.VaultPath use a
// throwaway folder.
func TestMain(m *testing.M) {
	audit.MirrorEnabled = false
	dir, err := os.MkdirTemp("", "envguard-cofre-teste")
	if err != nil {
		panic(err)
	}
	os.Setenv("ENVGUARD_VAULT", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
