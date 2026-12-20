package export

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/webui"
)

var passRe = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{5}-[0-9a-hjkmnp-tv-z]{5}-[0-9a-hjkmnp-tv-z]{5}-[0-9a-hjkmnp-tv-z]{5}$`)

// T192 (doc 06 §33.3): the passphrase has 20 symbols of 32 (100 bits) from
// crypto/rand, in groups of five; two are never the same.
func TestGeneratePassphrase(t *testing.T) {
	seen := map[string]bool{}
	used := map[rune]bool{}
	for i := 0; i < 200; i++ {
		p, err := GeneratePassphrase()
		if err != nil {
			t.Fatal(err)
		}
		if !passRe.MatchString(p) || len([]rune(p)) < MinPassphrase {
			t.Fatalf("senha fora do formato: %q", p)
		}
		if seen[p] {
			t.Fatal("senha repetida")
		}
		seen[p] = true
		for _, r := range strings.ReplaceAll(p, "-", "") {
			used[r] = true
		}
	}
	if len(passAlphabet) != 32 || len(used) != 32 {
		t.Fatalf("alfabeto: %d símbolos, %d usados", len(passAlphabet), len(used))
	}
	// With script, the same: 20 bytes of crypto.getRandomValues, 5 bits each.
	js := webui.Files()["js/42-gerar-senha.js"]
	for _, want := range []string{`EG.comportamento("gerar-senha"`, "crypto.getRandomValues", "new Uint8Array(20)", "& 31", `"` + passAlphabet + `"`, "30000"} {
		if !strings.Contains(js, want) {
			t.Errorf("o script de Gerar senha não tem %q", want)
		}
	}
}

// T192: without script, Gerar senha answers the page with the passphrase in
// both fields, with no-store, and nothing else keeps it: the next page, the
// download and the record (Done) never see it.
func TestGeneratePassphraseWithoutScript(t *testing.T) {
	var recorded []string
	s := &Session{Single: true, Items: items()[:1], Done: func(format, name string) error {
		recorded = append(recorded, format, name)
		return nil
	}}
	e := startExport(t, context.Background(), s)
	resp, page := e.do(http.MethodGet, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), `formaction="/e/x/gerar-senha" formnovalidate data-eg-gerar>Gerar senha</button>`) {
		t.Fatalf("página sem Gerar senha: %d", resp.StatusCode)
	}
	if !strings.Contains(string(page), "data-eg-senha-gerada hidden") || !strings.Contains(string(page), "Outros programas deste computador podem ler a área de transferência") {
		t.Error("a caixa da senha gerada aparece antes de gerar, ou sem o aviso")
	}
	if r, _ := e.do(http.MethodPost, "/gerar-senha", url.Values{"csrf": {"x"}}); r.StatusCode != http.StatusForbidden {
		t.Errorf("sem o token = %d", r.StatusCode)
	}
	resp, page = e.do(http.MethodPost, "/gerar-senha", url.Values{"csrf": {s.csrf}})
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("gerar = %d, Cache-Control %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	m := regexp.MustCompile(`<code data-eg-senha-texto>([^<]+)</code>`).FindStringSubmatch(string(page))
	if m == nil || !passRe.MatchString(m[1]) {
		t.Fatal("a página não mostra a senha gerada")
	}
	pw := m[1]
	if strings.Count(string(page), `value="`+pw+`"`) != 2 {
		t.Error("a senha não preenche os dois campos")
	}
	// Another page (an error) does not show it again.
	_, again := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {"cifrado"}, "senha": {pw}, "senha2": {pw + "x"}})
	if strings.Contains(string(again), pw) {
		t.Error("a senha volta numa resposta posterior")
	}
	resp, data := e.do(http.MethodPost, "/baixar", url.Values{"csrf": {s.csrf}, "formato": {"cifrado"}, "senha": {pw}, "senha2": {pw}})
	if resp.StatusCode != http.StatusOK || bytes.Contains(data, []byte(pw)) {
		t.Fatalf("baixar = %d", resp.StatusCode)
	}
	if err := e.wait(); err != nil {
		t.Fatal(err)
	}
	id, _ := age.NewScryptIdentity(pw)
	r, err := age.Decrypt(bytes.NewReader(data), id)
	if err != nil {
		t.Fatalf("a senha gerada não abre o arquivo: %v", err)
	}
	plain, _ := io.ReadAll(r)
	if !strings.Contains(string(plain), "ENVGUARD_CANARY_xg_a") {
		t.Fatal("conteúdo errado")
	}
	for _, v := range recorded {
		if strings.Contains(v, pw) {
			t.Fatal("a senha foi registrada")
		}
	}
}
