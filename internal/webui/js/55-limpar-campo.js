// Limpar campo (doc 06 §33.6): o campo da chave de recuperação colada em
// "Perdi meu computador" é limpo logo depois de o formulário ser enviado,
// e de novo quando a página volta pelo histórico do navegador, para que a
// chave não fique na página seguinte. Sem script, o servidor nunca devolve
// o que foi colado.
EG.comportamento("limpar-campo", function (campo) {
  "use strict";
  function limpar() { campo.value = ""; }
  if (campo.form) {
    campo.form.addEventListener("submit", function () { setTimeout(limpar, 0); });
  }
  window.addEventListener("pageshow", function (ev) { if (ev.persisted) { limpar(); } });
  window.addEventListener("pagehide", limpar);
});
