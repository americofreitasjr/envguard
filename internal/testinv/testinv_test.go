package testinv

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransportFlagsCanaryAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/vaza":
			io.WriteString(w, "<p>ENVGUARD_CANARY_tr_1</p>")
		case "/baixar":
			w.Header().Set("Content-Disposition", `attachment; filename="loja.env.txt"`)
			io.WriteString(w, "X=ENVGUARD_CANARY_tr_2\n")
		case "/editor":
			io.WriteString(w, "<form id=editor>EGCAN-tr-3</form>")
		default:
			io.WriteString(w, "<p>nada</p>")
		}
	}))
	defer srv.Close()
	tr := &Transport{Base: http.DefaultTransport, Allow: func(req *http.Request, _ *http.Response, body []byte) bool {
		return req.URL.Path == "/editor" && strings.Contains(string(body), "id=editor")
	}}
	c := &http.Client{Transport: tr}
	for _, p := range []string{"/vaza", "/baixar", "/editor", "/limpo"} {
		resp, err := c.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if len(b) == 0 {
			t.Fatalf("%s: o corpo deveria chegar inteiro ao teste", p)
		}
	}
	v := tr.Take()
	if len(v) != 1 || !strings.Contains(v[0], "/vaza") {
		t.Fatalf("violações = %v, esperado só /vaza", v)
	}
	if len(tr.Take()) != 0 {
		t.Fatal("Take deveria esvaziar a lista")
	}
}

func TestScanFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(dir, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "A=ENVGUARD_CANARY_in\n")
	write("proj/.env.local", "A=ENVGUARD_CANARY_in\n")
	write(".git/objects/ab/cd", "ENVGUARD_CANARY_obj")
	write("proj/.env.enc", "A=envguard:v1:abc\n")
	write("tmp/rascunho", "FICTICIO_canario_x")
	write("permitido.txt", "ENVGUARD_CANARY_ok")
	errs := ScanFiles(dir, map[string]bool{filepath.Join(dir, "permitido.txt"): true})
	if len(errs) != 1 || !strings.Contains(errs[0], "rascunho") {
		t.Fatalf("ScanFiles = %v, esperado só tmp/rascunho", errs)
	}
}
