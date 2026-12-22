// Parear celular (doc 06 §39.5): a página do QR pergunta ao EnvGuard se o
// celular já pareou e diz o resultado; na janela do EnvGuard, volta à
// Configuração.
EG.comportamento("parear-celular", function (card) {
  "use strict";
  var estado = card.getAttribute("data-estado"), espera = document.getElementById("espera");
  function fim(titulo, texto, volta) {
    while (card.firstChild) { card.removeChild(card.firstChild); }
    var h = document.createElement("h1"); h.textContent = titulo; card.appendChild(h);
    var p = document.createElement("p"); p.className = "sub"; p.textContent = texto; card.appendChild(p);
    if (volta) { var a = document.createElement("a"); a.href = volta; a.textContent = "Voltar à Configuração"; card.appendChild(a); }
  }
  function vez() {
    fetch(estado, { headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin", cache: "no-store" })
      .then(function (r) { return r.json(); })
      .then(function (s) {
        if (s.esperando) { setTimeout(vez, 1500); return; }
        if (s.pareado) { fim("Celular pareado", s.pareado + " já pode aprovar os pedidos deste computador.", s.volta); return; }
        fim("Celular não pareado", s.erro || "Tente de novo na Configuração.", s.volta);
      }, function () { if (espera) { espera.lastChild.textContent = "O EnvGuard não responde mais. Veja na Configuração se o celular pareou."; } });
  }
  setTimeout(vez, 1500);
});
