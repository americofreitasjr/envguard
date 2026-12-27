package release

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/testinv"
)

// No answer of the approval page carries a canary value.
func TestMain(m *testing.M) {
	phone.CommonRelay = "" // never the published relay
	os.Exit(testinv.Main(m, nil))
}
