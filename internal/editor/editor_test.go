package editor

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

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
		if !strings.Contains(b, `<meta http-equiv="refresh" content="1;url=`+home+`">`) || !strings.Contains(b, `<a href="`+home+`">Voltar ao EnvGuard</a>`) || strings.Contains(b, "Pode fechar") {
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

func encSession(t *testing.T, plain string) (*Session, age.Identity) {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	recips := []age.Recipient{id.Recipient()}
	f, err := envfile.ParsePlain([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, l := range f.Vars() {
		values[l.Key] = l.Value
	}
	f.Recipients = []string{id.Recipient().String()}
	if err := f.EncryptAll(recips); err != nil {
		t.Fatal(err)
	}
	return &Session{FileLabel: ".env.enc", File: f, Values: values, Recips: recips}, id
}

func postForm(form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/e/x/save", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

// The summary is the difference between the names and values before and
// after (QA achados 10 e 70): a renamed variable is one new plus one
// removed, and a name that comes back with another value is changed, never
// "added" and "removed" at once. Swapping two names keeps both variables.
func TestApplyChangesAreTheDifference(t *testing.T) {
	const plain = "A=ENVGUARD_CANARY_ap_a\nB=ENVGUARD_CANARY_ap_b\nNOVA_VAR=ENVGUARD_CANARY_ap_n\n"
	base := func() url.Values {
		return url.Values{
			"o0": {"A"}, "k0": {"A"}, "v0": {"ENVGUARD_CANARY_ap_a"},
			"o1": {"B"}, "k1": {"B"}, "v1": {"ENVGUARD_CANARY_ap_b"},
			"o2": {"NOVA_VAR"}, "k2": {"NOVA_VAR"}, "v2": {"ENVGUARD_CANARY_ap_n"},
		}
	}
	for _, tc := range []struct {
		name   string
		edit   func(url.Values)
		want   Changes
		result map[string]string
	}{
		{"renomear e adicionar o nome antigo", func(f url.Values) {
			f.Set("k2", "TOKEN")
			f.Set("nk0", "NOVA_VAR")
			f.Set("nv0", "ENVGUARD_CANARY_ap_outro")
		}, Changes{Added: []string{"TOKEN"}, Changed: []string{"NOVA_VAR"}},
			map[string]string{"A": "ENVGUARD_CANARY_ap_a", "B": "ENVGUARD_CANARY_ap_b", "TOKEN": "ENVGUARD_CANARY_ap_n", "NOVA_VAR": "ENVGUARD_CANARY_ap_outro"}},
		{"renomear", func(f url.Values) { f.Set("k0", "DB_URL") },
			Changes{Added: []string{"DB_URL"}, Removed: []string{"A"}},
			map[string]string{"DB_URL": "ENVGUARD_CANARY_ap_a", "B": "ENVGUARD_CANARY_ap_b", "NOVA_VAR": "ENVGUARD_CANARY_ap_n"}},
		{"trocar dois nomes", func(f url.Values) { f.Set("k0", "B"); f.Set("k1", "A") },
			Changes{Changed: []string{"A", "B"}},
			map[string]string{"B": "ENVGUARD_CANARY_ap_a", "A": "ENVGUARD_CANARY_ap_b", "NOVA_VAR": "ENVGUARD_CANARY_ap_n"}},
		{"renomear para o nome de uma removida", func(f url.Values) { f.Set("d1", "1"); f.Set("k0", "B") },
			Changes{Changed: []string{"B"}, Removed: []string{"A"}},
			map[string]string{"B": "ENVGUARD_CANARY_ap_a", "NOVA_VAR": "ENVGUARD_CANARY_ap_n"}},
	} {
		s, id := encSession(t, plain)
		form := base()
		tc.edit(form)
		data, ch, err := s.apply(postForm(form))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if strings.Join(ch.Added, ",") != strings.Join(tc.want.Added, ",") || strings.Join(ch.Changed, ",") != strings.Join(tc.want.Changed, ",") || strings.Join(ch.Removed, ",") != strings.Join(tc.want.Removed, ",") {
			t.Errorf("%s: resumo %+v, esperado %+v", tc.name, ch, tc.want)
		}
		f, err := envfile.ParseEnc(data)
		if err != nil {
			t.Fatal(err)
		}
		kvs, err := f.DecryptAll(id)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, kv := range kvs {
			got[kv.Key] = kv.Value
		}
		if len(got) != len(tc.result) {
			t.Errorf("%s: %d variáveis, esperado %d", tc.name, len(got), len(tc.result))
		}
		for k, v := range tc.result {
			if got[k] != v {
				t.Errorf("%s: %s com o valor errado", tc.name, k)
			}
		}
	}

	// Renaming keeps the ciphertext of an unchanged value; two names that
	// end up equal are refused.
	s, _ := encSession(t, plain)
	form := base()
	form.Set("k0", "DB_URL")
	data, _, err := s.apply(postForm(form))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "DB_URL="+s.File.Vars()[0].Value) {
		t.Error("renomear cifrou o valor de novo")
	}
	form = base()
	form.Set("k0", "B")
	if _, _, err := s.apply(postForm(form)); err == nil || !strings.Contains(err.Error(), "mais de uma vez") {
		t.Errorf("nome repetido: %v", err)
	}
}

// QA achados 53, 67 e 56: Enter in a field never submits (the form's first
// button is a hidden, disabled one, so it is never Cancelar); the page names
// the project and says how long it stays open, with the way back.
func TestEditorPage(t *testing.T) {
	s, _ := encSession(t, "A=ENVGUARD_CANARY_pg_a\n")
	s.Project = "loja-api"
	s.Back = "http://127.0.0.1:47613/h/abc/volta"
	s.deadline = time.Now().Add(5 * time.Minute)
	w := httptest.NewRecorder()
	s.renderData(w, "/e/x", "", "", 200)
	page := w.Body.String()
	form := page[strings.Index(page, `<form class="card editor"`):]
	first := regexp.MustCompile(`<button[^>]*type="submit"[^>]*>`).FindString(form)
	if !strings.Contains(first, `class="padrao"`) || !strings.Contains(first, " disabled") {
		t.Errorf("o primeiro botão do formulário (o do Enter) é %s", first)
	}
	if !strings.Contains(page, "<title>EnvGuard · Editar loja-api · .env.enc</title>") || !strings.Contains(page, `loja-api · .env.enc · <span id="count">1 variável</span>`) {
		t.Error("a página não diz qual projeto está aberto")
	}
	m := regexp.MustCompile(`data-segundos="(\d+)" data-volta="([^"]+)"`).FindStringSubmatch(page)
	if m == nil || len(m[1]) != 3 || m[1] < "290" || m[1] > "300" || m[2] != s.Back {
		t.Errorf("aviso de tempo: %v", m)
	}
}

// QA achado 56: a save that arrives after the editor closed by time is not
// written and gets a page that says so and leads back to the home.
func TestEditorExpiredSave(t *testing.T) {
	s, _ := encSession(t, "A=ENVGUARD_CANARY_ex_a\n")
	s.Timeout = 30 * time.Millisecond
	s.Back = "http://127.0.0.1:47613/h/abc/volta"
	saved := false
	s.Save = func([]byte, Changes) error { saved = true; return nil }
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	_, done, err := s.Continue(context.Background(), nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrExpired) {
		t.Fatalf("done = %v", err)
	}
	resp, err := srv.Client().PostForm(srv.URL+"/e/x/save", url.Values{"csrf": {s.csrf}, "o0": {"A"}, "k0": {"A"}, "v0": {"ENVGUARD_CANARY_ex_b"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if saved {
		t.Error("salvou depois de expirar")
	}
	if !strings.Contains(string(b), "fechou por tempo") || !strings.Contains(string(b), `<a href="`+s.Back+`">Voltar ao EnvGuard</a>`) || strings.Contains(string(b), "ENVGUARD_CANARY") {
		t.Errorf("página depois de expirar: %s", b)
	}
}

// Achado 18 da QA: a variable that only got another name is "renomeada" on
// the result page, like the label of its line and the footer; the terminal
// and the audit still get it as added and removed.
func TestRenameIsOneChange(t *testing.T) {
	s, _ := encSession(t, "A=ENVGUARD_CANARY_rn_a\nB=ENVGUARD_CANARY_rn_b\n")
	form := url.Values{
		"o0": {"A"}, "k0": {"TOKEN"}, "v0": {"ENVGUARD_CANARY_rn_a"},
		"o1": {"B"}, "k1": {"B"}, "v1": {"ENVGUARD_CANARY_rn_b"},
	}
	_, ch, err := s.apply(postForm(form))
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Renamed) != 1 || ch.Renamed[0] != (Rename{From: "A", To: "TOKEN"}) {
		t.Fatalf("renomeadas: %+v", ch.Renamed)
	}
	if strings.Join(ch.Added, ",") != "TOKEN" || strings.Join(ch.Removed, ",") != "A" || len(ch.AddedOnly())+len(ch.RemovedOnly()) != 0 {
		t.Fatalf("resumo: %+v", ch)
	}
	var b strings.Builder
	if err := resultTmpl.Execute(&b, resultPage{Kind: "ok", Title: "Alterações salvas", Changes: ch}); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	if !strings.Contains(page, "Renomeada") || !strings.Contains(page, "A → TOKEN") || strings.Contains(page, ">Nova<") || strings.Contains(page, ">Removida<") {
		t.Fatalf("página do resultado: %s", page)
	}
	// Swapping two names is two changed values, not renames.
	form.Set("k0", "B")
	form.Set("k1", "A")
	if _, ch, _ := s.apply(postForm(form)); len(ch.Renamed) != 0 || len(ch.Changed) != 2 {
		t.Fatalf("troca de nomes: %+v", ch)
	}
}

// Achados 18, 23, 26 e 27 da QA, no script e no estilo do editor: the footer
// counts a renamed variable once; leaving with changes not saved asks first;
// the "Baixar sem salvar?" text; no empty badge on a new empty line.
func TestEditorScriptQA3(t *testing.T) {
	for _, want := range []string{`" renomeada"`, `addEventListener("beforeunload"`, "as alterações que você ainda não salvou vão se perder"} {
		if !strings.Contains(pageJS, want) {
			t.Errorf("editor.js sem %q", want)
		}
	}
	if strings.Contains(pageJS, "que você fez ainda não foram salvas vão se perder") {
		t.Error("frase antiga do Baixar sem salvar")
	}
	if !strings.Contains(pageHTML, ".row .badge:empty { visibility:hidden; }") {
		t.Error("selo vazio visível na linha nova")
	}
}
