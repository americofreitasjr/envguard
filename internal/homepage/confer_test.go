package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
)

const (
	keyWork = "age1nmmp9aqefx36trzwsy4v9vyx53c0n5tdp0dkl86gjsfrd4v7lapsh7k3qx"
	keyRec  = "age17f83lva5rxm5jsqd29hkvykqtcpq86e5h54g0lnrxkgsjdtkwdkq4zw2mt"
	keyOut  = "age1z6u8t0c4sxvgmyl2pe9q7r5w3jkhn8dfa6u2ytxs4mzc0vlqge9k5r7wd"
)

// T353 (doc 06 §58.4): the page of who has access. Before the first check,
// nothing comes marked and the whole key is shown; after it, a key that shows
// up is an alert, and "É meu" takes only the whole key pasted. With EG_TELAS,
// writes the screens for the manual.
func TestT353ConferPages(t *testing.T) {
	s, _, _ := setup(t)
	var v VaultView
	s.Vault = func([]string, []projects.Project) VaultView { return v }
	var got [][]string
	s.VaultConfer = func(_ *Window, keys []string) (string, error) {
		got = append(got, slices.Clone(keys))
		return "Conferido.", nil
	}
	s.VaultRevoke = func(*Window, string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	shot := func(name, path string) string {
		page, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(page), 0o600)
		}
		return page
	}
	post := func(csrf, path string, form url.Values) int {
		form.Set("csrf", csrf)
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	self := Computer{Key: s.Status().DeviceRecipient, Name: "Desktop da Ana", Short: "age1qyqszq…s9wxyz", This: true, Files: 3, Total: 3}
	v = VaultView{Exists: true, Remote: "git@github.com:ana/envguard-cofre.git", Readable: 3, Device: self.Key,
		Computers: []Computer{self, {Key: keyWork, Name: "Notebook do trabalho", Short: "age1nmmp9a…h7k3qx", Files: 3, Total: 3, Unknown: true}},
		Strangers: []Stranger{{Key: keyWork, Short: "age1nmmp9a…h7k3qx", Name: "Notebook do trabalho", Files: []string{"api · .env", "loja · .env", "loja · .env.dev"}}, {Key: keyRec, Short: "age17f83lv…4zw2mt", Files: []string{"api · .env", "loja · .env", "loja · .env.dev"}, Recovery: true}}}
	if p := shot("inicio-conferir", ""); !strings.Contains(p, "Confira quem tem acesso ao cofre") || strings.Contains(p, "não aprovou apareceu") {
		t.Error("o Início não pede a conferência")
	}
	if p := shot("cofre-conferir", "/cofre"); !strings.Contains(p, "Conferir quem tem acesso") || !strings.Contains(p, "não conferido") || strings.Contains(p, `href="#tirar-1"`) {
		t.Error("o Cofre não pede a conferência")
	}
	p := shot("conferir", "/cofre/conferir")
	csrf := csrfRe.FindStringSubmatch(p)[1]
	if regexp.MustCompile(`<input[^>]* checked`).MatchString(p) || !strings.Contains(p, keyWork) || !strings.Contains(p, "O nome pode ser falso") {
		t.Error("a conferência veio marcada ou sem a chave inteira")
	}
	if post(csrf, "/cofre/conferir/gravar", url.Values{}) != http.StatusBadRequest || len(got) != 0 {
		t.Error("gravou sem escolher nada")
	}
	if post("errado", "/cofre/conferir/gravar", url.Values{"chave": {keyWork}}) != http.StatusForbidden || len(got) != 0 {
		t.Error("gravou sem o token")
	}
	post(csrf, "/cofre/conferir/gravar", url.Values{"chave": {keyWork, keyRec}})
	waitFor(t, func() bool { return len(got) == 1 })
	if !slices.Equal(got[0], []string{keyWork, keyRec}) {
		t.Errorf("gravou %v", got[0])
	}

	v.Checked = true
	v.Computers = []Computer{self, {Key: keyWork, Name: "Notebook do trabalho", Short: "age1nmmp9a…h7k3qx", Files: 3, Total: 3}, {Key: keyOut, Short: "age1z6u8t0…k5r7wd", Files: 1, Total: 3, Unknown: true}}
	v.Strangers = []Stranger{{Key: keyOut, Short: "age1z6u8t0…k5r7wd", Files: []string{"loja · .env"}}}
	if p := shot("inicio-alerta", ""); !strings.Contains(p, "Uma chave que você não aprovou apareceu no cofre") {
		t.Error("o Início não avisa")
	}
	p = shot("reconhece", "/cofre/conferir")
	if strings.Contains(strings.ReplaceAll(p, `name="chave" value="`+keyOut+`"`, ""), keyOut) {
		t.Error("a página mostra a chave inteira para copiar")
	}
	if post(csrf, "/cofre/conferir/meu", url.Values{"chave": {"age1z6u8t0…k5r7wd"}}) != http.StatusBadRequest || post(csrf, "/cofre/conferir/meu", url.Values{"chave": {keyWork}}) != http.StatusBadRequest || len(got) != 1 {
		t.Error("aceitou uma chave que não é a inteira")
	}
	post(csrf, "/cofre/conferir/meu", url.Values{"chave": {" " + keyOut + " "}})
	waitFor(t, func() bool { return len(got) == 2 })
	if !slices.Equal(got[1], []string{keyOut}) {
		t.Errorf("É meu: %v", got[1])
	}

	v.OnWindows = true
	if p := shot("no-windows", "/cofre/conferir"); strings.Contains(p, "<form") && strings.Contains(p, "/cofre/conferir/") {
		t.Error("o WSL deixa decidir")
	}
	v.OnWindows, v.Strangers = false, nil
	if p := shot("tudo-conferido", "/cofre/conferir"); !strings.Contains(p, "Tudo conferido") {
		t.Error("sem estado vazio")
	}
}
