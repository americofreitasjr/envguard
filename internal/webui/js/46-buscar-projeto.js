// Buscar projeto (doc 06 §54): em "Herdar variáveis de…", esconde as linhas
// cujo nome não bate. Um projeto marcado fica sempre à vista. Sem script, o
// campo não aparece e a lista vem inteira.
EG.comportamento("buscar-projeto", function (campo) {
  "use strict";
  campo.hidden = false;
  var linhas = Array.prototype.slice.call(campo.form.querySelectorAll(".hl[data-nome]"));
  campo.addEventListener("input", function () {
    var q = campo.value.trim().toLowerCase();
    linhas.forEach(function (l) {
      var marcado = l.querySelector("input[name=origem]").checked;
      l.hidden = !marcado && l.getAttribute("data-nome").toLowerCase().indexOf(q) < 0;
    });
  });
  // Enter na busca não salva.
  campo.addEventListener("keydown", function (ev) { if (ev.key === "Enter") { ev.preventDefault(); } });
});
