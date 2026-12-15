package cli

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// Tests never write to the real Windows Event Log.
func TestMain(m *testing.M) {
	audit.MirrorEnabled = false
	os.Exit(m.Run())
}
