package audit

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/testinv"
)

// Tests never write to the real Windows Event Log, nor to the real personal
// folder (issue #30).
func TestMain(m *testing.M) {
	MirrorEnabled = false
	os.Exit(testinv.Main(m, nil))
}
