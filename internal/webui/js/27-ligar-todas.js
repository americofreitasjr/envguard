// Ligar todas: em Projetos, o botão diz quantos projetos estão marcados
// ("Ligar 3 projetos") enquanto a pessoa marca e desmarca (doc 06 §35.3).
// Sem script, o botão mostra quantos vieram marcados e o servidor liga os
// que chegarem marcados.
EG.comportamento("ligar-todas", function (form) {
  "use strict";
  var botao = form.querySelector("button[type=submit]");
  if (!botao) { return; }
  function contar() {
    var n = form.querySelectorAll("input[name=ligar]:checked").length;
    botao.textContent = n === 1 ? "Ligar 1 projeto" : "Ligar " + n + " projetos";
    botao.disabled = n === 0;
  }
  form.addEventListener("change", contar);
  contar();
});
