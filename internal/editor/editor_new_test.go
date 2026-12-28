package editor

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// T374 (doc 06 §60): the editor of a new file starts with no variable or with
// names, needs at least one, accepts one without a value and says which.
func TestT374NewFile(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	saves := 0
	var data []byte
	var ch Changes
	start := func() *editorServer {
		return startEditor(t, context.Background(), &Session{New: true, Names: []string{"DB_URL", "TOKEN"}, FileLabel: "dev", File: &envfile.File{}, Values: map[string]string{},
			Recips: []age.Recipient{id.Recipient()}, Save: func(d []byte, c Changes) error { saves++; data, ch = d, c; return nil }})
	}
	e := start()
	_, page, _ := e.do(http.MethodGet, "", nil)
	for _, want := range []string{"<h1>Criar arquivo</h1>", `id="save" disabled>Criar arquivo<`, `id="rows" data-novo>`, `value="DB_URL"`, `value="TOKEN"`} {
		if !strings.Contains(page, want) {
			t.Errorf("falta %s", want)
		}
	}
	form := url.Values{"csrf": {e.s.csrf}}
	if code, page, _ := e.do(http.MethodPost, "/save", form); code != http.StatusBadRequest || !strings.Contains(page, "pelo menos uma variável") || saves != 0 {
		t.Fatalf("vazio = %d", code)
	}
	form.Set("nk0", "DB_URL")
	form.Set("nv0", "ENVGUARD_CANARY_t374")
	form.Set("nk1", "TOKEN")
	form.Set("nv1", "")
	if code, page, _ := e.do(http.MethodPost, "/save", form); code != http.StatusOK || !strings.Contains(page, "Arquivo criado") || strings.Contains(page+string(data), "ENVGUARD_CANARY_t374") {
		t.Fatalf("gravar = %d", code)
	}
	if err := e.wait(); err != nil || saves != 1 || !slices.Equal(ch.Blank, []string{"TOKEN"}) || !slices.Equal(ch.Added, []string{"DB_URL", "TOKEN"}) {
		t.Fatalf("%v: %+v", err, ch)
	}

	e = start()
	if _, page, _ := e.do(http.MethodPost, "/cancel", url.Values{"csrf": {e.s.csrf}}); !strings.Contains(page, "Nada foi criado") {
		t.Error("cancelar não diz que nada foi criado")
	}
	if err := e.wait(); !errors.Is(err, ErrCancelled) || saves != 1 {
		t.Fatalf("cancelar: %v", err)
	}
}
