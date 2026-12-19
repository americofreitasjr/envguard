package release

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/testinv"
)

// No answer of the approval page carries a canary value.
func TestMain(m *testing.M) {
	os.Exit(testinv.Main(m, nil))
}
