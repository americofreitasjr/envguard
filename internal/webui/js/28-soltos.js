// Soltos: na aba Arquivos, diz quantos arquivos soltos estão marcados e
// só libera Anexar a um projeto com algum (doc 06 §59). As caixas ficam fora
// do formulário e são dele pelo atributo form. Sem script, o botão abre a
// janela com os que chegarem marcados.
EG.comportamento("soltos", function (form) {
  "use strict";
  var saida = document.querySelector("[data-soltos]");
  var botao = document.querySelector("button[form=" + form.id + "]");
  if (!saida || !botao) { return; }
  var dica = saida.textContent;
  function contar() {
    var n = document.querySelectorAll("input[name=ligar][form=" + form.id + "]:checked").length;
    saida.textContent = n === 0 ? dica : n === 1 ? "1 marcado" : n + " marcados";
    botao.disabled = n === 0;
    botao.classList.toggle("primary", n > 0);
  }
  document.addEventListener("change", contar);
  contar();
});
