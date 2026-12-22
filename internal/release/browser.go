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

// openOutside opens a page that is not of the EnvGuard (the Google login) in
// the default browser, when the approval page is in the window of the
// EnvGuard (doc 06 §39.2). Tests replace it.
var openOutside = appwindow.OpenDefault
