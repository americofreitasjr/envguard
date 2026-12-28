// Editar em… (doc 06 §54): no editor, o ícone de uma variável herdada pede à
// própria porta do editor para abrir o projeto de onde ela vem, em outra
// janela e com aprovação própria, sem perder o que foi digitado aqui. Só POST
// para data-acao (…/origem), com o CSRF, o cabeçalho X-EnvGuard: fetch e o
// número da linha; o corpo nunca leva nomes nem valores. A resposta
// ({mensagem} ou {erro}) aparece em #aviso.
EG.comportamento("editar-origem", function (botao) {
  "use strict";
  function avisar(texto, erro) {
    var aviso = document.getElementById("aviso");
    if (!aviso) { return; }
    aviso.className = erro ? "err-msg" : "ok-msg";
    aviso.textContent = texto;
    aviso.hidden = false;
    aviso.scrollIntoView({ block: "nearest" });
  }
  botao.addEventListener("click", function () {
    botao.disabled = true;
    var corpo = new URLSearchParams();
    corpo.set("csrf", botao.getAttribute("data-csrf") || "");
    corpo.set("n", botao.getAttribute("data-n") || "");
    fetch(botao.getAttribute("data-acao"), { method: "POST", body: corpo, headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin" })
      .then(function (r) {
        return r.json().then(function (d) { return d; }, function () { return {}; });
      })
      .then(function (d) {
        botao.disabled = false;
        if (d.mensagem) { avisar(d.mensagem, false); return; }
        avisar(d.erro || "Não foi possível abrir o pedido. Tente de novo.", true);
      }, function () {
        botao.disabled = false;
        avisar("Não foi possível abrir o pedido. Tente de novo.", true);
      });
  });
});
