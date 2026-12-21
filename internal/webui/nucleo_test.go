package webui

import (
	"os/exec"
	"strings"
	"testing"
)

// Telas do manual da rc.11: um comportamento com hífen no nome
// ("gerar-senha") virava uma chave inválida do dataset, que lança
// SyntaxError no navegador e parava os outros scripts da página. Roda o
// núcleo no node, com um dataset que recusa as mesmas chaves que o navegador.
func TestNucleoHyphenatedName(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem node")
	}
	stub := `
var ok = [];
function el(names) {
  var ds = new Proxy({}, { set: function (o, k, v) {
    if (/-[a-z]/.test(k)) { throw new SyntaxError("chave inválida: " + k); }
    o[k] = v; return true; } });
  return { dataset: ds, getAttribute: function () { return names; } };
}
var els = [el("gerar-senha"), el("modal")];
global.window = {};
global.document = { addEventListener: function () {},
  querySelectorAll: function () { return els; } };
`
	script := stub + Files()["js/00-nucleo.js"] + `
window.EG.comportamento("gerar-senha", function () { ok.push("gerar-senha"); });
window.EG.comportamento("modal", function () { ok.push("modal"); });
window.EG.ligar(document); window.EG.ligar(document);
console.log(ok.join(","));
`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "gerar-senha,modal" {
		t.Fatalf("núcleo: %v\n%s", err, out)
	}
}
