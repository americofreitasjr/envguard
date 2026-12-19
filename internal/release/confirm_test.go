package release

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

func releaseConfirm(t *testing.T, now time.Time, action func(t *testing.T, pageURL string)) (*Grant, error) {
	t.Helper()
	var wg sync.WaitGroup
	last := time.Unix(1_800_000_000, 0)
	o := &Confirm{
		Config:   keystore.Config{Method: keystore.MethodTOTP, TimeoutSec: 5},
		LastAuth: last,
		Window:   15 * time.Minute,
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() { defer wg.Done(); action(t, u) }()
			return nil
		},
		Out: &strings.Builder{},
		Now: func() time.Time { return now },
	}
	req := &request.Request{ID: "c", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"npm", "test"}}
	g, err := o.Release(context.Background(), req)
	wg.Wait()
	return g, err
}

// T37: inside the window, the click alone approves; the page says so and asks no code.
func TestConfirmInsideWindow(t *testing.T) {
	now := time.Unix(1_800_000_000+5*60, 0)
	g, err := releaseConfirm(t, now, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if strings.Contains(page, `name="code"`) || strings.Contains(page, "Autorizar com Google") {
			t.Error("a confirmação não deve pedir código nem login")
		}
		if !strings.Contains(page, "Sem novo código até") || strings.Contains(page, "ou login") {
			t.Error("a página não avisa que está dentro da janela")
		}
		body := bodyString(t, mustPostForm(t, c, u+"/approve", url.Values{"csrf": {extractCSRF(t, page)}}, http.StatusOK))
		if !strings.Contains(body, "Autorizado") {
			t.Errorf("clique não autorizou: %s", body)
		}
	})
	if err != nil || g == nil || g.Method != MethodConfirm || g.Nonce == "" {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
	if f := g.AuditFields(); f["method"] != MethodConfirm || f["auth_time"] == "" {
		t.Fatalf("campos de auditoria: %v", f)
	}
}

// T38: a click after the window ends denies, even with the page already open.
func TestConfirmAfterWindowDenies(t *testing.T) {
	now := time.Unix(1_800_000_000+16*60, 0)
	_, err := releaseConfirm(t, now, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		mustPostForm(t, c, u+"/approve", url.Values{"csrf": {extractCSRF(t, page)}}, http.StatusOK)
	})
	assertDenied(t, err)
}

// The CSRF token is still required for the click.
func TestConfirmNeedsCSRF(t *testing.T) {
	now := time.Unix(1_800_000_000+60, 0)
	_, err := releaseConfirm(t, now, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		mustPostForm(t, c, u+"/approve", url.Values{"csrf": {"errado"}}, http.StatusForbidden)
		mustPostForm(t, c, u+"/deny", url.Values{"csrf": {extractCSRF(t, page)}}, http.StatusOK)
	})
	assertDenied(t, err)
}
