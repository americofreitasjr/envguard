package setup

import (
	"os"
	"testing"

	"github.com/americofreitasjr/envguard/internal/phone"
)

// Tests never reach the published relay (doc 06 §49.3).
func TestMain(m *testing.M) {
	phone.CommonRelay = ""
	os.Exit(m.Run())
}
