// Copiar (doc 06 §41.6): um botão com data-copia põe o texto na área de
// transferência e diz "Copiado". Só dados públicos: a chave pública e o
// comando; a exceção é a chave aberta no roteiro de troca (doc 06 §57), que já
// está à vista na página aprovada. Sem script, o botão fica escondido e o texto aparece na página.
// data-falha é o que o botão diz quando o navegador recusa a cópia.
EG.comportamento("copiar", function (botao) {
  "use strict";
  if (!navigator.clipboard) { return; }
  botao.hidden = false;
  var antes = botao.textContent;
  botao.addEventListener("click", function () {
    navigator.clipboard.writeText(botao.getAttribute("data-copia")).then(function () {
      botao.textContent = "Copiado";
      setTimeout(function () { botao.textContent = antes; }, 1800);
    }, function () { botao.textContent = botao.getAttribute("data-falha") || "Copie pelo texto abaixo"; });
  });
});
