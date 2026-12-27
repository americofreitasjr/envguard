package webui

import (
	"os/exec"
	"strings"
	"testing"
)

// T305 (doc 06 §51): the notice enters the open page without reloading it:
// the behavior fills the version as text and shows the banner and the mark.
func TestT305VersaoNovaBehavior(t *testing.T) {
	src := Files()["js/52-versao-nova.js"]
	if src == "" || strings.Contains(src, "location") || !strings.Contains(src, "textContent") {
		t.Fatal("o aviso não pode recarregar a página nem escrever HTML")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem node")
	}
	script := `
var fn, timers = [], pedidos = [], respostas = [{versao:"",aviso:false},{versao:"0.5.0",aviso:true},{versao:"0.5.0",aviso:false}];
global.window = {}; global.EG = { comportamento: function (n, f) { fn = f; } };
global.setTimeout = function (f, ms) { timers.push(ms); global.proximo = f; };
global.fetch = function (u) { pedidos.push(u); var r = respostas.shift(); return Promise.resolve({ ok: !!r, json: function () { return Promise.resolve(r); } }); };
var numero = { textContent: "" }, campo = { value: "" }, aviso = { hidden: true, querySelector: function (q) { return q.indexOf("name=versao") >= 0 ? campo : numero; } };
global.document = { querySelector: function () { return aviso; } };
var marca = { hidden: true, getAttribute: function () { return "/x/atualizacao/aviso"; } };
` + src + `
fn(marca);
function passo() { var f = proximo; f(); return new Promise(function (r) { setImmediate(r); }); }
var saida = [];
function anota() { saida.push([marca.hidden, aviso.hidden, numero.textContent, campo.value].join("/")); }
passo().then(function () { anota(); return passo(); }).then(function () { anota(); return passo(); }).then(function () { anota(); return passo(); }).then(function () {
  anota(); console.log(saida.join(" ") + " " + pedidos[0]); });
`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	want := "true/true// false/false/0.5.0/0.5.0 false/true/0.5.0/0.5.0 false/true/0.5.0/0.5.0 /x/atualizacao/aviso"
	if err != nil || strings.TrimSpace(string(out)) != want {
		t.Fatalf("%v\n%s\nesperado:\n%s", err, out, want)
	}
}
