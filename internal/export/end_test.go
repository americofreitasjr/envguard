package export

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Achado 29 da QA: the page after the export ("Voltando ao EnvGuard…") has the
// look of the other pages (doc 06 §27.2), with or without the way back.
func TestEndPageHasTheLook(t *testing.T) {
	for _, back := range []string{"", "http://127.0.0.1:47613/h/abc/volta"} {
		s := &Session{Back: back}
		w := httptest.NewRecorder()
		s.writeEnd(w, "api.zip foi baixado às 12:54.")
		b := w.Body.String()
		for _, want := range []string{`lang="pt-BR"`, `class="card"`, "--primary", "<h1>api.zip foi baixado às 12:54.</h1>"} {
			if !strings.Contains(b, want) {
				t.Errorf("Back %q: página sem %q", back, want)
			}
		}
		if strings.Contains(b, "style=\"font:14px system-ui") {
			t.Errorf("Back %q: página sem o estilo comum", back)
		}
		if got := strings.Contains(b, "Voltando ao EnvGuard"); got != (back != "") {
			t.Errorf("Back %q: Voltando ao EnvGuard = %v", back, got)
		}
		if got := strings.Contains(b, "Pode fechar esta janela"); got != (back == "") {
			t.Errorf("Back %q: Pode fechar = %v", back, got)
		}
	}
}
