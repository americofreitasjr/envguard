// Acompanhar: o aviso da operação que ainda espera a aprovação numa janela
// própria (Criar outra chave de recuperação, Mudar o intervalo, Desinstalar).
// Quando a pessoa volta à janela da home depois de aprovar, a página
// recarrega para mostrar o resultado; enquanto a operação estiver aberta e a
// janela da home em foco, ela recarrega de novo a cada poucos segundos. Não
// recarrega com um modal aberto, com um campo em foco ou depois que a pessoa
// abriu ou fechou uma seção. Um campo só de leitura em foco (a chave deste
// computador, que a pessoa seleciona para conferir) não segura a página.
// Sem script, nada muda: recarregar mostra o resultado.
EG.comportamento("acompanhar", function () {
  "use strict";
  var ESPERA = 5000, mexeu = false, timer = null;
  function livre() {
    var ativo = document.activeElement;
    return !mexeu && !document.querySelector(".modal:target, .modal.open") &&
      !(ativo && /^(INPUT|SELECT|TEXTAREA)$/.test(ativo.tagName) && !ativo.readOnly);
  }
  function agendar(ms) {
    clearTimeout(timer);
    timer = setTimeout(function () {
      if (livre() && document.hasFocus()) { location.reload(); }
    }, ms);
  }
  document.addEventListener("toggle", function () { mexeu = true; }, true);
  window.addEventListener("focus", function () { agendar(800); });
  if (document.hasFocus()) { agendar(ESPERA); }
});
