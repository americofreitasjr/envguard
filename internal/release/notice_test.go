package release

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// postFetch posts like approve.js does and decodes the JSON answer.
func postFetch(t *testing.T, c *http.Client, u string, form url.Values) decision {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(fetchHeader, "fetch")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", u, err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("resposta não é JSON (%d, %s)", resp.StatusCode, ct)
	}
	var d decision
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		t.Fatal(err)
	}
	return d
}

func status(t *testing.T, c *http.Client, page string) bool {
	t.Helper()
	b := bodyString(t, mustGet(t, c, page+"/estado", http.StatusOK))
	var st struct {
		Waiting *bool `json:"esperando"`
	}
	if err := json.Unmarshal([]byte(b), &st); err != nil || st.Waiting == nil {
		t.Fatalf("estado: %q", b)
	}
	if strings.Contains(b, "npm") || strings.Contains(b, "x.env") {
		t.Fatalf("estado revela o pedido: %s", b)
	}
	return *st.Waiting
}

// The script on the page is the one the CSP allows by hash, and no other.
func TestApprovePageScriptHash(t *testing.T) {
	_, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		resp := mustGet(t, c, u, http.StatusOK)
		csp := resp.Header.Get("Content-Security-Policy")
		page := bodyString(t, resp)
		scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(page, -1)
		if len(scripts) != 1 {
			t.Fatalf("%d scripts na página", len(scripts))
		}
		sum := sha256.Sum256([]byte(scripts[0][1]))
		want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "';"
		if !strings.Contains(csp, want) || !strings.Contains(csp, "connect-src 'self'") || strings.Contains(csp, "unsafe-inline' 'sha") || strings.Contains(csp, "script-src 'unsafe") {
			t.Errorf("CSP %q sem %q", csp, want)
		}
		if strings.Count(page, "data-decide>") != 2 {
			t.Errorf("formulários com envio por script: %d", strings.Count(page, "data-decide>"))
		}
		drain(mustPostForm(t, c, u+"/deny", url.Values{"csrf": {extractCSRF(t, page)}}, http.StatusOK))
	})
	assertDenied(t, err)
}

// T85: with the authenticator app, Autorizar by fetch answers JSON without
// changing page; a wrong code keeps the page; the status says when it ends.
func TestTOTPFetchApprove(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	g, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if !status(t, c, u) {
			t.Error("estado: devia esperar")
		}
		d := postFetch(t, c, u+"/approve", url.Values{"csrf": {csrf}, "code": {"000000"}})
		if d.Result != "tentar" || d.AttemptsLeft != 2 || d.Message == "" {
			t.Errorf("código errado: %+v", d)
		}
		d = postFetch(t, c, u+"/approve", url.Values{"csrf": {csrf}, "code": {code}})
		if d.Result != "autorizado" || d.Title != "Autorizado" {
			t.Errorf("código certo: %+v", d)
		}
	})
	if err != nil || g == nil {
		t.Fatalf("grant=%v err=%v", g, err)
	}
}

func TestTOTPFetchDeny(t *testing.T) {
	_, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if d := postFetch(t, c, u+"/deny", url.Values{"csrf": {csrf}}); d.Result != "negado" || d.Title != "Negado" {
			t.Errorf("negar: %+v", d)
		}
	})
	assertDenied(t, err)
}

// T85: without the script, the form works and the page stays with the result.
func TestTOTPFormStillWorks(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	_, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if b := postCode(t, c, u, csrf, code); !strings.Contains(b, "Autorizado. Pode fechar esta janela.") {
			t.Errorf("resultado: %s", b)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The notice gets the page's address and a context that ends with the request.
func TestNotifyCalledWithApprovalURL(t *testing.T) {
	var mu sync.Mutex
	var got string
	ended := make(chan struct{})
	var opened string
	o := &TOTP{
		Config: keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 5},
		Out:    &strings.Builder{},
		Now:    func() time.Time { return totpNow },
		Notify: func(ctx context.Context, u string) {
			mu.Lock()
			got = u
			mu.Unlock()
			<-ctx.Done()
			close(ended)
		},
	}
	var wg sync.WaitGroup
	o.OpenBrowser = func(u string) error {
		opened = u
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := noRedirectClient()
			csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
			drain(mustPostForm(t, c, u+"/deny", url.Values{"csrf": {csrf}}, http.StatusOK))
		}()
		return nil
	}
	_, err := o.Release(context.Background(), &request.Request{ID: "n", Op: "run", File: "/tmp/x.env.enc"})
	wg.Wait()
	assertDenied(t, err)
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("o contexto do aviso não terminou com o pedido")
	}
	mu.Lock()
	defer mu.Unlock()
	if got == "" || got != opened {
		t.Errorf("aviso com %q, página %q", got, opened)
	}
}

// T85: with Google, the final page says the window can be closed.
func TestOIDCFinalPage(t *testing.T) {
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	var final string
	action := func(t *testing.T, pageURL string) {
		c := noRedirectClient()
		if !status(t, c, pageURL) {
			t.Error("estado: devia esperar")
		}
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, pageURL, http.StatusOK)))
		resp := mustPostForm(t, c, pageURL+"/approve", url.Values{"csrf": {csrf}}, http.StatusSeeOther)
		loc := resp.Header.Get("Location")
		drain(resp)
		if status(t, c, pageURL) {
			t.Error("estado: depois de ir ao login, o pedido não espera mais nesta página")
		}
		resp = mustGet(t, c, loc, http.StatusFound)
		loc = resp.Header.Get("Location")
		drain(resp)
		final = bodyString(t, mustGet(t, c, loc, http.StatusOK))
	}
	if _, err, _ := releaseWithAction(t, p, cfg, action); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(final, "Pronto. Pode fechar esta janela.") {
		t.Errorf("página final: %s", final)
	}
}
