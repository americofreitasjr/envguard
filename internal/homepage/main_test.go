package homepage

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/testinv"
)

// No answer of the home carries a canary value, except the export download
// (doc 01 §10.8).
func TestMain(m *testing.M) {
	phone.CommonRelay = "" // never the published relay
	os.Exit(testinv.Main(m, nil))
}
