// Portas de um servidor SSH (doc 06 §63.2): "+ Outra porta" repete a linha e
// "✕" tira a dela. Ligado no grupo das linhas (data-eg="mais-porta"). Sem
// script, há uma linha, e limpar os campos tira a porta.
EG.comportamento("mais-porta", function (grupo) {
  "use strict";
  var mais = grupo.querySelector("[data-mais]"), max = 10;
  function linhas() { return grupo.querySelectorAll(".porta"); }
  function limpar(linha) {
    linha.querySelectorAll("input").forEach(function (c) { c.value = ""; });
  }
  function ligar(linha) {
    var x = linha.querySelector("[data-tirar]");
    x.hidden = false;
    x.addEventListener("click", function () {
      if (linhas().length === 1) { limpar(linha); } else { linha.remove(); }
      mais.hidden = linhas().length >= max;
      (linhas()[linhas().length - 1].querySelector("input")).focus();
    });
  }
  linhas().forEach(ligar);
  mais.hidden = linhas().length >= max;
  mais.addEventListener("click", function () {
    var todas = linhas(), nova = todas[0].cloneNode(true);
    limpar(nova);
    grupo.insertBefore(nova, mais);
    ligar(nova);
    mais.hidden = todas.length + 1 >= max;
    nova.querySelector("input").focus();
  });
});
