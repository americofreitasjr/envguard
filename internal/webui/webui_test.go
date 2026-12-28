package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// T113: one script, allowed by its hash; each file registers a behavior and
// none uses what doc 06 §25.3 forbids. fetch only in the behaviors listed in
// FetchFiles (such as "aprovar" and "mais-tempo", whose pages have connect-src 'self').
func TestScriptRules(t *testing.T) {
	sum := sha256.Sum256([]byte(string(Script())))
	if Source() != "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'" {
		t.Fatal("o hash não é o do script")
	}
	if !strings.Contains(CSP(), "script-src "+Source()+";") || strings.Contains(CSP(), "unsafe-inline';") && strings.Contains(CSP(), "script-src 'unsafe") {
		t.Fatalf("CSP: %s", CSP())
	}
	if strings.Contains(CSP(), "connect-src") {
		t.Fatal("o CSP comum não libera fetch")
	}
	forbidden := regexp.MustCompile(`\beval\s*\(|new\s+Function|innerHTML|outerHTML|insertAdjacentHTML|document\.write|setAttribute\(\s*["']on|\.on[a-z]+\s*=|https?://|import\s*\(|XMLHttpRequest|WebSocket|EventSource|sendBeacon|\.method\.`)
	fetch := regexp.MustCompile(`fetch\s*\(`)
	files := Files()
	if len(files) < 3 {
		t.Fatal("faltam arquivos")
	}
	for name, src := range files {
		if m := forbidden.FindString(src); m != "" {
			t.Errorf("%s usa %q", name, m)
		}
		if fetch.MatchString(src) && !FetchFiles[name] {
			t.Errorf("%s usa fetch", name)
		}
		if !strings.HasSuffix(name, "00-nucleo.js") && !strings.Contains(src, `EG.comportamento("`) {
			t.Errorf("%s não registra um comportamento", name)
		}
	}
	for name := range FetchFiles {
		if _, ok := files[name]; !ok {
			t.Errorf("FetchFiles lista %s, que não existe", name)
		}
	}
	if !strings.HasPrefix(string(Script()), "// Núcleo") {
		t.Error("o núcleo precisa vir primeiro")
	}
}

// pages are the seven local pages (doc 06 §27.2), from this package.
var pages = []string{
	"../homepage/homepage.html",
	"../setup/setup.html",
	"../release/approve.html",
	"../release/passkey_register.html",
	"../release/phone_pair.html",
	"../editor/editor.html",
	"../export/export.html",
	"../logpage/logpage.html",
}

// T116 (doc 06 §27.2): every local page starts its <style> with the common
// style of the package and keeps only its own rules: none redefines :root or
// a common variable. The audit fragment, shared by the home and the log
// page, follows the same rule.
func TestPagesUseCommonStyle(t *testing.T) {
	base := Styles()["css/00-base.css"]
	if !strings.Contains(base, ":root {") || !strings.HasPrefix(string(Style()), "/* Visual único") {
		t.Fatal("o estilo comum precisa vir primeiro, com as variáveis")
	}
	if !strings.Contains(string(Style()), ".eg-busy") {
		t.Fatal("o estilo do indicador Gravando… precisa estar no pacote")
	}
	for _, want := range []string{"@media (max-width: 900px)", "table { display:block; overflow-x:auto; }", "max-width:calc(100vw - 32px)", ".btn.primary", ".tag.ok", ".opt", ".warnbox", ".err-msg", ".modal:target"} {
		if !strings.Contains(base, want) {
			t.Errorf("o estilo comum não tem %q", want)
		}
	}
	vars := map[string]bool{}
	for _, m := range regexp.MustCompile(`(--[a-z0-9-]+)\s*:`).FindAllStringSubmatch(base, -1) {
		vars[m[1]] = true
	}
	if len(vars) < 20 {
		t.Fatalf("variáveis comuns: %d", len(vars))
	}
	def := regexp.MustCompile(`(--[a-z0-9-]+)\s*:`)
	check := func(name, css string) {
		if strings.Contains(css, ":root") {
			t.Errorf("%s redefine :root", name)
		}
		for _, m := range def.FindAllStringSubmatch(css, -1) {
			t.Errorf("%s define a variável %s (as variáveis ficam só no pacote)", name, m[1])
		}
		for _, m := range regexp.MustCompile(`var\((--[a-z0-9-]+)\)`).FindAllStringSubmatch(css, -1) {
			if !vars[m[1]] {
				t.Errorf("%s usa a variável %s, que não existe no estilo comum", name, m[1])
			}
		}
	}
	styleRE := regexp.MustCompile(`(?s)<style>(.*?)</style>`)
	for _, p := range pages {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		html := string(data)
		styles := styleRE.FindAllStringSubmatch(html, -1)
		if len(styles) != 1 || !strings.HasPrefix(styles[0][1], "\n{{egStyle}}\n") {
			t.Errorf("%s: o <style> precisa começar com o estilo do pacote ({{egStyle}})", filepath.Base(p))
			continue
		}
		check(filepath.Base(p), styles[0][1])
		if regexp.MustCompile(`style="[^"]*--[a-z0-9-]+\s*:`).MatchString(html) {
			t.Errorf("%s define variável em style=", filepath.Base(p))
		}
	}
	frag, err := os.ReadFile("../logpage/audit.html")
	if err != nil {
		t.Fatal(err)
	}
	css, _, _ := strings.Cut(string(frag), `{{define "audit-body"}}`)
	check("audit.html", css)
}

// T119 (doc 06 §27.5, static rules): the "modal" behavior closes with Esc and
// a click outside (taking the hash out without reloading), focuses the first
// field, gives the focus back to the opener and keeps Tab inside.
func TestModalBehavior(t *testing.T) {
	src := Files()["js/20-modal.js"]
	for _, want := range []string{
		`EG.comportamento("modal"`,
		`ev.key === "Escape"`, `ev.target === atual`,
		`history.replaceState(null, "", location.pathname + location.search)`,
		`focarPrimeiro`, `INPUT|SELECT|TEXTAREA`,
		`abridor`, `volta.focus()`,
		`ev.key !== "Tab"`, `ultimo.focus()`, `primeiro.focus()`,
		`"hashchange"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("20-modal.js sem %q", want)
		}
	}
	if strings.Contains(src, "location.reload") || strings.Contains(src, "location.href =") {
		t.Error("fechar o modal não pode recarregar a página")
	}
	// The core accepts several behaviors in one data-eg (data-eg="gravando modal").
	if !strings.Contains(Files()["js/00-nucleo.js"], `split(/\s+/)`) {
		t.Error("o núcleo precisa aceitar uma lista de comportamentos")
	}
}

// Gravando… (doc 06 §25.4) with buttons outside the form, tied by
// form="…" (the names in "▸ nomes", §27.4): releasing the form and coming
// back from the browser cache release those buttons too.
func TestGravandoReleasesButtonsOutsideTheForm(t *testing.T) {
	src := Files()["js/10-gravando.js"]
	for _, want := range []string{
		`document.querySelectorAll(".eg-busy")`, `b.form !== form`,
		`document.querySelectorAll("form.eg-sending, .eg-busy")`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("10-gravando.js sem %q", want)
		}
	}
	if strings.Contains(src, `form.querySelectorAll(".eg-busy")`) || strings.Contains(src, `"form.eg-sending, form .eg-busy"`) {
		t.Error("o Gravando… só solta os botões de dentro do formulário")
	}
}

// Achado 59: "baixar" disables only the marked buttons, after the submission
// (a button disabled during the event would not be sent), not for Cancelar
// or Voltar ao EnvGuard (formaction), and only when the fields are what the server
// accepts. Its text comes from the page.
func TestBaixarBehavior(t *testing.T) {
	src := Files()["js/40-baixar.js"]
	for _, want := range []string{
		`EG.comportamento("baixar"`, `hasAttribute("formaction")`, `setTimeout(`,
		`[data-eg-baixar-fim]`, `el.disabled = true`, `[data-eg-aviso]`,
		`getAttribute("data-eg-feito")`, `textContent`, `"texto_puro"`, `a.value === b.value`,
		// T163: in the home's window, back to the home 3 s after the download.
		`getAttribute("data-volta")`, `location.replace(volta)`, `}, 3000)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("40-baixar.js sem %q", want)
		}
	}
	if strings.Contains(src, "preventDefault()") {
		t.Error("baixar não pode impedir o envio")
	}
}

// "acompanhar" reloads the home only when the person is back to it, with no
// modal open, no field in focus and no section opened by hand.
func TestAcompanharBehavior(t *testing.T) {
	src := Files()["js/50-acompanhar.js"]
	for _, want := range []string{
		`EG.comportamento("acompanhar"`, `location.reload()`, `document.hasFocus()`,
		`".modal:target, .modal.open"`, `INPUT|SELECT|TEXTAREA`, `"toggle"`, `"focus"`,
		// Doc 06 §35.2: the key of this computer, selected to check it, does
		// not hold the page that waits for the access.
		`!ativo.readOnly`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("50-acompanhar.js sem %q", want)
		}
	}
	if regexp.MustCompile(`setInterval`).MatchString(src) {
		t.Error("acompanhar não recarrega por intervalo fixo")
	}
}

// Achados 62 e novo 24: "atual" recarrega a página que volta do cache de
// voltar do navegador. Achado novo 9: a página 404 comum, em português, sem
// script.
func TestAtualAndNotFound(t *testing.T) {
	src := Files()["js/15-atual.js"]
	if !strings.Contains(src, `EG.comportamento("atual"`) || !strings.Contains(src, `"pageshow"`) || !strings.Contains(src, "e.persisted") || !strings.Contains(src, "location.reload()") {
		t.Error("atual sem recarregar no pageshow")
	}
	w := httptest.NewRecorder()
	WriteNotFound(w, "Texto <b>escapado</b>.")
	body := w.Body.String()
	if w.Code != 404 || !strings.Contains(body, "Página não encontrada") || !strings.Contains(body, `lang="pt-BR"`) || strings.Contains(body, "<script") || strings.Contains(body, "<b>escapado") {
		t.Errorf("404: %d %s", w.Code, body)
	}
}

// B8 do manual: o comportamento "marcados" existe e não usa innerHTML.
func TestMarcados(t *testing.T) {
	src := Files()["js/25-marcados.js"]
	if !strings.Contains(src, `EG.comportamento("marcados"`) || !strings.Contains(src, "excluir ") || strings.Contains(src, "innerHTML") {
		t.Error("comportamento marcados ausente ou fora das regras")
	}
}

// T158 (doc 06 §29.4): the approval page's expired text says what did not
// happen by the page's operation (data-nada), not always "Nada foi liberado.".
func TestAprovarExpiredTextByOperation(t *testing.T) {
	src := Files()["js/30-aprovar.js"]
	if !strings.Contains(src, `getAttribute("data-nada")`) || strings.Contains(src, `acabou. Nada foi liberado."`) {
		t.Error("30-aprovar.js com o texto fixo de prazo esgotado")
	}
}

// T160 (doc 06 §29.6): a code already used comes with the seconds until the
// next one; the page counts them down and clears the field.
func TestAprovarCountsDownUsedCode(t *testing.T) {
	src := Files()["js/30-aprovar.js"]
	for _, want := range []string{`d.espera > 0`, `setInterval(`, `clearInterval(`, `c.value = ""`} {
		if !strings.Contains(src, want) {
			t.Errorf("30-aprovar.js sem %q", want)
		}
	}
	// Any new answer stops the countdown first: otherwise it would write
	// "já usado" over the new message (a wrong code typed meanwhile).
	i := strings.Index(src, "function answer(d) {")
	j := strings.Index(src, `d.resultado === "continuar"`)
	if i < 0 || j < i || !strings.Contains(src[i:j], "clearInterval(relogio)") {
		t.Error("30-aprovar.js: a resposta nova não para a contagem do código já usado")
	}
}

// T162 (doc 06 §29.8): "mais-tempo" only posts the CSRF to the editor's
// …/prazo with the fetch header, and hands the answer to the editor in an
// event; it never sends a field of the form (no value).
func TestMaisTempoBehavior(t *testing.T) {
	src := Files()["js/35-mais-tempo.js"]
	for _, want := range []string{
		`EG.comportamento("mais-tempo"`, `method: "POST"`, `"X-EnvGuard": "fetch"`, `credentials: "same-origin"`,
		`getAttribute("data-acao")`, `corpo.set("csrf"`, `new CustomEvent("eg-prazo"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("35-mais-tempo.js sem %q", want)
		}
	}
	if strings.Contains(src, "FormData") || strings.Contains(src, "querySelector") {
		t.Error("mais-tempo não pode mandar campos do formulário")
	}
	if !FetchFiles["js/35-mais-tempo.js"] || !FetchFiles["js/72-editar-origem.js"] || len(FetchFiles) != 5 {
		t.Errorf("FetchFiles: %v", FetchFiles)
	}
}

// T176 (doc 06 §31.1): the filter while typing reads only the names the
// page shows (data-busca) and keeps ?q= in the address.
func TestBuscarBehavior(t *testing.T) {
	src := Files()["js/45-buscar.js"]
	for _, want := range []string{`EG.comportamento("buscar"`, `"data-busca"`, "history.replaceState", `searchParams.set("q"`, "a[data-abrir]", "[data-eg-vazio]"} {
		if !strings.Contains(src, want) {
			t.Errorf("buscar sem %q", want)
		}
	}
	if strings.Contains(src, "textContent.toLowerCase") || strings.Contains(src, "innerText") {
		t.Error("buscar compara o texto da página, não só os nomes marcados")
	}
}

// T315 (doc 06 §53): the menus are a <details>, which opens with the
// keyboard and without script; Esc closes and gives the focus back, a click
// outside closes, and opening one closes the others.
func TestMenuBehavior(t *testing.T) {
	src := Files()["js/47-menu.js"]
	for _, want := range []string{`EG.comportamento("menu"`, `ev.key === "Escape"`, "botao.focus()", "ev.stopPropagation()", `querySelectorAll("details.mais[open]")`, "!menu.contains(ev.target)"} {
		if !strings.Contains(src, want) {
			t.Errorf("menu sem %q", want)
		}
	}
}

// T203 (doc 06 §35.3): Ligar todas counts the projects checked on the
// button, and turns it off with none.
func TestLigarTodasBehavior(t *testing.T) {
	src := Files()["js/27-ligar-todas.js"]
	if !strings.Contains(src, `EG.comportamento("ligar-todas"`) || !strings.Contains(src, "input[name=ligar]:checked") || !strings.Contains(src, "Usar 1 pasta") || !strings.Contains(src, "disabled") {
		t.Error("comportamento ligar-todas ausente ou incompleto")
	}
}

// The hidden attribute wins over .btn's display (achado do autor no teste da
// rc.10: "Mais 10 minutos" aparecia fora da hora).
func TestHiddenWinsOverButtonDisplay(t *testing.T) {
	css := Styles()["css/00-base.css"]
	i := strings.Index(css, "[hidden] { display:none !important; }")
	if i < 0 || i > strings.Index(css, ".btn {") {
		t.Error("00-base.css sem a regra [hidden] antes do .btn")
	}
}

// Teste da rc.11: a home tinha barra de rolagem mesmo cabendo na janela (a
// faixa da versão de teste somava à altura de 100vh). A página cabe na janela
// e quem rola é o conteúdo.
func TestHomeFitsWindow(t *testing.T) {
	css := Styles()["css/00-base.css"]
	for _, want := range []string{
		"body:has(> .app) { display:flex; flex-direction:column; height:100vh; height:100dvh; overflow:hidden; }",
		"body:has(> .app) > .app { flex:1; min-height:0; }",
		"body:has(> .app) > .app > main, body:has(> .app) > .app > aside { overflow-y:auto; }",
		// The scroll left inside the home has its look (teste da rc.12).
		"::-webkit-scrollbar-thumb { background:var(--border);",
		"::-webkit-scrollbar-track { background:transparent;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("00-base.css sem %q", want)
		}
	}
}

// An error text takes its own line in a field or a cell, but a tag ("negado",
// "não conferido") keeps its size: the rule must leave the tags out.
func TestErrorTextRuleLeavesTagsOut(t *testing.T) {
	rule := regexp.MustCompile(`(?m)^.*(?:\.field|td) \.bad[^{]*\{[^}]*display:block`)
	found := rule.FindAllString(string(Style()), -1)
	if len(found) == 0 {
		t.Fatal("a regra do erro no campo sumiu")
	}
	for _, r := range found {
		sel, _, _ := strings.Cut(r, "{")
		for _, one := range strings.Split(sel, ",") {
			if !strings.Contains(one, ".bad:not(.tag)") {
				t.Errorf("%q também pega as etiquetas", strings.TrimSpace(one))
			}
		}
	}
}
