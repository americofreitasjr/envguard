// Núcleo: registra os comportamentos e liga cada um aos elementos com
// data-eg="nome" (doc 06 §25.3). Cada comportamento roda uma vez por elemento.
(function () {
  "use strict";
  var comportamentos = {};
  function ligar(raiz) {
    (raiz || document).querySelectorAll("[data-eg]").forEach(function (el) {
      el.getAttribute("data-eg").split(/\s+/).forEach(function (nome) {
        // Sem hífen: "gerar-senha" numa chave do dataset lança SyntaxError e
        // parava os outros scripts da página (telas do manual da rc.11).
        var fn = comportamentos[nome], marca = "egLigado" + nome.replace(/-/g, "_");
        if (!fn || el.dataset[marca]) { return; }
        el.dataset[marca] = "1";
        fn(el);
      });
    });
  }
  window.EG = {
    comportamento: function (nome, fn) { comportamentos[nome] = fn; },
    ligar: ligar
  };
  document.addEventListener("DOMContentLoaded", function () { ligar(document); });
})();
