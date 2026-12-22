package release

import (
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// T223: in the window of the EnvGuard (marked by ?janela=1), the Google
// login does not open in the window: it goes to the default browser, where
// the approval ends; the window only says so (doc 06 §39.2).
func TestT223GoogleLoginLeavesWindow(t *testing.T) {
	var mu sync.Mutex
	var outside []string
	old := openOutside
	openOutside = func(u string) error { mu.Lock(); outside = append(outside, u); mu.Unlock(); return nil }
	defer func() { openOutside = old }()

	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	action := func(t *testing.T, pageURL string) {
		client := noRedirectClient()
		u, _ := url.Parse(pageURL)
		base := u.Scheme + "://" + u.Host
		resp := mustGet(t, client, appwindow.MarkWindow(pageURL), http.StatusOK)
		if resp == nil {
			return
		}
		var mark *http.Cookie
		for _, c := range resp.Cookies() {
			if c.Name == appwindow.WindowCookie {
				mark = c
			}
		}
		csrf := extractCSRF(t, bodyString(t, resp))
		if mark == nil || csrf == "" {
			t.Errorf("sem a marca da janela (%v) ou sem csrf", mark)
			return
		}
		req, _ := http.NewRequest("POST", base+"/a/"+path.Base(u.Path)+"/approve", strings.NewReader(url.Values{"csrf": {csrf}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(mark)
		resp, err := client.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		body := bodyString(t, resp)
		mu.Lock()
		got := append([]string(nil), outside...)
		mu.Unlock()
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "abriu no seu navegador") || len(got) != 1 {
			t.Errorf("janela: %d %q fora=%q", resp.StatusCode, body, got)
			return
		}
		// The browser follows the login, without the mark.
		resp = mustGet(t, client, got[0], http.StatusFound)
		if resp == nil {
			return
		}
		loc := resp.Header.Get("Location")
		drain(resp)
		if resp = mustGet(t, client, loc, http.StatusOK); resp != nil {
			drain(resp)
		}
	}
	grant, err, _ := releaseWithAction(t, p, cfg, action)
	if err != nil || grant == nil {
		t.Fatalf("Release: %v %v", grant, err)
	}
}
