// Atual: a página da home que volta pelo botão Voltar do navegador vem da
// memória dele (cache de voltar), com o estado de antes: sem o aviso de uma
// operação aberta depois, ou com um aviso que já não vale (achados 62 e
// novo 24). Quando isso acontece, a página é carregada de novo. Sem script,
// o Cache-Control: no-store das páginas já pede ao navegador que não as
// guarde.
EG.comportamento("atual", function () {
  "use strict";
  window.addEventListener("pageshow", function (e) {
    if (e.persisted) { location.reload(); }
  });
});
