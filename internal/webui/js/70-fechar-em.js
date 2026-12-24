// Fim da desinstalação: conta os segundos até a janela fechar (doc 06 §48.1).
// Quem fecha é o EnvGuard, que sai do ar; aqui só aparece a contagem e, na
// janela do navegador em modo aplicativo, o pedido de fechar.
EG.comportamento("fechar-em", function (el) {
  var falta = Number(el.getAttribute("data-segundos")) || 10;
  var t = setInterval(function () {
    falta -= 1;
    if (falta > 0) { el.textContent = String(falta); return; }
    el.textContent = "0";
    clearInterval(t);
    window.close();
  }, 1000);
});
