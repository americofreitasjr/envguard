package phone

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/update"
)

// site serves files as the site of the project.
func site(t *testing.T, files map[string][]byte) (*http.Client, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv.Client(), srv.URL + "/"
}

func signed(key ed25519.PrivateKey, number int, files map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for n, b := range files {
		out[n] = b
	}
	m := PageManifest(number, files)
	out[pageManifest] = m
	out[pageSignature] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, m)) + "\n")
	return out
}

// T307 (doc 06 §52, R40): pairing accepts the page that came with this
// program or one signed by the project, never an older one, a changed one,
// or one signed by somebody else.
func TestT307SignedPage(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	old := update.PublicKey
	t.Cleanup(func() { update.PublicKey = old })
	update.PublicKey = base64.StdEncoding.EncodeToString(pub)
	check := func(files map[string][]byte) error {
		c, base := site(t, files)
		return CheckPage(context.Background(), c, base)
	}
	refused := func(name string, files map[string][]byte, want string) {
		t.Helper()
		if err := check(files); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	with := func(base map[string][]byte, name, text string) map[string][]byte {
		out := map[string][]byte{}
		for n, b := range base {
			out[n] = b
		}
		if text == "" {
			delete(out, name)
		} else {
			out[name] = []byte(text)
		}
		return out
	}
	// A newer page: a file changed, one added, one gone.
	newer := with(with(with(PageFiles(), "app.js", "// novo"), "extra.js", "// extra"), "jsqr-LICENSE.txt", "")
	ok := signed(key, PageNumber+1, newer)
	if err := check(PageFiles()); err != nil {
		t.Fatalf("a página desta versão, sem assinatura: %v", err)
	}
	if err := check(ok); err != nil {
		t.Fatalf("página nova assinada: %v", err)
	}
	refused("nova sem assinatura", newer, "não tem a assinatura do projeto")
	refused("assinada por outra chave", signed(other, PageNumber+1, newer), "não tem a assinatura do projeto")
	refused("trocada depois de assinar", with(ok, "app.js", "// adulterado"), "app.js")
	refused("arquivo novo trocado", with(ok, "extra.js", "// adulterado"), "extra.js")
	refused("lista trocada", with(ok, pageManifest, string(PageManifest(PageNumber+2, newer))), "não tem a assinatura do projeto")
	refused("página antiga assinada", signed(key, PageNumber-1, newer), "mais antiga")
	// The signature of a release is not one of a page, and vice versa.
	sums := PageManifest(PageNumber+1, newer)
	rel := with(ok, pageSignature, base64.StdEncoding.EncodeToString(ed25519.Sign(key, update.SignedMessage("9.9.9", sums))))
	refused("assinatura de um release", rel, "não tem a assinatura do projeto")
	if update.Verify("9.9.9", sums, ok[pageSignature]) == nil {
		t.Error("a assinatura da página serviu para uma atualização")
	}
	// A list without the page itself, or with a path, is not a page.
	refused("sem a página", signed(key, PageNumber+1, map[string][]byte{"app.js": []byte("x")}), "não tem a assinatura do projeto")
	refused("caminho", signed(key, PageNumber+1, with(newer, "../x", "x")), "não tem a assinatura do projeto")
	// A program built without the key accepts only its own page.
	update.PublicKey = ""
	refused("sem a chave", ok, "Atualize o EnvGuard")
}

// T308 (doc 06 §52): every change of the page raises PageNumber, so an older
// page cannot be put back as a newer one.
func TestT308PageNumber(t *testing.T) {
	names := []string{}
	files := PageFiles()
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s %d\n", n, len(files[n]))
		h.Write(files[n])
	}
	got := fmt.Sprintf("%d %x", PageNumber, h.Sum(nil))
	want, _ := os.ReadFile(filepath.Join("testdata", "pagina.txt"))
	if got != strings.TrimSpace(string(want)) {
		t.Fatalf("a página do celular mudou: some 1 a PageNumber (web.go) e grave em testdata/pagina.txt:\n%s\nConfira também o contrato com as versões já publicadas (T309).", got)
	}
}

// T309 (doc 06 §52): what this program sends the phone is what the newest
// contract has. The app of the phone is tested with every contract
// (TestT268PhoneAppBehavior); one of a published final version never changes:
// a new field goes in a new file.
func TestT309Contract(t *testing.T) {
	all := contracts(t)
	var c map[string]map[string]any
	b, err := os.ReadFile(all[len(all)-1])
	if err != nil || json.Unmarshal(b, &c) != nil {
		t.Fatalf("contrato ilegível: %v", err)
	}
	for name, typ := range map[string]reflect.Type{"oferta": reflect.TypeOf(Offer{}), "pedido": reflect.TypeOf(notice{})} {
		var have, want []string
		for i := 0; i < typ.NumField(); i++ {
			tag, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			have = append(have, tag)
		}
		for k := range c[name] {
			want = append(want, k)
		}
		sort.Strings(have)
		sort.Strings(want)
		if !reflect.DeepEqual(have, want) {
			t.Errorf("%s: o programa manda %v e o contrato tem %v", name, have, want)
		}
	}
}

// contracts are the files with what each published final version sends.
func contracts(t *testing.T) []string {
	t.Helper()
	l, _ := filepath.Glob(filepath.Join("testdata", "contrato", "v*.json"))
	if len(l) == 0 {
		t.Fatal("sem contrato com as versões publicadas")
	}
	return l
}
