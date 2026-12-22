package phone

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// T237 (R40): pairing checks that the published app of the phone is the one
// in this program; a changed or missing file stops the pairing.
func TestT237PageIntegrity(t *testing.T) {
	files := PageFiles()
	for _, name := range []string{"index.html", "app.js", "app.css", "sw.js", "manifest.webmanifest", "icone-512.png"} {
		if len(files[name]) == 0 {
			t.Fatalf("o app do celular não tem %s", name)
		}
	}
	changed := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/envguard/celular/")
		b, ok := files[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if name == changed {
			b = append(append([]byte{}, b...), []byte("\n// alterado")...)
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	base := srv.URL + "/envguard/celular/"
	if err := CheckPage(context.Background(), srv.Client(), base); err != nil {
		t.Fatalf("página igual: %v", err)
	}
	changed = "app.js"
	if err := CheckPage(context.Background(), srv.Client(), base); err == nil || !strings.Contains(err.Error(), "app.js") {
		t.Fatalf("página alterada: %v", err)
	}
	if err := CheckPage(context.Background(), srv.Client(), srv.URL+"/outro/"); err == nil {
		t.Fatal("página ausente deveria falhar")
	}
}

// The app of the phone keeps the rules of the local pages (doc 06 §25.3):
// a strict CSP, no inline script, nothing that turns text into code or
// markup, and the passkey always on the site of the page with user
// verification.
func TestPhoneAppRules(t *testing.T) {
	files := PageFiles()
	index := string(files["index.html"])
	if !strings.Contains(index, "script-src 'self'") || !strings.Contains(index, "default-src 'none'") || strings.Contains(index, "<script>") {
		t.Fatal("index.html sem o CSP estrito ou com script embutido")
	}
	forbidden := regexp.MustCompile(`\beval\s*\(|new\s+Function|innerHTML|outerHTML|insertAdjacentHTML|document\.write|setAttribute\(\s*["']on|import\s*\(|XMLHttpRequest|WebSocket`)
	for _, name := range []string{"app.js", "sw.js"} {
		if m := forbidden.FindString(string(files[name])); m != "" {
			t.Errorf("%s usa %q", name, m)
		}
	}
	app := string(files["app.js"])
	for _, want := range []string{`rp: { id: location.hostname`, `rpId: location.hostname`, `userVerification: "required"`, `userVisibleOnly: true`} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js sem %q", want)
		}
	}
	if !strings.Contains(RelayCode, "const ORIGIN = '"+Origin+"'") || !strings.Contains(RelayCode, "expirationTtl: 300") || !strings.Contains(RelayCode, "4096") {
		t.Error("o retransmissor precisa aceitar só a página, por 5 minutos, até 4 KB")
	}
}
