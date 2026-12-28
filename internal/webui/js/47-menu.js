// Menu: "Mais ações" (doc 06 §53) é um <details>, que abre e fecha sem
// script. Com script, fecha com Esc (e o foco volta ao botão), com clique
// fora, ao escolher uma ação e quando outro menu abre.
EG.comportamento("menu", function (menu) {
  "use strict";
  var botao = menu.querySelector("summary");
  function fechar(foco) {
    if (!menu.open) { return; }
    menu.open = false;
    if (foco && botao) { botao.focus(); }
  }
  menu.addEventListener("toggle", function () {
    if (!menu.open) { return; }
    // No fim da página, a lista do menu entra na vista.
    var lista = menu.querySelector(".menu");
    if (lista && lista.scrollIntoView) { lista.scrollIntoView({ block: "nearest" }); }
    document.querySelectorAll("details.mais[open]").forEach(function (outro) {
      if (outro !== menu) { outro.open = false; }
    });
  });
  menu.addEventListener("keydown", function (ev) {
    if (ev.key === "Escape" && menu.open) {
      ev.preventDefault();
      ev.stopPropagation();
      fechar(true);
    }
  });
  menu.addEventListener("click", function (ev) {
    var item = ev.target.closest ? ev.target.closest(".menu a, .menu button") : null;
    // Copiar diz "Copiado" no próprio item: o menu fica aberto.
    if (item && !item.hasAttribute("data-copia")) { fechar(item.getAttribute("href") !== null && item.getAttribute("href").charAt(0) === "#"); }
  });
  document.addEventListener("click", function (ev) {
    if (!menu.contains(ev.target)) { fechar(false); }
  });
});
