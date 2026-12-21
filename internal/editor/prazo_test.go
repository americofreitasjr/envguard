package editor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// T162 (doc 06 §29.8): "Mais 10 minutos" is a POST with the CSRF and the
// fetch header; it gives the extension from now, at most MaxExtensions
// times, and tells the home each new deadline. It is not a new approval:
// the session is the same. After the ceiling, or after saving, cancelling or
// expiring, it is refused.
func TestEditorMoreTime(t *testing.T) {
	s, _ := encSession(t, "A=ENVGUARD_CANARY_prazo_a\n")
	s.Timeout = 300 * time.Millisecond
	s.Extend = 400 * time.Millisecond
	var deadlines []time.Time
	s.Deadline = func(d time.Time) { deadlines = append(deadlines, d) }
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	_, done, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
	if err != nil {
		t.Fatal(err)
	}
	if len(deadlines) != 1 {
		t.Fatalf("a home não soube do prazo inicial: %v", deadlines)
	}
	more := func(csrf string, fetch bool) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/e/x/prazo", strings.NewReader(url.Values{"csrf": {csrf}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if fetch {
			req.Header.Set("X-EnvGuard", "fetch")
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var d map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&d)
		return resp.StatusCode, d
	}
	if code, _ := more("0", true); code != http.StatusForbidden {
		t.Errorf("sem CSRF = %d", code)
	}
	if code, _ := more(s.csrf, false); code != http.StatusBadRequest {
		t.Errorf("sem o cabeçalho = %d", code)
	}
	for i := 1; i <= MaxExtensions; i++ {
		time.Sleep(150 * time.Millisecond)
		code, d := more(s.csrf, true)
		if code != http.StatusOK || d["restantes"].(float64) != float64(MaxExtensions-i) {
			t.Fatalf("extensão %d: %d %v", i, code, d)
		}
		if len(deadlines) != i+1 || time.Until(deadlines[i]) < 200*time.Millisecond {
			t.Fatalf("extensão %d: prazo %v", i, deadlines)
		}
	}
	// Past 300 ms + 3×150 ms, the editor is still open: the extensions count.
	select {
	case err := <-done:
		t.Fatalf("o editor fechou antes do prazo estendido: %v", err)
	default:
	}
	if code, d := more(s.csrf, true); code != http.StatusConflict || d["mensagem"] != "Este é o prazo final; salve antes." {
		t.Errorf("depois do teto: %d %v", code, d)
	}
	if err := <-done; !errors.Is(err, ErrExpired) {
		t.Fatalf("done = %v", err)
	}
	if code, _ := more(s.csrf, true); code == http.StatusOK {
		t.Error("estendeu depois de expirar")
	}
}

// T162: after saving or cancelling, more time is refused.
func TestEditorMoreTimeAfterClose(t *testing.T) {
	for _, end := range []string{"/cancel", "/save"} {
		s, _ := encSession(t, "A=ENVGUARD_CANARY_prazo_b\n")
		s.Save = func([]byte, Changes) error { return nil }
		mux := http.NewServeMux()
		srv := httptest.NewServer(mux)
		_, done, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
		if err != nil {
			t.Fatal(err)
		}
		resp, err := srv.Client().PostForm(srv.URL+"/e/x"+end, url.Values{"csrf": {s.csrf}, "o0": {"A"}, "k0": {"A"}, "v0": {"ENVGUARD_CANARY_prazo_b"}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		<-done
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/e/x/prazo", strings.NewReader(url.Values{"csrf": {s.csrf}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-EnvGuard", "fetch")
		resp, err = srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusGone {
			t.Errorf("%s e depois mais tempo = %d", end, resp.StatusCode)
		}
		srv.Close()
	}
}

// T162: the editor's CSP allows connections only to its own port, for the
// button; the page has the button of the webui behavior, hidden until the
// warning, with the number of extensions left; editor.js itself never
// fetches (the webui package does, TestScriptRules).
func TestEditorMoreTimePage(t *testing.T) {
	csp := ScriptCSP()
	if !strings.Contains(csp, "connect-src 'self';") || strings.Count(csp, "connect-src") != 1 {
		t.Errorf("CSP: %s", csp)
	}
	if regexp.MustCompile(`fetch\s*\(|XMLHttpRequest`).MatchString(pageJS) {
		t.Error("editor.js usa fetch")
	}
	s, _ := encSession(t, "A=ENVGUARD_CANARY_prazo_c\n")
	w := httptest.NewRecorder()
	s.renderData(w, "/e/x", "", "", 200)
	page := w.Body.String()
	if !strings.Contains(page, `id="mais-tempo" hidden data-eg="mais-tempo" data-acao="/e/x/prazo" data-csrf="`+s.csrf+`" data-restantes="3">Mais 10 minutos</button>`) {
		t.Error("a página não tem o botão Mais 10 minutos")
	}
	// The button lives inside the deadline warning, not loose under the
	// title (achado do autor no teste da rc.10).
	if !regexp.MustCompile(`<div class="warnbox prazo" id="expira"[^>]*hidden[^>]*><span id="expira-texto"></span><button type="button" class="btn" id="mais-tempo" hidden`).MatchString(page) {
		t.Error("o botão Mais 10 minutos não está dentro do aviso de prazo")
	}
	for _, want := range []string{`addEventListener("eg-prazo"`, "Este é o prazo final; salve antes.", "schedule(d.segundos)"} {
		if !strings.Contains(pageJS, want) {
			t.Errorf("editor.js sem %q", want)
		}
	}
}
