// Gerar senha (doc 06 §33.3): na exportação, "Gerar senha" preenche os dois
// campos com uma senha de 100 bits do crypto.getRandomValues do navegador,
// em grupos (k7m2q-9xw4f-…), e a mostra uma vez. Sem script, o botão envia o
// formulário e o servidor gera a senha (crypto/rand). "Copiar" só aparece
// com script: põe a senha na área de transferência e, depois de 30 s, a
// troca por um texto vazio quando o navegador deixa.
EG.comportamento("gerar-senha", function (form) {
  "use strict";
  var gerar = form.querySelector("[data-eg-gerar]");
  var caixa = form.querySelector("[data-eg-senha-gerada]");
  var texto = form.querySelector("[data-eg-senha-texto]");
  var copiar = form.querySelector("[data-eg-copiar]");
  var letras = "0123456789abcdefghjkmnpqrstvwxyz";
  var limpar = null;
  function nova() {
    var b = new Uint8Array(20), s = "";
    window.crypto.getRandomValues(b);
    for (var i = 0; i < b.length; i++) {
      if (i > 0 && i % 5 === 0) { s += "-"; }
      s += letras.charAt(b[i] & 31);
    }
    b.fill(0);
    return s;
  }
  if (gerar && window.crypto && window.crypto.getRandomValues) {
    gerar.addEventListener("click", function (ev) {
      ev.preventDefault();
      var s = nova();
      form.querySelectorAll("input[name=senha], input[name=senha2]").forEach(function (el) { el.value = s; });
      var cifrado = form.querySelector("input[name=formato][value=cifrado]");
      if (cifrado) { cifrado.checked = true; }
      if (caixa && texto) {
        texto.textContent = s;
        caixa.hidden = false;
      }
    });
  }
  if (copiar && texto && navigator.clipboard && navigator.clipboard.writeText) {
    copiar.hidden = false;
    copiar.addEventListener("click", function (ev) {
      ev.preventDefault();
      navigator.clipboard.writeText(texto.textContent).then(function () {
        copiar.textContent = "Copiada";
        if (limpar) { clearTimeout(limpar); }
        limpar = setTimeout(function () {
          navigator.clipboard.writeText("").catch(function () {});
          copiar.textContent = "Copiar";
        }, 30000);
      }).catch(function () {
        copiar.textContent = "Não foi possível copiar";
      });
    });
  }
});
