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
		// T160: the same code says it was used, as many times as sent, and
		// never approves; the request still waits until Negar.
		for i := 0; i < MaxCodeAttempts+1; i++ {
			if body := postCode(t, c, u, csrf, code); !strings.Contains(body, "Este código já foi usado") {
				t.Errorf("o mesmo código foi aceito de novo: %s", body)
			}
		}
		drain(mustPostForm(t, c, u+"/deny", url.Values{"csrf": {csrf}}, http.StatusOK))
	})
	assertDenied(t, err)
}

// The words of the methods follow the configuration: never "código ou login"
// fixed (reteste).
func TestMethodWords(t *testing.T) {
	pk := []keystore.Passkey{{ID: []byte("p")}}
	for _, c := range []struct {
		cfg        keystore.Config
		words, ask string
	}{
		{keystore.Config{Method: keystore.MethodOIDC}, "login", "o login"},
		{keystore.Config{Method: keystore.MethodTOTP}, "código", "o código do app"},
		{keystore.Config{Method: keystore.MethodTOTP, Passkeys: pk}, "código ou passkey", "o código do app ou a passkey"},
		{keystore.Config{Method: keystore.MethodOIDC, Passkeys: pk}, "login ou passkey", "o login ou a passkey"},
	} {
		if got := MethodWords(c.cfg); got != c.words {
			t.Errorf("MethodWords(%s) = %q, queria %q", c.cfg.Method, got, c.words)
		}
		if got := MethodAsk(c.cfg); got != c.ask {
			t.Errorf("MethodAsk(%s) = %q, queria %q", c.cfg.Method, got, c.ask)
		}
	}
}

// The Confirm page and the reauth subject name the method of this computer.
func TestConfirmAndReauthWordsFollowMethod(t *testing.T) {
	last := time.Now().Add(-time.Minute)
	var wg sync.WaitGroup
	o := &Confirm{
		Config:   keystore.Config{Method: keystore.MethodOIDC, TimeoutSec: 5},
		LastAuth: last,
		Window:   15 * time.Minute,
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := noRedirectClient()
				page := bodyString(t, mustGet(t, c, u, http.StatusOK))
				if !strings.Contains(page, "Sem novo login até") || strings.Contains(page, "código") {
					t.Error("a confirmação com login fala em código")
				}
				mustPostForm(t, c, u+"/approve", url.Values{"csrf": {extractCSRF(t, page)}}, http.StatusOK)
			}()
			return nil
		},
		Out: &bytes.Buffer{},
	}
	req := &request.Request{ID: "c", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"npm", "test"}}
	if _, err := o.Release(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	reauth, err := request.NewNoFile("config", []string{"config", "reauth", "15 minutos"})
	if err != nil {
		t.Fatal(err)
	}
	if d := pageData(reauth, "x", "y"); d.Subject != "Mudar o tempo sem novo login" {
		t.Errorf("assunto com login: %q", d.Subject)
	}
	d := pageData(reauth, "x", "y")
	d.TOTP = true
	setAuthWords(&d, reauth)
	if d.Subject != "Mudar o tempo sem novo código" {
		t.Errorf("assunto com código: %q", d.Subject)
	}
}
