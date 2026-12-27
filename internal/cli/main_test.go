package cli

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/testinv"
)

// Tests never write to the real Windows Event Log.
// Nor to the user's real vault: tests that do not set App.VaultPath use a
// throwaway folder. Nor to the real profile of the EnvGuard window.
func TestMain(m *testing.M) {
	audit.MirrorEnabled = false
	phone.CommonRelay = "" // nor the published relay (doc 06 §49.3)
	// Nor show real approval notices or touch their registration (doc 06 §19).
	systemNotify = func(context.Context, notify.Notice, func(string) error) error { return notify.ErrUnsupported }
	noticeRegistrationFor = func() noticeReg { return noticeReg{} }
	startCleanup = func(cleanup) error { return nil } // nunca um processo que apaga depois do teste
	// Nor run the real gh (doc 06 §32.5): the tests that need it put a fake.
	ghProgram = "envguard-teste-sem-gh"
	dir, err := os.MkdirTemp("", "envguard-cofre-teste")
	if err != nil {
		panic(err)
	}
	os.Setenv("ENVGUARD_VAULT", dir)
	prof, err := os.MkdirTemp("", "envguard-janela-teste")
	if err != nil {
		panic(err)
	}
	os.Setenv(appwindow.ProfileEnv, filepath.Join(prof, "navegador"))
	// Nor to the user's real personal folder (~/.bashrc, ~/Downloads, ~/.config):
	// every test starts with a throwaway HOME; tests that need their own still
	// set it with t.Setenv.
	home, err := os.MkdirTemp("", "envguard-home-teste")
	if err != nil {
		panic(err)
	}
	for _, k := range []string{"HOME", "USERPROFILE"} {
		os.Setenv(k, home)
	}
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		os.Unsetenv(k)
	}
	// No canary value in an HTTP answer, except the export (download) and the
	// editor (doc 01 §10.8; see editorAnswer).
	code := testinv.Main(m, editorAnswer)
	os.RemoveAll(dir)
	os.RemoveAll(prof)
	os.RemoveAll(home)
	os.Exit(code)
}

// editorAnswer is the editor's page: it shows the values to the user who
// approved opening it, the other exception besides the export.
// It is the page of an approved continuation (/e/<id>, doc 06 §27.3) with the
// editor's form.
func editorAnswer(req *http.Request, _ *http.Response, body []byte) bool {
	return strings.HasPrefix(req.URL.Path, "/e/") && bytes.Contains(body, []byte(`<form class="card editor"`))
}
