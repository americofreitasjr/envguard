package audit

import (
	"os"
	"testing"
)

// Tests never write to the real Windows Event Log.
func TestMain(m *testing.M) {
	MirrorEnabled = false
	os.Exit(m.Run())
}
