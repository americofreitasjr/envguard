// Gravando…: ao enviar um formulário, o botão clicado mostra o indicador e o
// formulário não aceita outro envio até a resposta (doc 06 §25.4). Ligado
// num formulário ou num elemento que os contém (por exemplo, o <body>): vale
// para todo formulário method="post" e para os outros marcados com
// data-eg="gravando". O texto vem de data-eg-texto no botão (padrão:
// "Gravando…" em POST, "Carregando…" nos outros). Sem script, nada muda.
EG.comportamento("gravando", function (raiz) {
  "use strict";
  // Resposta que não troca de página não prende o botão. Maior que a espera
  // da home pela página de aprovação (30 s, doc 06 §27.3), para que o
  // formulário não seja enviado de novo enquanto ela ainda pode chegar.
  var LIMITE = 35000;
  // O atributo, e não form.method: um campo chamado "method" (o do setup)
  // esconde a propriedade.
  function post(form) {
    return (form.getAttribute("method") || "").toLowerCase() === "post";
  }
  function vale(form) {
    return post(form) ||
      (form.getAttribute("data-eg") || "").split(/\s+/).indexOf("gravando") >= 0;
  }
  // Os botões do formulário, inclusive os de fora ligados por form="…"
  // (os nomes em "▸ nomes", doc 06 §27.4).
  function soltar(form) {
    form.classList.remove("eg-sending");
    document.querySelectorAll(".eg-busy").forEach(function (b) {
      if (b.form !== form) { return; }
      b.classList.remove("eg-busy");
      b.removeAttribute("aria-busy");
      if (b.dataset.egOriginal !== undefined) { b.textContent = b.dataset.egOriginal; }
    });
  }
  raiz.addEventListener("submit", function (ev) {
    var form = ev.target;
    if (ev.egVisto || !(form instanceof HTMLFormElement) || !vale(form)) { return; }
    ev.egVisto = true; // ligado no formulário e num pai: trata o envio uma vez
    if (form.classList.contains("eg-sending")) { ev.preventDefault(); return; }
    if (ev.defaultPrevented) { return; }
    form.classList.add("eg-sending");
    setTimeout(function () { soltar(form); }, LIMITE);
    var b = ev.submitter;
    if (!b || b.form !== form) { b = form.querySelector("button[type=submit],button:not([type])"); }
    if (!b) { return; }
    b.dataset.egOriginal = b.textContent;
    b.textContent = b.getAttribute("data-eg-texto") || (post(form) ? "Gravando…" : "Carregando…");
    b.classList.add("eg-busy");
    b.setAttribute("aria-busy", "true");
  });
  // Voltar pelo navegador mostra a página como estava, não ocupada.
  window.addEventListener("pageshow", function () {
    document.querySelectorAll("form.eg-sending, .eg-busy").forEach(function (el) {
      var form = el instanceof HTMLFormElement ? el : el.form;
      if (form) { soltar(form); }
    });
  });
});
