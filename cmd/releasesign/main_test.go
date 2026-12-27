package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/update"
)

// T308 (doc 06 §52): the workflow of the pages signs the folder it publishes,
// and the program accepts it also when its own page is another one. A key
// that is not the pair of the one in the programs signs nothing.
func TestT308SignPage(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	pub64 := base64.StdEncoding.EncodeToString(pub)
	t.Setenv("ENVGUARD_RELEASE_SIGNING_KEY", base64.StdEncoding.EncodeToString(key.Seed()))
	t.Setenv("ENVGUARD_RELEASE_PUBLIC_KEY", pub64)
	old := update.PublicKey
	t.Cleanup(func() { update.PublicKey = old })
	update.PublicKey = pub64
	dir := t.TempDir()
	for n, b := range phone.PageFiles() {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"pagina", dir}); err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join(dir, "pagina.txt"))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(filepath.Join(dir, "pagina.txt.sig"))
	if err != nil || !update.SignedByProject(list, sig) {
		t.Fatalf("assinatura da página: %v", err)
	}
	if want := phone.PageManifest(phone.PageNumber, phone.PageFiles()); string(list) != string(want) {
		t.Fatalf("lista:\n%s", list)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	// The signature is read: a file changed after it is refused by it.
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("// outro"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := phone.CheckPage(context.Background(), srv.Client(), srv.URL+"/"); err == nil || !strings.Contains(err.Error(), "não confere com a assinatura") {
		t.Fatalf("página trocada: %v", err)
	}
	t.Setenv("ENVGUARD_RELEASE_PUBLIC_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err := run([]string{"pagina", dir}); err == nil || !strings.Contains(err.Error(), "não é o par") {
		t.Fatalf("chave trocada: %v", err)
	}
}
