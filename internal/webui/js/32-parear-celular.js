// Parear celular (doc 06 §39.5 e §40.3): a página do QR pergunta ao EnvGuard
// se o celular já pareou e diz o resultado; enquanto espera, troca o QR
// quando o EnvGuard faz um novo (ele não vence com a tela aberta). Na janela
// do EnvGuard, volta à Configuração.
EG.comportamento("parear-celular", function (card) {
  "use strict";
  var estado = card.getAttribute("data-estado"), relay = card.getAttribute("data-retransmissor") || "";
  var espera = document.getElementById("espera"), geracao = 0;
  function fim(titulo, texto, volta) {
    while (card.firstChild) { card.removeChild(card.firstChild); }
    var h = document.createElement("h1"); h.textContent = titulo; card.appendChild(h);
    var p = document.createElement("p"); p.className = "sub"; p.textContent = texto; card.appendChild(p);
    if (volta) { var a = document.createElement("a"); a.href = volta; a.textContent = "Voltar à Configuração"; card.appendChild(a); }
  }
  // O QR vem como tamanho e caminho do SVG: só números e as letras M h v z.
  function novoQR(s) {
    if (!s.geracao || s.geracao === geracao) { return; }
    var primeiro = geracao === 0;
    geracao = s.geracao;
    if (primeiro) { return; }
    var svg = document.getElementById("qr"), cod = document.getElementById("codigo");
    if (svg && s.qr && /^[0-9Mhvz -]*$/.test(s.qr.d) && s.qr.n > 0) {
      var n = String(s.qr.n);
      svg.setAttribute("viewBox", "0 0 " + n + " " + n);
      svg.firstElementChild.setAttribute("width", n); svg.firstElementChild.setAttribute("height", n);
      svg.lastElementChild.setAttribute("d", s.qr.d);
    }
    if (cod && s.codigo) { cod.textContent = (relay + " " + s.codigo).trim(); }
  }
  function vez() {
    fetch(estado, { headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin", cache: "no-store" })
      .then(function (r) { return r.json(); })
      .then(function (s) {
        if (s.esperando) { novoQR(s); if (espera && s.aviso) { espera.lastElementChild.textContent = s.aviso; } setTimeout(vez, 1500); return; }
        if (card.hasAttribute("data-seguir")) { location.replace(s.volta || location.href); return; }
        // Na janela do EnvGuard, segue para lá: o resultado, ou a aprovação
        // que um celular novo ainda pede (doc 06 §45).
        if (s.volta) { location.replace(s.volta); return; }
        if (s.confirmar) { fim("Falta confirmar que é você", card.hasAttribute("data-perdi") ? "Cole a chave de recuperação na janela que abriu." : "Aprove " + s.pareado + " na janela que abriu."); return; }
        if (s.pareado) { fim("Celular pareado", s.pareado + " já pode aprovar os pedidos deste computador.", s.volta); return; }
        fim("Celular não pareado", s.erro || "Tente de novo na Configuração.", s.volta);
      }, function () { if (espera) { espera.lastElementChild.textContent = "O EnvGuard não responde mais. Veja na Configuração se o celular pareou."; } });
  }
  // Cancelar: por fetch, para seguir na mesma janela até o EnvGuard.
  var cancelar = document.getElementById("cancelar"), volta = card.getAttribute("data-volta") || "";
  if (cancelar && volta) {
    cancelar.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var ir = function () { location.replace(volta); };
      fetch(cancelar.action, { method: "POST", body: new URLSearchParams(new FormData(cancelar)), headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin" }).then(ir, ir);
    });
  }
  setTimeout(vez, 1500);
});
