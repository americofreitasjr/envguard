(function () {
  "use strict";
  var card = document.querySelector(".card");
  function decide(action, fields) {
    return fetch(action, { method: "POST", body: new URLSearchParams(fields), headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin" })
      .then(function (r) { return r.json(); });
  }
  function end(title, text) {
    card.innerHTML = "";
    var h = document.createElement("h1"), p = document.createElement("p");
    h.textContent = title; p.className = "sub"; p.textContent = "Esta janela fecha em instantes.";
    card.appendChild(h); card.appendChild(p);
    setTimeout(function () { window.close(); p.textContent = text || "Pode fechar esta janela."; }, 2000);
  }
  function answer(d) {
    if (d.resultado === "continuar") { location.href = d.endereco; return; }
    if (d.resultado === "tentar") {
      var e = document.getElementById("err"), n = document.getElementById("tentativas"), c = document.getElementById("code");
      e.textContent = d.mensagem; e.hidden = false;
      if (n) { n.textContent = d.tentativas + (d.tentativas === 1 ? " tentativa restante" : " tentativas restantes"); }
      if (c) { c.value = ""; c.focus(); }
      lock(false);
      return;
    }
    end(d.titulo || "Pedido encerrado", d.mensagem);
  }
  function lock(on) {
    document.querySelectorAll("button").forEach(function (b) { b.disabled = on; });
  }
  window.envguardDecide = function (action, fields) {
    lock(true);
    return decide(action, fields).then(answer, function () { end("Pedido encerrado", "Este pedido já foi respondido ou terminou. Veja o terminal."); });
  };
  document.querySelectorAll("form[data-decide]").forEach(function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      window.envguardDecide(f.action, new FormData(f));
    });
  });
})();
