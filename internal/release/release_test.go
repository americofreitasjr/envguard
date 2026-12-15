package release

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

type oidcClaims struct {
	Iss           string `json:"iss"`
	Aud           string `json:"aud"`
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Nonce         string `json:"nonce"`
	Iat           int64  `json:"iat"`
	Exp           int64  `json:"exp"`
	AuthTime      *int64 `json:"auth_time,omitempty"`
}

type fakeProvider struct {
	srv *httptest.Server
}

func (p *fakeProvider) Close() { p.srv.Close() }

func newFakeProvider(t *testing.T, mutate func(*oidcClaims)) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	opts := (&jose.SignerOptions{}).WithType("JWT")
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, opts)
	if err != nil {
		t.Fatal(err)
	}

	var srv *httptest.Server
	var mu sync.Mutex
	auths := map[string]string{}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                srv.URL,
			"authorization_endpoint":                srv.URL + "/authorize",
			"token_endpoint":                        srv.URL + "/token",
			"jwks_uri":                              srv.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"scopes_supported":                      []string{"openid", "email"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		jwk := jose.JSONWebKey{Key: &key.PublicKey, Algorithm: "RS256", Use: "sig"}
		set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}}
		_ = json.NewEncoder(w).Encode(set)
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		nonce := q.Get("nonce")
		redirectURI := q.Get("redirect_uri")
		state := q.Get("state")
		code := "code"
		mu.Lock()
		auths[code] = nonce
		mu.Unlock()
		loc := redirectURI + "?code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(state)
		http.Redirect(w, r, loc, http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		code := r.PostFormValue("code")
		mu.Lock()
		nonce := auths[code]
		mu.Unlock()

		now := time.Now().Unix()
		authTime := now
		claims := &oidcClaims{
			Iss:           srv.URL,
			Aud:           "test-client",
			Sub:           "sub-1",
			Email:         "dev@example.com",
			EmailVerified: true,
			Nonce:         nonce,
			Iat:           now,
			Exp:           now + 3600,
			AuthTime:      &authTime,
		}
		if mutate != nil {
			mutate(claims)
		}
		payload, err := json.Marshal(claims)
		if err != nil {
			http.Error(w, "marshal", http.StatusInternalServerError)
			return
		}
		obj, err := signer.Sign(payload)
		if err != nil {
			http.Error(w, "sign", http.StatusInternalServerError)
			return
		}
		idToken, err := obj.CompactSerialize()
		if err != nil {
			http.Error(w, "serialize", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
			"id_token":     idToken,
		})
	})

	srv = httptest.NewServer(mux)
	return &fakeProvider{srv: srv}
}

func noRedirectClient() *http.Client {
	return &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

var csrfRE = regexp.MustCompile(`name="csrf" value="([0-9a-fA-F]+)"`)

func extractCSRF(t *testing.T, body string) string {
	t.Helper()
	m := csrfRE.FindStringSubmatch(body)
	if m == nil {
		t.Errorf("csrf não encontrado na página")
		return ""
	}
	return m[1]
}

func mustGet(t *testing.T, client *http.Client, u string, want int) *http.Response {
	t.Helper()
	resp, err := client.Get(u)
	if err != nil {
		t.Errorf("GET %s: %v", u, err)
		return nil
	}
	if resp.StatusCode != want {
		t.Errorf("GET %s = %d, want %d", u, resp.StatusCode, want)
	}
	return resp
}

func mustPostForm(t *testing.T, client *http.Client, u string, form url.Values, want int) *http.Response {
	t.Helper()
	resp, err := client.PostForm(u, form)
	if err != nil {
		t.Errorf("POST %s: %v", u, err)
		return nil
	}
	if resp.StatusCode != want {
		t.Errorf("POST %s = %d, want %d", u, resp.StatusCode, want)
	}
	return resp
}

func drain(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
}

func bodyString(t *testing.T, resp *http.Response) string {
	t.Helper()
	if resp == nil || resp.Body == nil {
		return ""
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return string(b)
}

func approveAction(t *testing.T, pageURL string) {
	t.Helper()
	client := noRedirectClient()
	u, err := url.Parse(pageURL)
	if err != nil {
		t.Errorf("parse page url: %v", err)
		return
	}
	pathID := path.Base(u.Path)
	base := u.Scheme + "://" + u.Host

	resp := mustGet(t, client, pageURL, http.StatusOK)
	if resp == nil {
		return
	}
	csrf := extractCSRF(t, bodyString(t, resp))
	if csrf == "" {
		return
	}

	resp = mustPostForm(t, client, base+"/a/"+pathID+"/approve", url.Values{"csrf": {csrf}}, http.StatusSeeOther)
	if resp == nil {
		return
	}
	loc := resp.Header.Get("Location")
	drain(resp)

	resp = mustGet(t, client, loc, http.StatusFound)
	if resp == nil {
		return
	}
	loc = resp.Header.Get("Location")
	drain(resp)

	resp = mustGet(t, client, loc, http.StatusOK)
	if resp == nil {
		return
	}
	drain(resp)
}

func denyAction(t *testing.T, pageURL string) {
	t.Helper()
	client := noRedirectClient()
	u, err := url.Parse(pageURL)
	if err != nil {
		t.Errorf("parse page url: %v", err)
		return
	}
	pathID := path.Base(u.Path)
	base := u.Scheme + "://" + u.Host

	resp := mustGet(t, client, pageURL, http.StatusOK)
	if resp == nil {
		return
	}
	body := bodyString(t, resp)
	csrf := extractCSRF(t, body)
	if csrf == "" {
		return
	}

	resp = mustPostForm(t, client, base+"/a/"+pathID+"/deny", url.Values{"csrf": {csrf}}, http.StatusOK)
	if resp == nil {
		return
	}
	if !strings.Contains(bodyString(t, resp), "Pedido negado") {
		t.Errorf("página de negação não contém mensagem esperada")
	}
}

func approveActionTwice(t *testing.T, pageURL string) {
	t.Helper()
	client := noRedirectClient()
	u, err := url.Parse(pageURL)
	if err != nil {
		t.Errorf("parse page url: %v", err)
		return
	}
	pathID := path.Base(u.Path)
	base := u.Scheme + "://" + u.Host

	resp := mustGet(t, client, pageURL, http.StatusOK)
	if resp == nil {
		return
	}
	csrf := extractCSRF(t, bodyString(t, resp))
	if csrf == "" {
		return
	}

	resp = mustPostForm(t, client, base+"/a/"+pathID+"/approve", url.Values{"csrf": {csrf}}, http.StatusSeeOther)
	if resp == nil {
		return
	}
	loc := resp.Header.Get("Location")
	drain(resp)

	resp = mustGet(t, client, loc, http.StatusFound)
	if resp == nil {
		return
	}
	cbURL := resp.Header.Get("Location")
	drain(resp)

	resp = mustGet(t, client, cbURL, http.StatusOK)
	if resp == nil {
		return
	}
	drain(resp)

	// The server shuts down after the first outcome (T17); if it is still up it must answer 409 (T9).
	if resp2, err := client.Get(cbURL); err == nil {
		if resp2.StatusCode != http.StatusConflict {
			t.Errorf("segundo callback = %d, want 409 ou conexão recusada", resp2.StatusCode)
		}
		drain(resp2)
	}
}

type releaseAction func(*testing.T, string)

func releaseWithAction(t *testing.T, p *fakeProvider, cfg keystore.Config, action releaseAction) (*Grant, error, *bytes.Buffer) {
	t.Helper()
	cfg.Issuer = p.srv.URL
	if cfg.TimeoutSec == 0 {
		cfg.TimeoutSec = 5
	}
	out := &bytes.Buffer{}
	var wg sync.WaitGroup
	t.Cleanup(wg.Wait)
	o := &OIDC{
		Config: cfg,
		OpenBrowser: func(url string) error {
			wg.Add(1)
			go func() { defer wg.Done(); action(t, url) }()
			return nil
		},
		Out:        out,
		HTTPClient: p.srv.Client(),
	}
	req := &request.Request{
		ID:         "t",
		Op:         "run",
		File:       "/tmp/x.env.enc",
		FileSHA256: "00",
		Argv:       []string{"node", "<script>alert(1)</script>"},
	}
	grant, err := o.Release(context.Background(), req)
	wg.Wait()
	return grant, err, out
}

func assertDenied(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("esperava DenyError, obteve nil")
	}
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("esperava ErrDenied, obteve %T: %v", err, err)
	}
}

func TestOIDCHappyPath(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	grant, err, _ := releaseWithAction(t, p, cfg, approveAction)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if grant.Method != "oidc" || grant.Issuer != p.srv.URL || grant.Subject != "sub-1" || grant.Email != "dev@example.com" {
		t.Fatalf("grant inesperado: %+v", grant)
	}
	if grant.AuthTime.IsZero() {
		t.Fatalf("auth_time não deveria ser zero no caminho feliz")
	}
	if grant.Nonce == "" {
		t.Fatalf("nonce não deveria ser vazio")
	}
}

func TestOIDCNonceMismatch(t *testing.T) {
	t.Parallel()
	mutate := func(c *oidcClaims) { c.Nonce = "other" }
	p := newFakeProvider(t, mutate)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	_, err, _ := releaseWithAction(t, p, cfg, approveAction)
	assertDenied(t, err)
	var de *DenyError
	if errors.As(err, &de) && !strings.Contains(de.Reason, "nonce") {
		t.Fatalf("reason inesperado: %s", de.Reason)
	}
}

func TestOIDCOldAuthTime(t *testing.T) {
	t.Parallel()
	mutate := func(c *oidcClaims) {
		old := time.Now().Unix() - 3600
		c.AuthTime = &old
	}
	p := newFakeProvider(t, mutate)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	_, err, _ := releaseWithAction(t, p, cfg, approveAction)
	assertDenied(t, err)
	var de *DenyError
	if errors.As(err, &de) && de.Reason != "autenticação antiga" {
		t.Fatalf("reason inesperado: %s", de.Reason)
	}
}

func TestOIDCMissingAuthTimeDenied(t *testing.T) {
	t.Parallel()
	mutate := func(c *oidcClaims) { c.AuthTime = nil }
	p := newFakeProvider(t, mutate)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	_, err, _ := releaseWithAction(t, p, cfg, approveAction)
	assertDenied(t, err)
	var de *DenyError
	if errors.As(err, &de) && de.Reason != "auth_time ausente" {
		t.Fatalf("reason inesperado: %s", de.Reason)
	}
}

func TestOIDCMissingAuthTimeAllowed(t *testing.T) {
	t.Parallel()
	mutate := func(c *oidcClaims) { c.AuthTime = nil }
	p := newFakeProvider(t, mutate)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, AllowMissingAuthTime: true, TimeoutSec: 5}
	grant, err, _ := releaseWithAction(t, p, cfg, approveAction)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if !grant.AuthTime.IsZero() {
		t.Fatalf("auth_time deveria ser zero quando ausente")
	}
}

func TestOIDCDeniedClaims(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*oidcClaims)
		allowed []string
	}{
		{"email não permitido", nil, []string{"other@example.com"}},
		{"email não verificado", func(c *oidcClaims) { c.EmailVerified = false }, []string{"dev@example.com"}},
		{"aud errado", func(c *oidcClaims) { c.Aud = "wrong" }, []string{"dev@example.com"}},
		{"token expirado", func(c *oidcClaims) { c.Exp = time.Now().Unix() - 3600 }, []string{"dev@example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newFakeProvider(t, tt.mutate)
			defer p.Close()
			cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: tt.allowed, MaxAuthAgeSec: 300, TimeoutSec: 5}
			_, err, _ := releaseWithAction(t, p, cfg, approveAction)
			assertDenied(t, err)
		})
	}
}

func TestOIDCSecondCallbackConflict(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	grant, err, _ := releaseWithAction(t, p, cfg, approveActionTwice)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if grant == nil {
		t.Fatal("grant nulo")
	}
}

func TestOIDCTimeout(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{Issuer: p.srv.URL, ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 1}
	out := &bytes.Buffer{}
	o := &OIDC{
		Config:      cfg,
		Out:         out,
		HTTPClient:  p.srv.Client(),
		OpenBrowser: func(string) error { return nil },
	}
	req := &request.Request{ID: "t", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"node", "<script>alert(1)</script>"}}
	_, err := o.Release(context.Background(), req)
	if !errors.Is(err, ErrExpired) {
		t.Fatalf("esperava ErrExpired, obteve %T: %v", err, err)
	}
}

func TestOIDCDenyButton(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	_, err, _ := releaseWithAction(t, p, cfg, denyAction)
	assertDenied(t, err)
	var de *DenyError
	if errors.As(err, &de) && de.Reason != "negado pelo usuário" {
		t.Fatalf("reason inesperado: %s", de.Reason)
	}
}

func TestOIDCPageEscapesArgv(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	action := func(t *testing.T, pageURL string) {
		client := noRedirectClient()
		resp := mustGet(t, client, pageURL, http.StatusOK)
		if resp == nil {
			return
		}
		body := bodyString(t, resp)
		if !strings.Contains(body, "&lt;script&gt;") {
			t.Errorf("página não contém <script> escapado")
		}
		if strings.Contains(body, "<script>alert") {
			t.Errorf("página contém <script> não escapado")
		}
		u, _ := url.Parse(pageURL)
		pathID := path.Base(u.Path)
		base := u.Scheme + "://" + u.Host
		csrf := extractCSRF(t, body)
		if csrf == "" {
			return
		}
		resp = mustPostForm(t, client, base+"/a/"+pathID+"/deny", url.Values{"csrf": {csrf}}, http.StatusOK)
		if resp != nil {
			drain(resp)
		}
	}
	_, err, _ := releaseWithAction(t, p, cfg, action)
	assertDenied(t, err)
}

func TestOIDCApproveWrongCSRF(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	action := func(t *testing.T, pageURL string) {
		client := noRedirectClient()
		u, _ := url.Parse(pageURL)
		pathID := path.Base(u.Path)
		base := u.Scheme + "://" + u.Host
		resp := mustGet(t, client, pageURL, http.StatusOK)
		if resp == nil {
			return
		}
		body := bodyString(t, resp)
		csrf := extractCSRF(t, body)
		if csrf == "" {
			return
		}
		resp = mustPostForm(t, client, base+"/a/"+pathID+"/approve", url.Values{"csrf": {strings.Repeat("0", 64)}}, http.StatusForbidden)
		if resp != nil {
			drain(resp)
		}
		resp = mustPostForm(t, client, base+"/a/"+pathID+"/deny", url.Values{"csrf": {csrf}}, http.StatusOK)
		if resp != nil {
			drain(resp)
		}
	}
	_, err, _ := releaseWithAction(t, p, cfg, action)
	assertDenied(t, err)
}

func TestOIDCPrintedURLHost(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	_, err, out := releaseWithAction(t, p, cfg, denyAction)
	assertDenied(t, err)
	if !strings.Contains(out.String(), "127.0.0.1") {
		t.Fatalf("URL impressa não contém 127.0.0.1: %q", out.String())
	}
	if strings.Contains(out.String(), "0.0.0.0") {
		t.Fatalf("URL impressa contém 0.0.0.0: %q", out.String())
	}
}

func TestOIDCWrongPath404(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	action := func(t *testing.T, pageURL string) {
		client := noRedirectClient()
		u, _ := url.Parse(pageURL)
		wrong := u.Scheme + "://" + u.Host + "/a/wrong"
		resp := mustGet(t, client, wrong, http.StatusNotFound)
		if resp != nil {
			drain(resp)
		}
		approveAction(t, pageURL)
	}
	grant, err, _ := releaseWithAction(t, p, cfg, action)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if grant == nil {
		t.Fatal("grant nulo")
	}
}

func TestOIDCHeadersOnPage(t *testing.T) {
	t.Parallel()
	p := newFakeProvider(t, nil)
	defer p.Close()
	cfg := keystore.Config{ClientID: "test-client", ClientSecret: "secret", AllowedEmails: []string{"dev@example.com"}, MaxAuthAgeSec: 300, TimeoutSec: 5}
	action := func(t *testing.T, pageURL string) {
		client := noRedirectClient()
		resp := mustGet(t, client, pageURL, http.StatusOK)
		if resp == nil {
			return
		}
		h := resp.Header
		if h.Get("Cache-Control") != "no-store" ||
			h.Get("Referrer-Policy") != "no-referrer" ||
			h.Get("X-Frame-Options") != "DENY" ||
			h.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Fatalf("headers de segurança ausentes: %+v", h)
		}
		drain(resp)
		approveAction(t, pageURL)
	}
	grant, err, _ := releaseWithAction(t, p, cfg, action)
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if grant == nil {
		t.Fatal("grant nulo")
	}
}

// The continuation runs only after a valid grant, on the same server and tab,
// with security headers, and Release returns only when it finishes.
func TestOIDCContinuation(t *testing.T) {
	p := newFakeProvider(t, nil)
	defer p.Close()
	continued := make(chan struct{}, 1)
	finish := make(chan error, 1)
	var wg sync.WaitGroup
	o := &OIDC{
		Config:     keystore.Config{Issuer: p.srv.URL, ClientID: "test-client", AllowedEmails: []string{"dev@example.com"}, TimeoutSec: 5},
		Out:        &bytes.Buffer{},
		HTTPClient: p.srv.Client(),
		Continue: func(ctx context.Context, g *Grant, mount Mount, base string) (string, <-chan error, error) {
			if g == nil || g.Email != "dev@example.com" {
				t.Errorf("continuation got grant %+v", g)
			}
			mount("", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "editor") })
			continued <- struct{}{}
			return base, finish, nil
		},
		OpenBrowser: func(pageURL string) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				client := noRedirectClient()
				u, _ := url.Parse(pageURL)
				base := u.Scheme + "://" + u.Host
				resp := mustGet(t, client, pageURL, http.StatusOK)
				csrf := extractCSRF(t, bodyString(t, resp))
				resp = mustPostForm(t, client, base+u.Path+"/approve", url.Values{"csrf": {csrf}}, http.StatusSeeOther)
				loc := resp.Header.Get("Location")
				drain(resp)
				resp = mustGet(t, client, loc, http.StatusFound)
				loc = resp.Header.Get("Location")
				drain(resp)
				resp = mustGet(t, client, loc, http.StatusSeeOther) // callback redirects to the editor
				editorURL := base + resp.Header.Get("Location")
				drain(resp)
				resp = mustGet(t, client, editorURL, http.StatusOK)
				if resp.Header.Get("Content-Security-Policy") == "" || resp.Header.Get("Cache-Control") != "no-store" {
					t.Error("editor response lacks security headers")
				}
				if body := bodyString(t, resp); body != "editor" {
					t.Errorf("editor body = %q", body)
				}
				finish <- nil
			}()
			return nil
		},
	}
	req := &request.Request{ID: "t", Op: "edit", File: "/tmp/x.env.enc", FileSHA256: "00"}
	g, err := o.Release(context.Background(), req)
	wg.Wait()
	if err != nil || g == nil {
		t.Fatalf("Release = %v, %v", g, err)
	}
	select {
	case <-continued:
	default:
		t.Fatal("continuation not called")
	}
}

// A denied login never reaches the continuation.
func TestOIDCContinuationNotCalledOnDenial(t *testing.T) {
	p := newFakeProvider(t, func(c *oidcClaims) { c.Nonce = "other" })
	defer p.Close()
	called := false
	o := &OIDC{
		Config:     keystore.Config{Issuer: p.srv.URL, ClientID: "test-client", AllowedEmails: []string{"dev@example.com"}, TimeoutSec: 5},
		Out:        &bytes.Buffer{},
		HTTPClient: p.srv.Client(),
		Continue: func(context.Context, *Grant, Mount, string) (string, <-chan error, error) {
			called = true
			return "", nil, nil
		},
	}
	var wg sync.WaitGroup
	o.OpenBrowser = func(u string) error {
		wg.Add(1)
		go func() { defer wg.Done(); approveAction(t, u) }()
		return nil
	}
	_, err := o.Release(context.Background(), &request.Request{ID: "t", Op: "edit", File: "/tmp/x", FileSHA256: "00"})
	wg.Wait()
	assertDenied(t, err)
	if called {
		t.Fatal("continuation ran after a denied login")
	}
}
