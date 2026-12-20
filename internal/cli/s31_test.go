package cli

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/editor"
)

// T178 (doc 06 §31.3): after saving in the editor opened from the home, the
// home shows a short sentence with the project, the file and the counts,
// only names and numbers; the terminal keeps the whole line.
func TestEditFromHomeSavedSentence(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	c1 := "ENVGUARD_CANARY_s31_old_4d2a"
	c2 := "ENVGUARD_CANARY_s31_new_9b1e"
	c3 := "ENVGUARD_CANARY_s31_add_77f0"
	setupInit(t, tmp, app, c1) // SECRET=c1, OTHER=value
	enc, _ := filepath.Abs(".env.enc")
	app.EditReleaser = editReleaserWith(t, func(t *testing.T, client *http.Client, base string) {
		_, csrf := getPage(t, client, base)
		form := url.Values{
			"csrf": {csrf},
			"o0":   {"SECRET"}, "k0": {"SECRET"}, "v0": {c1}, "d0": {"1"},
			"o1": {"OTHER"}, "k1": {"OTHER"}, "v1": {c2},
			"nk0": {"NEWK"}, "nv0": {c3},
		}
		if code, body := post(t, client, base+"/save", form); code != http.StatusOK {
			t.Errorf("save = %d %s", code, body)
		}
	})
	out.Reset()
	msg, err := app.editFromHome(nil, enc, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg, "Salvo em ") || !strings.HasSuffix(msg, "(.env): 1 alterada, 1 nova, 1 removida. Reinicie o comando para usar os valores novos.") {
		t.Errorf("frase da home = %q", msg)
	}
	if !strings.Contains(out.String(), "Adicionadas: NEWK. Alteradas: OTHER. Removidas: SECRET.") {
		t.Errorf("o terminal perdeu a linha completa: %s", out.String())
	}
	for _, c := range []string{c1, c2, c3} {
		if strings.Contains(msg, c) || strings.Contains(out.String(), c) {
			t.Fatal("valor na frase")
		}
	}
}

func TestSavedSentence(t *testing.T) {
	ch := editor.Changes{Changed: []string{"A", "B"}, Added: []string{"C", "D"}, Removed: []string{"E"},
		Renamed: []editor.Rename{{From: "E", To: "D"}}}
	if got := savedSentence("loja-api", "/x/.env.prd.enc", ch); got != "Salvo em loja-api (.env.prd): 2 alteradas, 1 nova, 1 renomeada. Reinicie o comando para usar os valores novos." {
		t.Error(got)
	}
	if got := savedSentence("", "/x/.env.enc", editor.Changes{}); got != "Salvo em .env. Reinicie o comando para usar os valores novos." {
		t.Error(got)
	}
}
