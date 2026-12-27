// Versão nova: a marca no menu e o aviso no topo das telas do EnvGuard (doc
// 06 §51). A busca corre em segundo plano; a página já aberta pergunta ao
// próprio EnvGuard (data-url) e mostra o aviso quando a resposta chega, sem
// recarregar, para não perder o que a pessoa digitou. Pergunta a cada 2
// segundos no primeiro minuto e, depois, a cada 5 minutos. A versão entra
// como texto. Sem script, o aviso aparece na próxima página aberta. Só as
// telas do EnvGuard têm connect-src 'self' para isso.
EG.comportamento("versao-nova", function (marca) {
  "use strict";
  var LOGO = 2000, DEPOIS = 5 * 60 * 1000, vezes = 0;
  function mostrar(d) {
    marca.hidden = !d.versao;
    var aviso = document.querySelector("[data-versao-aviso]");
    if (!aviso) { return; }
    if (d.versao) {
      aviso.querySelector("[data-versao]").textContent = d.versao;
      aviso.querySelector("input[name=versao]").value = d.versao;
    }
    aviso.hidden = !d.aviso;
  }
  function agendar() {
    vezes++;
    setTimeout(perguntar, vezes <= 30 ? LOGO : DEPOIS);
  }
  function perguntar() {
    fetch(marca.getAttribute("data-url"), { credentials: "same-origin" })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (d) { if (d) { mostrar(d); } })
      .then(agendar, agendar);
  }
  agendar();
});
