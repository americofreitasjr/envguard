package phone

import (
	"os"
	"testing"
)

// publishedRelay is the address this version ships with.
var publishedRelay = CommonRelay

// Tests never reach the published relay (doc 06 §49.3).
func TestMain(m *testing.M) {
	CommonRelay = ""
	os.Exit(m.Run())
}
