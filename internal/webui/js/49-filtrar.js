// Buscar servidor (doc 06 §69.2): esconde as linhas do formulário cujo nome
// não bate. Uma linha marcada fica sempre à vista. Sem script, o campo não
// aparece e a lista vem inteira.
EG.comportamento("filtrar", function (campo) {
  "use strict";
  campo.hidden = false;
  var linhas = Array.prototype.slice.call(campo.form.querySelectorAll("[data-nome]"));
  campo.addEventListener("input", function () {
    var q = campo.value.trim().toLowerCase();
    linhas.forEach(function (l) {
      l.hidden = !l.querySelector("input:checked") && l.getAttribute("data-nome").toLowerCase().indexOf(q) < 0;
    });
  });
  // Enter na busca não continua.
  campo.addEventListener("keydown", function (ev) { if (ev.key === "Enter") { ev.preventDefault(); } });
});
