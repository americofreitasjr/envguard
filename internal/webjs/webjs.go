// Package webjs holds the scripts of the local pages (home, setup, editor) in
// one place (doc 06 §25.3).
//
// Each file in js/ registers one behavior with EG.comportamento(name, fn);
// the HTML turns it on with data-eg="name" (several names, separated by
// spaces). The files are embedded and joined, in name order, into a single
// script that the page writes once and the CSP allows by its hash, so no
// other script runs: not an inline one, not one injected through a name that
// escaped html/template.
//
// Rules, checked by TestScriptRules: the page works without the script (a
// behavior only improves what already works with HTML); no eval, new
// Function, innerHTML, inline handlers or other origins.
package webjs

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"html/template"
	"io/fs"
	"sort"
	"strings"
)

//go:embed js/*.js
var files embed.FS

// CSS styles what the behaviors show (the "Gravando…" spinner). Pages put it
// in their <style>.
const CSS = `.eg-busy{pointer-events:none;opacity:.85}
.eg-busy::before{content:"";display:inline-block;width:12px;height:12px;margin-right:8px;vertical-align:-2px;border:2px solid currentColor;border-right-color:transparent;border-radius:50%;animation:eg-spin .7s linear infinite}
form.eg-sending button:not(.eg-busy),form.eg-sending .btn:not(.eg-busy){pointer-events:none;opacity:.55}
@keyframes eg-spin{to{transform:rotate(360deg)}}
@media (prefers-reduced-motion:reduce){.eg-busy::before{animation:none;border-right-color:currentColor;opacity:.6}}`

var bundle, hash = build()

func build() (string, string) {
	names, err := fs.Glob(files, "js/*.js")
	if err != nil {
		panic(err)
	}
	sort.Strings(names) // nucleo.js is 00-nucleo.js: first
	var b strings.Builder
	for _, n := range names {
		data, err := files.ReadFile(n)
		if err != nil {
			panic(err)
		}
		b.Write(data)
		b.WriteString("\n")
	}
	s := b.String()
	sum := sha256.Sum256([]byte(s))
	return s, "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// Script is the joined script, for <script>{{.}}</script>.
func Script() template.JS { return template.JS(bundle) }

// Style is CSS for a template.
func Style() template.CSS { return template.CSS(CSS) }

// Source is the CSP source that allows the script and nothing else.
func Source() string { return hash }

// CSP is the Content-Security-Policy of a page that runs the script: the same
// as a page without script, plus script-src with only its hash.
func CSP() string {
	return "default-src 'none'; script-src " + hash + "; style-src 'unsafe-inline'; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}

// Files lists the behavior files, for tests.
func Files() map[string]string {
	out := map[string]string{}
	names, _ := fs.Glob(files, "js/*.js")
	for _, n := range names {
		data, _ := files.ReadFile(n)
		out[n] = string(data)
	}
	return out
}
