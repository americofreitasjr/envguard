// Buscar: em Projetos, filtra a lista enquanto a pessoa digita (doc 06
// §31.1 e §53). Esconde os projetos que não batem e, nos outros, os
// ambientes que não batem, e guarda ?q= no endereço. Compara só nomes que a
// página já mostra (projeto, pasta, arquivo, ambiente e variáveis), nunca
// valores. Sem script, a busca continua com Enter, no servidor.
// O Abrir leva a busca digitada, para "← Projetos" voltar com ela.
EG.comportamento("buscar", function (campo) {
  "use strict";
  var linhas = Array.prototype.slice.call(document.querySelectorAll(".li[data-busca]"));
  var vazio = document.querySelector("[data-eg-vazio]");
  function bate(el, q) {
    return (el.getAttribute("data-busca") || "").toLowerCase().indexOf(q) >= 0;
  }
  function filtrar() {
    var q = campo.value.trim().toLowerCase(), mostrados = 0;
    linhas.forEach(function (li) {
      var doProjeto = q === "" || bate(li, q), algum = false;
      li.querySelectorAll(".tag[data-busca]").forEach(function (tag) {
        var ok = doProjeto || bate(tag, q);
        tag.hidden = !ok;
        algum = algum || ok;
      });
      li.hidden = !(doProjeto || algum);
      if (!li.hidden) { mostrados++; }
      var abrir = li.querySelector("a[data-abrir]");
      if (abrir) {
        var a = new URL(abrir.href);
        if (q === "") { a.searchParams.delete("q"); } else { a.searchParams.set("q", campo.value.trim()); }
        abrir.setAttribute("href", a.pathname + a.search);
      }
    });
    if (vazio) { vazio.hidden = mostrados > 0; }
    var u = new URL(location.href);
    if (q === "") { u.searchParams.delete("q"); } else { u.searchParams.set("q", campo.value.trim()); }
    history.replaceState(null, "", u.pathname + u.search + u.hash);
  }
  campo.addEventListener("input", filtrar);
});
