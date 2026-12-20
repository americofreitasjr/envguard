// Mais tempo: no editor, o botão "Mais 10 minutos" do aviso de prazo pede
// mais tempo à própria porta do editor (doc 06 §29.8), sem recarregar a
// página e sem perder o que foi digitado. Só POST para data-acao (…/prazo),
// com o CSRF e o cabeçalho X-EnvGuard: fetch; o corpo nunca leva valores.
// A resposta ({segundos, restantes} ou {mensagem}) vai para o editor num
// evento "eg-prazo" no botão; o editor reagenda o aviso e o fim. Só a página
// do editor tem connect-src 'self' para isso.
EG.comportamento("mais-tempo", function (botao) {
  "use strict";
  function avisar(detalhe) {
    botao.dispatchEvent(new CustomEvent("eg-prazo", { bubbles: true, detail: detalhe }));
  }
  botao.addEventListener("click", function () {
    botao.disabled = true;
    var corpo = new URLSearchParams();
    corpo.set("csrf", botao.getAttribute("data-csrf") || "");
    fetch(botao.getAttribute("data-acao"), { method: "POST", body: corpo, headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin" })
      .then(function (r) {
        return r.json().then(function (d) { return { ok: r.ok, d: d }; }, function () { return { ok: false, d: {} }; });
      })
      .then(function (res) {
        botao.disabled = false;
        if (res.ok && res.d.segundos > 0) {
          avisar({ segundos: res.d.segundos, restantes: res.d.restantes || 0 });
          return;
        }
        avisar({ mensagem: res.d.mensagem || "Não foi possível estender o prazo." });
      }, function () {
        botao.disabled = false;
        avisar({ mensagem: "Não foi possível estender o prazo." });
      });
  });
});
