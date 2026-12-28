package editor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// T325 (doc 06 §54): the inherited variables come after the file's own, read
// only and outside the form's names, and count in the total, except the ones
// the file has with the same name. With EG_TELAS, writes the page, for the
// manual (fictitious values).
func TestT325InheritedRows(t *testing.T) {
	s, _ := encSession(t, "DATABASE_URL=postgres://loja:senha-ficticia@db.exemplo:5432/loja\nJWT_SECRET=valor-ficticio-jwt\nSTRIPE_KEY=valor-ficticio-stripe\n")
	s.FileLabel = "loja-api · dev"
	n := 0
	open := func() error { n++; return nil }
	s.Inherited = []Inherited{
		{Key: "REDIS_URL", Value: "redis://valor-ficticio", From: "comuns · dev", Open: open},
		{Key: "SMTP_HOST", Value: "smtp.exemplo", From: "comuns · dev", Open: open},
		{Key: "JWT_SECRET", Value: "outro", From: "comuns · dev", Open: open},
	}
	w := httptest.NewRecorder()
	s.renderData(w, "/e/x", "", "", 200)
	page := w.Body.String()
	if !strings.Contains(page, "5 variáveis") {
		t.Error("o total não conta as herdadas, ou conta a que o arquivo troca")
	}
	list := page[strings.Index(page, `id="herdadas"`):]
	list = list[:strings.Index(list, `<template`)]
	if strings.Count(list, " readonly") != 6 || strings.Contains(list, ` name="`) || strings.Contains(list, "trash") || strings.Contains(list, "gerar") {
		t.Error("uma herdada pode ser editada, enviada, removida ou gerada")
	}
	if strings.Count(list, `data-dica="Editar em comuns · dev"`) != 3 || strings.Index(page, `id="rows"`) > strings.Index(page, `id="herdadas"`) {
		t.Error("falta o ícone de editar na origem, ou as herdadas não vêm depois")
	}
	if n != 0 {
		t.Error("mostrar a página abriu a origem")
	}
	if dir := os.Getenv("EG_TELAS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "30-editor.html"), []byte(page), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.Inherited, s.InheritNote = nil, "O ambiente loja-api · dev herda variáveis de comuns · dev, que não existe mais."
	w = httptest.NewRecorder()
	s.renderData(w, "/e/x", "", "", 200)
	if p := w.Body.String(); strings.Contains(p, `id="herdadas"`) || !strings.Contains(p, "As variáveis herdadas não puderam ser abertas. O ambiente loja-api") {
		t.Error("sem as herdadas, a página não diz por quê")
	}
}

// T325: Editar em… needs the page's own csrf and header, opens only a row that
// exists, and says why when it cannot; the answers never have a value.
func TestT325OpenOrigin(t *testing.T) {
	s, _ := encSession(t, "A=valor-ficticio\n")
	var fail error
	n := 0
	s.Inherited = []Inherited{{Key: "B", Value: "ENVGUARD_CANARY_origem", From: "comuns · dev", Open: func() error { n++; return fail }}, {Key: "C", From: "x"}}
	mux := http.NewServeMux()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, _, err := s.Continue(ctx, nil, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }, "/e/x"); err != nil {
		t.Fatal(err)
	}
	ask := func(row, csrf, header string) (int, string) {
		r := httptest.NewRequest(http.MethodPost, "/e/x/origem", strings.NewReader(url.Values{"csrf": {csrf}, "n": {row}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-EnvGuard", header)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		row, csrf, header string
		want              int
	}{{"0", "x", "fetch", 403}, {"0", s.csrf, "", 400}, {"1", s.csrf, "fetch", 400}, {"2", s.csrf, "fetch", 400}, {"-1", s.csrf, "fetch", 400}, {"", s.csrf, "fetch", 400}} {
		if code, _ := ask(c.row, c.csrf, c.header); code != c.want {
			t.Errorf("%+v = %d", c, code)
		}
	}
	if n != 0 {
		t.Fatal("um pedido recusado abriu a origem")
	}
	if code, b := ask("0", s.csrf, "fetch"); code != 200 || n != 1 || !strings.Contains(b, "comuns · dev") || strings.Contains(b, "CANARY") {
		t.Errorf("Editar em… = %d %s", code, b)
	}
	fail = errors.New("já existe outro pedido aberto")
	if code, b := ask("0", s.csrf, "fetch"); code != 409 || !strings.Contains(b, "já existe outro pedido aberto") {
		t.Errorf("com erro = %d %s", code, b)
	}
}

// T326 (doc 06 §55): Gerar valor. 32 letters and digits from the browser's
// crypto, every character equally likely, and only the password of an address
// changes.
func TestT326Generate(t *testing.T) {
	if strings.Contains(pageJS, "Math.random") {
		t.Fatal("valor gerado sem o gerador seguro do navegador")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem node")
	}
	cut := regexp.MustCompile(`(?s)  var LETRAS = .*?\n  function note\(`).FindString(pageJS)
	if cut == "" {
		t.Fatal("não achei o gerador no editor.js")
	}
	js := `var window = { crypto: globalThis.crypto };` + strings.TrimSuffix(cut, "  function note(") + `
var c = {}, n = 0;
for (var i = 0; i < 4000; i++) { var s = strong(); if (!/^[A-Za-z0-9]{32}$/.test(s)) throw "forma " + s.length; for (var ch of s) { c[ch] = (c[ch] || 0) + 1; n++; } }
var e = n / 62, x = 0; for (var ch of LETRAS) x += Math.pow((c[ch] || 0) - e, 2) / e;
if (x > 150) throw "caracteres desiguais: " + x; // 61 degrees of freedom: p < 1e-8
[["", "N"], ["antigo", "N"],
 ["postgres://loja:velha@db:5432/loja?x=1", "postgres://loja:N@db:5432/loja?x=1"],
 ["redis://:velha@cache/0", "redis://:N@cache/0"],
 ["mongodb+srv://u:a@b@h/d", "mongodb+srv://u:N@h/d"],
 ["https://exemplo.com/a:b@c", null], ["https://exemplo.com", null], ["postgres://loja@db/loja", null],
].forEach(function (t) { var g = withNew(t[0], "N"); if (g !== t[1]) throw t[0] + " → " + g; });
console.log("ok");`
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("%v %s", err, out)
	}
}
