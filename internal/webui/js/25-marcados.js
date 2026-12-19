// Marcados: no Excluir vários, escreve quantos arquivos estão marcados
// ("Marcados: 3 arquivos.") e põe no campo de confirmação a dica com o
// número certo ("excluir 3"). Ligado no formulário, que tem um elemento
// .marcados e o campo confirmar. Sem script, um contador do CSS mostra o
// número e o servidor confere o que foi digitado (B8 do manual).
EG.comportamento("marcados", function (form) {
  "use strict";
  var saida = form.querySelector(".marcados");
  var campo = form.querySelector("input[name=confirmar]");
  form.classList.add("contado"); // o texto passa a ser este, não o do CSS
  function contar() {
    var n = form.querySelectorAll("input[name=f]:checked").length;
    if (saida) {
      saida.textContent = n === 0 ? "Nenhum arquivo marcado." :
        n === 1 ? "Marcado: 1 arquivo." : "Marcados: " + n + " arquivos.";
    }
    if (campo) {
      if (n > 1) { campo.placeholder = "excluir " + n; } else { campo.removeAttribute("placeholder"); }
    }
  }
  form.addEventListener("change", contar);
  contar();
});
