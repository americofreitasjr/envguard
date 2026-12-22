package release

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

const testHome = "http://127.0.0.1:47613/h/0123abcd/volta"

// releaseBack is releaseTOTP with Back: the home's address is given only for
// the page that was opened, as the home's Window does (doc 06 §27.3).
func releaseBack(t *testing.T, home string, action func(t *testing.T, pageURL string)) (*Grant, error) {
	t.Helper()
	var wg sync.WaitGroup
	var mu sync.Mutex
	opened := ""
	o := &TOTP{
		Config: keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 5},
		OpenBrowser: func(u string) error {
			mu.Lock()
			opened = u
			mu.Unlock()
			wg.Add(1)
			go func() { defer wg.Done(); action(t, u) }()
			return nil
		},
		Back: func(u string) string {
			mu.Lock()
			defer mu.Unlock()
			if u != opened {
				return ""
			}
			return home
		},
		Out: &bytes.Buffer{},
		Now: func() time.Time { return totpNow },
	}
	req := &request.Request{ID: "t", Op: "edit", File: "/tmp/x.env.enc", FileSHA256: "00"}
	g, err := o.Release(context.Background(), req)
	wg.Wait()
	return g, err
}

// T117 (doc 06 §27.3, approval page): when the page went to the home's window,
// Negar and Autorizar go back to the home instead of closing the window. The
// address is the one the process gave (Back), never one sent by the page; the
// way back is a page (JSON for the script, meta refresh without it), never a
// redirect of the form to another port, which the form-action 'self' of the
// CSP blocks in Chromium browsers.
func TestSameWindowGoesBack(t *testing.T) {
	refresh := `<meta http-equiv="refresh" content="1;url=` + testHome + `">`
	// Negar by the script: JSON with "volta"; a "volta" posted by the page is ignored.
	_, err := releaseBack(t, testHome, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		d := postFetch(t, c, u+"/deny", url.Values{"csrf": {csrf}, "volta": {"http://evil.example/"}})
		if d.Result != "negado" || d.Back != testHome {
			t.Errorf("negar: %+v", d)
		}
	})
	assertDenied(t, err)

	// Negar without script: the result page goes back by itself.
	_, err = releaseBack(t, testHome, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		resp := mustPostForm(t, c, u+"/deny", url.Values{"csrf": {csrf}, "volta": {"http://evil.example/"}}, http.StatusOK)
		csp := resp.Header.Get("Content-Security-Policy")
		b := bodyString(t, resp)
		if !strings.Contains(b, refresh) || !strings.Contains(b, `<a href="`+testHome+`">Voltar ao EnvGuard</a>`) || strings.Contains(b, "Pode fechar") || strings.Contains(b, "evil") {
			t.Errorf("página de resultado sem a volta: %s", b)
		}
		if !strings.Contains(csp, "form-action 'self'") || strings.Contains(csp, "navigate-to") {
			t.Errorf("CSP inesperado: %s", csp)
		}
	})
	assertDenied(t, err)

	// Autorizar without script: back to the home too.
	code, _ := totp.Code(testTOTPSecret, totpNow)
	g, err := releaseBack(t, testHome, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if b := postCode(t, c, u, csrf, code); !strings.Contains(b, "Autorizado") || !strings.Contains(b, refresh) {
			t.Errorf("autorizar: %s", b)
		}
	})
	if err != nil || g == nil {
		t.Fatalf("grant=%v err=%v", g, err)
	}
}

// Without the home's window (a request from the terminal) or with an address
// that is not a page of this computer, nothing changes: the page closes itself.
func TestSameWindowOnlyWhenHanded(t *testing.T) {
	for _, home := range []string{"", "https://evil.example/volta", "http://127.0.0.1:1/x\"><script>", "http://127.0.0.1:/x", "http://127.0.0.1:12ab/x"} {
		_, err := releaseBack(t, home, func(t *testing.T, u string) {
			c := noRedirectClient()
			csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
			if d := postFetch(t, c, u+"/deny", url.Values{"csrf": {csrf}}); d.Back != "" {
				t.Errorf("%q: volta %q", home, d.Back)
			}
		})
		assertDenied(t, err)
	}
	code, _ := totp.Code(testTOTPSecret, totpNow)
	_, err := releaseBack(t, "", func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if b := postCode(t, c, u, csrf, code); !strings.Contains(b, "Autorizado. Pode fechar esta janela.") || strings.Contains(b, "refresh") {
			t.Errorf("sem a home: %s", b)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !LocalPage(testHome) || !LocalPage("http://localhost:4000/a/x") || LocalPage("http://127.0.0.1:4000") || LocalPage("http://example.com:80/") {
		t.Fatal("LocalPage")
	}
}
