package editor

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// T118 (doc 06 §27.4, editor): with Session.Key, the editor opens at that
// variable: its row is marked and its value field has autofocus (scrolled
// into view and focused by the browser, even before the script). The key
// comes from the process, never from the page.
func TestEditorOpensAtKey(t *testing.T) {
	f, err := envfile.ParsePlain([]byte("FIRST=ENVGUARD_CANARY_ed_1\nDB_URL=ENVGUARD_CANARY_ed_2\nLAST=ENVGUARD_CANARY_ed_3\n"))
	if err != nil {
		t.Fatal(err)
	}
	render := func(key, errMsg string) string {
		s := &Session{FileLabel: ".env.enc", File: f, Values: map[string]string{}, Key: key}
		w := httptest.NewRecorder()
		s.renderData(w, "/e/x", errMsg, "", 200)
		return w.Body.String()
	}
	page := render("DB_URL", "")
	if strings.Count(page, " autofocus") != 1 || !strings.Contains(page, `aria-label="Valor de DB_URL" autofocus>`) {
		t.Fatal("o valor da variável escolhida não está em foco")
	}
	if strings.Count(page, `class="row target"`) != 1 || !strings.Contains(page, `<div class="row target" data-kind="existing" id="variavel">
<input type="hidden" name="o1" value="DB_URL">`) {
		t.Fatal("a linha da variável escolhida não está marcada")
	}
	for _, key := range []string{"", "NAO_EXISTE"} {
		if p := render(key, ""); strings.Contains(p, " autofocus") || strings.Contains(p, `class="row target"`) {
			t.Errorf("chave %q: nenhuma linha devia ser escolhida", key)
		}
	}
	// After an error, the page keeps what the person was doing.
	if p := render("DB_URL", "erro de teste"); strings.Contains(p, " autofocus") {
		t.Error("o foco voltou à variável depois de um erro")
	}
}

// T117 (doc 06 §27.3, editor): in the home's window, saving or canceling
// ends on a page that goes back to the home by itself (meta refresh and
// link), with no "Pode fechar"; without Back, the page is as before.
func TestEditorResultGoesBack(t *testing.T) {
	const home = "http://127.0.0.1:47613/h/abc/volta"
	for _, p := range []resultPage{
		{Kind: "info", Title: "Edição cancelada", Message: "Nada foi alterado. Pode fechar esta janela."},
		{Kind: "ok", Title: "Alterações salvas no .env.enc", Message: "Pode fechar esta janela. O terminal mostra o mesmo resumo, só com nomes.", Changes: Changes{Changed: []string{"DB_URL"}}},
	} {
		with := p
		with.back(home)
		w := httptest.NewRecorder()
		writeResult(w, with)
		b := w.Body.String()
		if !strings.Contains(b, `<meta http-equiv="refresh" content="1;url=`+home+`">`) || !strings.Contains(b, `<a href="`+home+`">Voltar à home</a>`) || strings.Contains(b, "Pode fechar") {
			t.Errorf("%s: %s", p.Title, b)
		}
		without := p
		without.back("")
		w = httptest.NewRecorder()
		writeResult(w, without)
		if b := w.Body.String(); strings.Contains(b, "refresh") || !strings.Contains(b, "Pode fechar") {
			t.Errorf("%s sem a home: %s", p.Title, b)
		}
	}
}
