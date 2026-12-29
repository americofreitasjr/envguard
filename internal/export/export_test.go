package export

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/webui"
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

// T117 (doc 06 §27.3) e T163 (§29.9): in the home's window, the export page
// has "Voltar ao EnvGuard" as a link (GET) to the home's address, never a form to
// this server; cancelling still goes back by a page. The export ends right
// with the download, also with Back. Without Back, there is no link.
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
		if got := strings.Contains(string(b), `<a class="btn" href="`+back+`">Voltar ao EnvGuard</a>`); got != (back != "") {
			t.Fatalf("link Voltar ao EnvGuard na página = %v com Back %q", got, back)
		}
		if strings.Contains(string(b), "/voltar") {
			t.Fatal("Voltar ao EnvGuard ainda posta para a exportação")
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
		if code, b := post(c, base+"/cancelar", url.Values{"csrf": {csrf}}); code != http.StatusOK || !strings.Contains(b, refresh) || !strings.Contains(b, "Nada foi baixado") {
			t.Errorf("cancelar na janela da home: %d %s", code, b)
		}
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancelar não cancelou: %v", err)
	}
	err = run(home, func(c *http.Client, base, csrf string) {
		if code, _ := post(c, base+"/baixar", url.Values{"csrf": {csrf}, "formato": {FormatPlain}, "entendo": {"sim"}}); code != http.StatusOK {
			t.Errorf("baixar = %d", code)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	err = run("", func(c *http.Client, base, csrf string) {
		if code, _ := post(c, base+"/voltar", url.Values{"csrf": {csrf}}); code != http.StatusNotFound {
			t.Errorf("voltar = %d", code)
		}
		if _, b := post(c, base+"/cancelar", url.Values{"csrf": {csrf}}); strings.Contains(b, "refresh") || !strings.Contains(b, "Pode fechar esta janela") {
			t.Errorf("cancelar sem a home: %s", b)
		}
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatal(err)
	}
}

// T163 (doc 06 §29.9): the server of the approval goes down as soon as done
// delivers; the export ends with the download, with or without the home, so
// that the home's operation ends right away. The way back is the home's own
// link, which needs no page of this server.
func TestExportEndsWithDownload(t *testing.T) {
	for _, back := range []string{"http://127.0.0.1:47613/h/abc/volta", ""} {
		mux := http.NewServeMux()
		srv := httptest.NewServer(mux)
		var exported []string
		s := &Session{Single: true, Back: back, Items: []Item{{ZipPath: "api/.env", Values: []envfile.KV{{Key: "A", Value: "ENVGUARD_CANARY_exp_down"}}}}}
		s.Done = func(format, name string) error { exported = append(exported, format); return nil }
		_, done, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
		if err != nil {
			t.Fatal(err)
		}
		resp, err := srv.Client().PostForm(srv.URL+"/e/x/baixar", url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		select {
		case err := <-done:
			if err != nil || len(exported) != 1 {
				t.Errorf("Back %q: %v, exportado %v", back, err, exported)
			}
		case <-time.After(time.Second):
			t.Errorf("Back %q: a exportação não terminou com o download", back)
		}
		srv.Close()
	}
}

// QA achados 54 e 73: Enter in the passphrase downloads (the form's first
// submit button is a hidden Baixar, never Cancelar), and the page opens with
// the passphrase in focus.
func TestExportPageEnterAndFocus(t *testing.T) {
	for _, back := range []string{"", "http://127.0.0.1:47613/h/abc/volta"} {
		s := &Session{Single: true, Back: back, Items: []Item{{ZipPath: "api/.env", Values: []envfile.KV{{Key: "A", Value: "ENVGUARD_CANARY_exp_enter"}}}}}
		w := httptest.NewRecorder()
		s.render(w, "/e/x", "", false, http.StatusOK)
		page := w.Body.String()
		first := regexp.MustCompile(`<button[^>]*type="submit"[^>]*>`).FindString(page)
		if !strings.Contains(first, `class="padrao"`) || strings.Contains(first, "formaction") || strings.Contains(first, "disabled") {
			t.Errorf("Back %q: o botão do Enter é %s", back, first)
		}
		if strings.Count(page, " autofocus") != 1 || !strings.Contains(page, `name="senha" minlength="10" autocomplete="new-password" autofocus>`) {
			t.Errorf("Back %q: a senha não está em foco", back)
		}
		w = httptest.NewRecorder()
		s.render(w, "/e/x", "erro", true, http.StatusBadRequest)
		if strings.Contains(w.Body.String(), " autofocus") {
			t.Error("com texto puro escolhido, o foco não devia ir à senha")
		}
	}
}

// QA achados 58 e 59: after the download, reloading the page or clicking
// Baixar or Cancelar again shows that the file was downloaded, with "Voltar
// à home" in the home's window (never "Pode fechar", which would close the
// home), and never a bare "exportação encerrada" (a new Baixar or Cancelar
// gets the page with 410 Gone).
func TestExportAfterDownload(t *testing.T) {
	for _, back := range []string{"http://127.0.0.1:47613/h/abc/volta", ""} {
		mux := http.NewServeMux()
		srv := httptest.NewServer(mux)
		s := &Session{Single: true, Back: back, Items: []Item{{ZipPath: "api/.env", Values: []envfile.KV{{Key: "A", Value: "ENVGUARD_CANARY_exp_after"}}}}}
		path, _, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
		if err != nil {
			t.Fatal(err)
		}
		c := srv.Client()
		form := url.Values{"csrf": {s.csrf}, "formato": {FormatPlain}, "entendo": {"sim"}}
		resp, err := c.PostForm(srv.URL+"/e/x/baixar", form)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		check := func(what string, status int, resp *http.Response, err error) {
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			page := string(b)
			ok := resp.StatusCode == status && strings.Contains(page, "api.env.txt foi baixado às") && !strings.Contains(page, "ENVGUARD_CANARY")
			if back != "" {
				ok = ok && strings.Contains(page, `href="`+back+`">Voltar ao EnvGuard</a>`) && !strings.Contains(page, "Pode fechar")
			} else {
				ok = ok && strings.Contains(page, "Pode fechar esta janela")
			}
			if !ok {
				t.Errorf("Back %q, %s: %d %s", back, what, resp.StatusCode, page)
			}
		}
		resp, err = c.Get(srv.URL + path)
		check("recarregar", http.StatusOK, resp, err)
		resp, err = c.PostForm(srv.URL+"/e/x/baixar", form)
		check("baixar de novo", http.StatusGone, resp, err)
		resp, err = c.PostForm(srv.URL+"/e/x/cancelar", url.Values{"csrf": {s.csrf}})
		check("cancelar depois", http.StatusGone, resp, err)
		srv.Close()
	}
}

// Achado 59 da bateria de QA: the page turns on the "baixar" behavior of the
// webui package, whose script is the only one and is pinned by its hash.
// Baixar, the hidden Baixar of Enter and Cancelar are disabled after the
// download; Voltar ao EnvGuard is not. The canary value never reaches the page.
func TestExportPageBaixarBehavior(t *testing.T) {
	for _, back := range []string{"", "http://127.0.0.1:47613/h/abc/volta"} {
		s := &Session{Single: true, Back: back, Items: []Item{{ZipPath: "api/.env", Values: []envfile.KV{{Key: "A", Value: "ENVGUARD_CANARY_exp_baixar"}}}}}
		w := httptest.NewRecorder()
		s.render(w, "/e/x", "", false, http.StatusOK)
		page := w.Body.String()
		if strings.Contains(page, "ENVGUARD_CANARY_exp_baixar") {
			t.Fatal("valor na página")
		}
		csp := w.Header().Get("Content-Security-Policy")
		scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(page, -1)
		if len(scripts) != 1 || strings.Count(page, "<script") != 1 || csp != webui.CSP() {
			t.Fatalf("Back %q: %d scripts, CSP %s", back, len(scripts), csp)
		}
		html := page[:strings.Index(page, "<script>")] // the script names the markers too
		feito := `data-eg-feito="Baixado. O arquivo está em Downloads`
		if back != "" {
			feito = `data-eg-feito="Download iniciado. Voltando ao EnvGuard…" data-volta="` + back + `"`
		}
		if !strings.Contains(html, `data-eg="baixar gerar-senha"`) || !strings.Contains(page, feito) || strings.Count(html, "data-eg-aviso") != 1 {
			t.Errorf("Back %q: sem o comportamento baixar", back)
		}
		if n := strings.Count(html, "data-eg-baixar-fim"); n != 3 {
			t.Errorf("Back %q: %d botões desativados depois do download, esperado 3", back, n)
		}
		if back != "" && !strings.Contains(html, `<a class="btn" href="`+back+`">Voltar ao EnvGuard</a>`) {
			t.Error("Voltar ao EnvGuard não é um link para a home")
		}
	}
}

// T191 (doc 06 §33.2): one file is named "<projeto>.<nome>", never ".env".
func TestSingleName(t *testing.T) {
	for in, want := range map[string]string{
		"loja-api/.env.prd":       "loja-api.env.prd",
		"A organizar/.env.dev":    "A-organizar.env.dev",
		"api/config/.env.staging": "api.env.staging",
		".env":                    "projeto.env",
		"loja/dev.env":            "loja.dev.env",
		`x"y/.env`:                "x-y.env",
	} {
		if got := SingleName(in); got != want {
			t.Errorf("SingleName(%q) = %q, esperado %q", in, got, want)
		}
	}
}

// T394 (export): a secure file has no format to choose; it goes as it is, once,
// with a name of any language, and the bytes are wiped after.
func TestT394FileDownload(t *testing.T) {
	const canary = "ENVGUARD_CANARY_arquivo\x00\xfe"
	for _, back := range []string{"http://127.0.0.1:47613/h/abc/volta", ""} {
		mux := http.NewServeMux()
		srv := httptest.NewServer(mux)
		f := &File{Name: `ação "1".html`, Size: "25 bytes", Data: []byte(canary)}
		format := ""
		s := &Session{File: f, Back: back, Done: func(fm, _ string) error { format = fm; return nil }}
		_, done, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
		if err != nil {
			t.Fatal(err)
		}
		get := func() string {
			resp, err := srv.Client().Get(srv.URL + "/e/x")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return string(b)
		}
		if page := get(); strings.Contains(page, "CANARY") || strings.Contains(page, `name="formato"`) || !strings.Contains(page, "Apague depois de usar.") || !strings.Contains(page, "data-eg-arquivo") || !strings.Contains(page, "ação &#34;1&#34;.html") {
			t.Error("a página do arquivo")
		}
		resp, err := srv.Client().PostForm(srv.URL+"/e/x/baixar", url.Values{"csrf": {s.csrf}})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
		if string(b) != canary || err != nil || params["filename"] != f.Name || resp.Header.Get("Content-Type") != "application/octet-stream" || format != FormatFile {
			t.Errorf("%q, %v, %v, %q", b, params, err, format)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
		if !bytes.Equal(f.Data, make([]byte, len(canary))) {
			t.Error("o conteúdo ficou na memória")
		}
		if page := get(); !strings.Contains(page, "Foi para a pasta Downloads, aberto") {
			t.Error("a página depois de baixar")
		}
		srv.Close()
	}
}
