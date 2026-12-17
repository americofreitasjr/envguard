package release

import (
	"os"

	"github.com/americofreitasjr/envguard/internal/appwindow"
)

// DefaultOpenBrowser opens a page in the EnvGuard application window (doc 06
// §18), or in the default browser when no compatible browser is found.
func DefaultOpenBrowser(url string) error {
	return appwindow.Open(url, appwindow.Options{Warn: os.Stderr})
}
