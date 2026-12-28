// Package webui holds the look and the scripts of the local pages (home,
// setup, approval, passkey registration, editor, export and audit) in one
// place (doc 06 §25.3 and §27.2).
//
// css/ has the common style: css/00-base.css (variables, type, buttons,
// tags, fields, options, tables, cards, notices, modals and the rules by
// width) and the styles of the behaviors. Style joins them, in name order,
// for the page's <style>; the page writes its own rules after it and never
// redefines the common variables (:root).
//
// js/ has the behaviors. Each file registers one with
// EG.comportamento(name, fn); the HTML turns it on with data-eg="name"
// (several names, separated by spaces). The files are embedded and joined,
// in name order, into a single script that the page writes once and the CSP
// allows by its hash, so no other script runs: not an inline one, not one
// injected through a name that escaped html/template.
//
// Rules, checked by TestScriptRules: the page works without the script (a
// behavior only improves what already works with HTML); no eval, new
// Function, innerHTML, inline handlers or other origins; fetch only in the
// behaviors listed in FetchFiles, on pages whose CSP has connect-src 'self'.
package webui

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"html/template"
	"io/fs"
	"net/http"
	"sort"
	"strings"
)

//go:embed js/*.js css/*.css
var files embed.FS

// FetchFiles are the behaviors that may use fetch: "aprovar", which runs on
// the approval page, "parear-celular", on the pairing page that follows it
// (doc 06 §39.5), "mais-tempo" and "editar-origem", on the editor
// (doc 06 §29.8, §54), and "versao-nova", on the pages of the home (doc 06
// §51); these pages have connect-src 'self'. Elsewhere the CSP has no
// connect-src, so a fetch would be blocked anyway.
var FetchFiles = map[string]bool{"js/30-aprovar.js": true, "js/32-parear-celular.js": true, "js/35-mais-tempo.js": true, "js/52-versao-nova.js": true, "js/72-editar-origem.js": true}

var (
	bundle = join("js/*.js")
	style  = join("css/*.css")
	hash   = func() string {
		sum := sha256.Sum256([]byte(bundle))
		return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}()
)

func join(pattern string) string {
	names, err := fs.Glob(files, pattern)
	if err != nil {
		panic(err)
	}
	sort.Strings(names) // 00-nucleo.js and 00-base.css first
	var b strings.Builder
	for _, n := range names {
		data, err := files.ReadFile(n)
		if err != nil {
			panic(err)
		}
		b.Write(data)
		b.WriteString("\n")
	}
	return b.String()
}

// Script is the joined script, for <script>{{.}}</script>.
func Script() template.JS { return template.JS(bundle) }

// Style is the joined common style, for the start of the page's <style>.
func Style() template.CSS { return template.CSS(style) }

// Funcs are the template functions egScript and egStyle.
func Funcs() template.FuncMap {
	return template.FuncMap{"egScript": Script, "egStyle": Style}
}

// Source is the CSP source that allows the script and nothing else.
func Source() string { return hash }

// CSP is the Content-Security-Policy of a page that runs the script: the same
// as a page without script, plus script-src with only its hash.
func CSP() string {
	return "default-src 'none'; script-src " + hash + "; style-src 'unsafe-inline'; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}

// Files lists the behavior files, for tests.
func Files() map[string]string { return list("js/*.js") }

// Styles lists the style files, for tests.
func Styles() map[string]string { return list("css/*.css") }

func list(pattern string) map[string]string {
	out := map[string]string{}
	names, _ := fs.Glob(files, pattern)
	for _, n := range names {
		data, _ := files.ReadFile(n)
		out[n] = string(data)
	}
	return out
}

// notFoundTmpl is the "Página não encontrada" of the local pages (achados 21
// e novo 9): in Portuguese, with the common look and no script, so that it
// works under any of their CSPs.
var notFoundTmpl = template.Must(template.New("404").Funcs(Funcs()).Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>EnvGuard · Página não encontrada</title>
<style>{{egStyle}}</style></head>
<body><main class="solo card"><h1>Página não encontrada</h1><p class="hint">{{.}}</p></main></body></html>`))

// WriteNotFound answers 404 with the "Página não encontrada" page and text.
// The caller sets the security headers (CSP, no-store) before.
func WriteNotFound(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_ = notFoundTmpl.Execute(w, text)
}
