package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/notify"
)

// Tests never write to the real Windows Event Log.
// Nor to the user's real vault: tests that do not set App.VaultPath use a
// throwaway folder. Nor to the real profile of the EnvGuard window.
func TestMain(m *testing.M) {
	audit.MirrorEnabled = false
	// Nor show real approval notices or touch their registration (doc 06 §19).
	systemNotify = func(context.Context, notify.Notice, func(string) error) error { return notify.ErrUnsupported }
	noticeRegistrationFor = func() noticeReg { return noticeReg{} }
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
