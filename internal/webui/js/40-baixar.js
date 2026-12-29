// Baixar: na exportação, a resposta do download é o próprio arquivo e a
// página não muda (achado 59 da bateria de QA). Ao enviar pelo botão Baixar,
// com os campos conferidos, os botões marcados com data-eg-baixar-fim
// (Baixar e Cancelar) ficam desativados e a mensagem de data-eg-feito
// aparece no elemento data-eg-aviso. "Voltar à home" é um link e continua.
// Na janela da home (data-volta, endereço fixado pelo processo), a página
// vai sozinha para a home 3 s depois do envio, tempo para o navegador
// receber o arquivo (doc 06 §29.9). Sem script, nada muda: o link leva à
// home.
EG.comportamento("baixar", function (form) {
  "use strict";
  // O mesmo que o servidor confere, para não avisar o download antes de um erro.
  function pronto() {
    if (form.hasAttribute("data-eg-arquivo")) { return true; } // sem formato a escolher
    var fmt = form.querySelector("input[name=formato]:checked");
    if (!fmt) { return false; }
    if (fmt.value === "texto_puro") {
      var ok = form.querySelector("input[name=entendo]");
      return !!(ok && ok.checked);
    }
    var a = form.querySelector("input[name=senha]"), b = form.querySelector("input[name=senha2]");
    return !!(a && b && a.value !== "" && a.value === b.value);
  }
  form.addEventListener("submit", function (ev) {
    var b = ev.submitter;
    // Cancelar manda para outro endereço (formaction).
    if (b && b.hasAttribute("formaction")) { return; }
    if (ev.defaultPrevented || !pronto()) { return; }
    // Depois do envio: um botão desativado durante o evento não seria enviado.
    setTimeout(function () {
      form.querySelectorAll("[data-eg-baixar-fim]").forEach(function (el) {
        el.disabled = true;
        el.setAttribute("aria-disabled", "true");
      });
      var aviso = form.querySelector("[data-eg-aviso]");
      if (aviso) {
        aviso.textContent = form.getAttribute("data-eg-feito") || "";
        aviso.setAttribute("role", "status");
      }
      var volta = form.getAttribute("data-volta");
      if (volta) { setTimeout(function () { location.replace(volta); }, 3000); }
    }, 0);
  });
});
