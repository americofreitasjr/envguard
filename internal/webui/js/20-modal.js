// Modal: com script, um modal aberto (por :target ou com a classe open) fecha
// com Esc e com clique fora, o primeiro campo ganha foco ao abrir, o foco
// volta ao elemento que abriu ao fechar e Tab não sai do modal (doc 06
// §27.5). Ligado num elemento que contém os modais (o <body>). Sem script,
// nada muda: os modais abrem por :target e fecham pelo ✕.
EG.comportamento("modal", function (raiz) {
  "use strict";
  var FOCAVEIS = "a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex='-1'])";
  var atual = null, abridor = null;

  function aberto() { return raiz.querySelector(".modal:target, .modal.open"); }
  function focaveis(m) {
    return Array.prototype.filter.call(m.querySelectorAll(FOCAVEIS), function (el) {
      // checkVisibility: o conteúdo de um <details> fechado tem caixa, mas
      // não recebe foco.
      return el.offsetParent !== null && !el.closest("[hidden]") &&
        (!el.checkVisibility || el.checkVisibility());
    });
  }
  function caixa(m) {
    var box = m.querySelector(".box") || m;
    if (!box.hasAttribute("tabindex")) { box.setAttribute("tabindex", "-1"); }
    return box;
  }
  function focarPrimeiro(m) {
    var lista = focaveis(m);
    var alvo = m.querySelector("[autofocus]") || lista.filter(function (el) {
      return /^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName);
    })[0] || caixa(m);
    alvo.focus();
    if (document.activeElement !== alvo) { caixa(m).focus(); }
  }
  function devolverFoco() {
    var volta = abridor;
    abridor = null;
    if (volta && document.contains(volta)) { volta.focus(); }
  }
  // Acompanha o modal aberto: ao abrir, foco no primeiro campo; ao fechar
  // (pelo ✕, por Esc ou por outro link), o foco volta a quem abriu.
  function sincronizar() {
    var m = aberto();
    if (m === atual) { return; }
    var fechou = atual && !m;
    atual = m;
    if (m) { focarPrimeiro(m); } else if (fechou) { devolverFoco(); }
  }
  function fechar() {
    var m = atual;
    if (!m) { return; }
    if (m.classList.contains("open") && !m.matches(":target")) {
      // Aberto pelo servidor: o ✕ leva à página sem o modal.
      var x = m.querySelector(".x[href]");
      if (x && x.getAttribute("href") !== "#") { x.click(); return; }
      m.classList.remove("open");
    } else {
      // Aberto por :target: tira o hash sem recarregar e sem rolar a página.
      // Na home, quem rola é o conteúdo, não a página.
      var sx = window.scrollX, sy = window.scrollY;
      var mn = document.querySelector(".app > main"), mt = mn ? mn.scrollTop : 0;
      location.hash = "";
      history.replaceState(null, "", location.pathname + location.search);
      window.scrollTo(sx, sy);
      if (mn) { mn.scrollTop = mt; }
      m.classList.remove("open");
    }
    sincronizar();
  }

  raiz.addEventListener("click", function (ev) {
    var a = ev.target.closest ? ev.target.closest("a[href]") : null;
    if (a) {
      var href = a.getAttribute("href");
      if (href.charAt(0) === "#" && href.length > 1) {
        var destino = document.getElementById(href.slice(1));
        if (destino && destino.classList.contains("modal") && !(atual && atual.contains(a))) { abridor = a; }
      } else if (href === "#" && atual && atual.contains(a)) {
        ev.preventDefault(); // ✕ ou Cancelar: fecha sem rolar para o topo
        fechar();
        return;
      }
    }
    if (atual && ev.target === atual) { fechar(); } // clique fora da caixa
  });
  document.addEventListener("keydown", function (ev) {
    if (!atual) { return; }
    if (ev.key === "Escape") {
      ev.preventDefault();
      fechar();
      return;
    }
    if (ev.key !== "Tab") { return; }
    var lista = focaveis(atual);
    if (!lista.length) { ev.preventDefault(); caixa(atual).focus(); return; }
    var primeiro = lista[0], ultimo = lista[lista.length - 1], ativo = document.activeElement;
    if (!atual.contains(ativo)) {
      ev.preventDefault();
      (ev.shiftKey ? ultimo : primeiro).focus();
    } else if (ev.shiftKey && (ativo === primeiro || ativo === caixa(atual))) {
      ev.preventDefault();
      ultimo.focus();
    } else if (!ev.shiftKey && ativo === ultimo) {
      ev.preventDefault();
      primeiro.focus();
    }
  });
  // Modal aberto pelo servidor, com a página recarregada (?renomear=…#renomear):
  // o navegador ignora o foco automático quando o endereço tem #… e, ao ir até o
  // alvo do #, tira o foco que o script pôs. Depois do carregamento, o
  // primeiro campo recebe o foco de novo, se ainda estiver fora do modal.
  function garantirFoco() {
    if (atual && !atual.contains(document.activeElement)) { focarPrimeiro(atual); }
  }
  function depoisDeCarregar() { setTimeout(garantirFoco, 0); }
  window.addEventListener("hashchange", sincronizar);
  window.addEventListener("pageshow", function () { sincronizar(); depoisDeCarregar(); });
  if (document.readyState === "complete") { depoisDeCarregar(); } else { window.addEventListener("load", depoisDeCarregar); }
  sincronizar();
});
