package gitinfo

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/testinv"
)

// The suite fails if a test changes the real personal folder's shell files
// (issue #30).
func TestMain(m *testing.M) { os.Exit(testinv.Main(m, nil)) }
