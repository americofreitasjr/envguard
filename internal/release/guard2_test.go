package release

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// A login approved for one command does not release another: the nonce is
// the hash of the request, Argv included.
func TestOIDCGrantDoesNotCoverOtherArgv(t *testing.T) {
	t.Parallel()
	other := &request.Request{ID: "t", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"node", "outro.js"}}
	p := newFakeProvider(t, func(c *oidcClaims) { c.Nonce = other.Hash() })
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	_, err, _ := releaseWithAction(t, p, cfg, approveAction)
	assertDenied(t, err)
	if !strings.Contains(err.Error(), "nonce") {
		t.Fatalf("motivo inesperado: %v", err)
	}
}

// On the passkey page with the authenticator app also configured, the same
// app code does not approve twice (doc 01 §10.6, LastStep).
func TestPasskeyPageCodeNotReused(t *testing.T) {
	p := registerTest(t, passkeytest.New(), keystore.PasskeyComputer, "Notebook")
	cfg := keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, Passkeys: []keystore.Passkey{p}, TimeoutSec: 5}
	code, _ := totp.Code(testTOTPSecret, totpNow)
	var last int64 // what the audit would give after each approval
	release := func(action func(t *testing.T, u string)) (*Grant, error) {
		var wg sync.WaitGroup
		o := &Passkey{
			Config: cfg,
			UserID: pkUser,
			OpenBrowser: func(u string) error {
				wg.Add(1)
				go func() { defer wg.Done(); action(t, u) }()
				return nil
			},
			Out:      &bytes.Buffer{},
			Now:      func() time.Time { return totpNow },
			LastStep: func() int64 { return last },
		}
		req := &request.Request{ID: "pk", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"npm", "run", "dev"}}
		g, err := o.Release(context.Background(), req)
		wg.Wait()
		return g, err
	}

	g, err := release(func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if body := postCode(t, c, u, extractCSRF(t, page), code); !strings.Contains(body, "Autorizado") {
			t.Errorf("primeiro uso do código não autorizou: %s", body)
		}
	})
	if err != nil || g.Method != keystore.MethodTOTP || g.TOTPStep != totp.Step(totpNow) {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
	last = g.TOTPStep

	_, err = release(func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if body := postCode(t, c, u, csrf, code); !strings.Contains(body, "Código incorreto ou já usado") {
			t.Errorf("o mesmo código foi aceito de novo: %s", body)
		}
		for i := 1; i < MaxCodeAttempts; i++ {
			postCode(t, c, u, csrf, code)
		}
	})
	assertDenied(t, err)
}
