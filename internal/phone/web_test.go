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
	for _, name := range []string{"index.html", "app.js", "app.css", "sw.js", "manifest.webmanifest", "icone-512.png", "jsqr.js", "jsqr-LICENSE.txt"} {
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
	if err := CheckPage(context.Background(), srv.Client(), base); err == nil || !strings.Contains(err.Error(), "app.js") || !strings.Contains(err.Error(), "Atualize o EnvGuard") {
		t.Fatalf("página alterada: %v", err)
	}
	if err := CheckPage(context.Background(), srv.Client(), srv.URL+"/outro/"); err == nil || !strings.Contains(err.Error(), "respondeu 404") || strings.Contains(err.Error(), "Atualize") {
		t.Fatalf("página ausente: %v", err)
	}
	// Cut in the middle: a network failure, not another version.
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("metade"))
	}))
	defer cut.Close()
	if err := CheckPage(context.Background(), cut.Client(), cut.URL+"/"); err == nil || !strings.Contains(err.Error(), "não chegou inteira") || strings.Contains(err.Error(), "Atualize") {
		t.Fatalf("página cortada: %v", err)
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
}

// T238 (doc 06 §40.2): the app reads the QR itself, with the reader that
// came in the page (also on the iPhone), and takes only the address of this
// page with the relay and the code; the reader is a file of the page like
// the others, compared before pairing (R40).
func TestT238AppReadsQR(t *testing.T) {
	files := PageFiles()
	index, app, reader := string(files["index.html"]), string(files["app.js"]), string(files["jsqr.js"])
	r, a := strings.Index(index, `<script src="jsqr.js"></script>`), strings.Index(index, `<script src="app.js"></script>`)
	if r < 0 || a < 0 || r > a {
		t.Fatal("index.html precisa carregar o leitor de QR antes do app")
	}
	if !strings.Contains(reader, "jsQR 1.4.0") || !strings.Contains(reader, "sha512-dxLob7q65Xg2DvstYkRpkYtmKm2sPJ9oFhrhmudT1dZvNFFTlroai3AWSpLey/w5vMcLBXRgOJsbXpdN9HzU/A==") {
		t.Error("jsqr.js sem a origem e a integridade do pacote")
	}
	for _, want := range []string{
		`id="camera" type="button">Ler o QR</button>`, // the main button
		`id="digitar" type="button">Digitar o código</button>`,
		`toque em <b>Ler o QR</b>`, // the page in the browser says what to do in the app
		`O QR continua na tela do computador.`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html sem %q", want)
		}
	}
	for _, want := range []string{
		`s.slice(0, i) !== aqui`, // only this page's address
		`window.jsQR(`, `"BarcodeDetector" in window`,
		`Sem acesso à câmera. Permita em Ajustes`,
		`crypto.subtle.digest("SHA-256", dec(rawId))`, // the topic of the phone, as PhoneTopic
	} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js sem %q", want)
		}
	}
}
