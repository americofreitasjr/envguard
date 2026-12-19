// Baixar: na exportação, a resposta do download é o próprio arquivo e a
// página não muda (achado 59 da bateria de QA). Ao enviar pelo botão Baixar,
// com os campos conferidos, os botões marcados com data-eg-baixar-fim
// (Baixar e Cancelar) ficam desativados e a mensagem de data-eg-feito
// aparece no elemento data-eg-aviso. Os outros botões (Voltar à home)
// continuam. Sem script, nada muda: clicar de novo leva à página "foi
// baixado às …".
EG.comportamento("baixar", function (form) {
  "use strict";
  // O mesmo que o servidor confere, para não avisar o download antes de um erro.
  function pronto() {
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
    // Cancelar e Voltar à home mandam para outro endereço (formaction).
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
    }, 0);
  });
});
