package export

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// T53: the downloaded file is never named ".env"; zip entries stay inside the zip.
func TestNames(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC) }
	kv := []envfile.KV{{Key: "A", Value: "1"}}
	for zipPath, want := range map[string]string{
		"api/.env":         "api.env.txt",
		"api/.env.staging": "api.env.staging.txt",
		".env":             "projeto.env.txt",
	} {
		s := &Session{Single: true, Now: now, Items: []Item{{ZipPath: zipPath, Values: kv}}}
		_, name, err := s.plain()
		if err != nil || name != want {
			t.Errorf("%s -> %q %v, esperado %q", zipPath, name, err, want)
		}
	}
	s := &Session{Now: now, Items: []Item{{ZipPath: "a/.env", Values: kv}}}
	if _, name, _ := s.plain(); name != "envguard-export-20261215-0930.zip" {
		t.Errorf("zip name = %q", name)
	}

	used := map[string]bool{}
	for in, want := range map[string]string{"../../etc/.env": "arquivo.env", "/abs/.env": "abs/.env"} {
		if got := uniqueName(in, used); got != want {
			t.Errorf("uniqueName(%q) = %q, esperado %q", in, got, want)
		}
	}
	if a, b := uniqueName("api/.env", used), uniqueName("api/.env", used); a == b || !strings.HasSuffix(b, "/.env") {
		t.Errorf("duplicate names: %q %q", a, b)
	}
}

// T117 (doc 06 §27.3, export): in the home's window, the export page has
// "Voltar à home"; before the download it cancels, after it only goes back,
// always by a page (meta refresh and link), never by a redirect of the form
// to the home's port. Without Back, nothing changes.
func TestExportGoesBackToHome(t *testing.T) {
	const home = "http://127.0.0.1:47613/h/abc/volta"
	run := func(back string, steps func(c *http.Client, base, csrf string)) error {
		mux := http.NewServeMux()
		srv := httptest.NewServer(mux)
		defer srv.Close()
		s := &Session{Single: true, Back: back, Items: []Item{{ZipPath: "api/.env", Values: []envfile.KV{{Key: "A", Value: "ENVGUARD_CANARY_exp_back"}}}}}
		path, done, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
		if err != nil {
			return err
		}
		c := srv.Client()
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		m := regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`).FindStringSubmatch(string(b))
		if m == nil {
			t.Fatal("página sem csrf")
		}
		if got := strings.Contains(string(b), `formaction="/e/x/voltar"`); got != (back != "") {
			t.Fatalf("Voltar à home na página = %v com Back %q", got, back)
		}
		steps(c, srv.URL+"/e/x", m[1])
		return <-done
	}
	post := func(c *http.Client, u string, form url.Values) (int, string) {
		resp, err := c.PostForm(u, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	refresh := `<meta http-equiv="refresh" content="1;url=` + home + `">`
	err := run(home, func(c *http.Client, base, csrf string) {
		if code, b := post(c, base+"/voltar", url.Values{"csrf": {csrf}}); code != http.StatusOK || !strings.Contains(b, refresh) || !strings.Contains(b, "Nada foi baixado") {
			t.Errorf("voltar antes de baixar: %d %s", code, b)
		}
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("voltar antes de baixar não cancelou: %v", err)
	}
	err = run(home, func(c *http.Client, base, csrf string) {
		if code, _ := post(c, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {FormatPlain}, "entendo": {"sim"}}); code != http.StatusOK {
			t.Errorf("baixar = %d", code)
		}
		if code, b := post(c, base+"/voltar", url.Values{"csrf": {csrf}}); code != http.StatusOK || !strings.Contains(b, refresh) || !strings.Contains(b, "foi baixado") || strings.Contains(b, "ENVGUARD_CANARY") {
			t.Errorf("voltar depois de baixar: %d %s", code, b)
		}
		if code, _ := post(c, base+"/voltar", url.Values{"csrf": {"0"}}); code != http.StatusForbidden {
			t.Errorf("voltar sem csrf = %d", code)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	err = run("", func(c *http.Client, base, csrf string) {
		if code, _ := post(c, base+"/voltar", url.Values{"csrf": {csrf}}); code != http.StatusNotFound {
			t.Errorf("voltar sem a home = %d", code)
		}
		if _, b := post(c, base+"/cancelar", url.Values{"csrf": {csrf}}); strings.Contains(b, "refresh") || !strings.Contains(b, "Pode fechar esta janela") {
			t.Errorf("cancelar sem a home: %s", b)
		}
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatal(err)
	}
}
