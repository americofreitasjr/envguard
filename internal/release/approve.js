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
  // Passkey (doc 06 §21): the button carries the publicKey options made by
  // the EnvGuard; the answer goes by the same envguardDecide.
  function b64u(buf) {
    var s = "", b = new Uint8Array(buf);
    for (var i = 0; i < b.length; i++) { s += String.fromCharCode(b[i]); }
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }
  function unb64u(s) {
    s = s.replace(/-/g, "+").replace(/_/g, "/");
    while (s.length % 4) { s += "="; }
    var r = atob(s), b = new Uint8Array(r.length);
    for (var i = 0; i < r.length; i++) { b[i] = r.charCodeAt(i); }
    return b.buffer;
  }
  function pkOptions(o) {
    o.challenge = unb64u(o.challenge);
    if (o.user) { o.user.id = unb64u(o.user.id); }
    (o.allowCredentials || []).concat(o.excludeCredentials || []).forEach(function (c) { c.id = unb64u(c.id); });
    return o;
  }
  function pkJSON(c) {
    var r = c.response, id = b64u(c.rawId);
    var out = { id: id, rawId: id, type: c.type, clientExtensionResults: {}, response: { clientDataJSON: b64u(r.clientDataJSON) } };
    if (c.authenticatorAttachment) { out.authenticatorAttachment = c.authenticatorAttachment; }
    if (r.attestationObject) {
      out.response.attestationObject = b64u(r.attestationObject);
      if (r.getTransports) { out.response.transports = r.getTransports(); }
    } else {
      out.response.authenticatorData = b64u(r.authenticatorData);
      out.response.signature = b64u(r.signature);
      if (r.userHandle) { out.response.userHandle = b64u(r.userHandle); }
    }
    return JSON.stringify(out);
  }
  function showErr(text) {
    var e = document.getElementById("err");
    if (e) { e.textContent = text; e.hidden = false; }
  }
  var pk = document.getElementById("passkey");
  if (pk) {
    pk.querySelectorAll("button[data-passkey]").forEach(function (b) {
      b.addEventListener("click", function () {
        if (!window.PublicKeyCredential || !navigator.credentials) { showErr("Este navegador não aceita passkey."); return; }
        var opts = pkOptions(JSON.parse(b.getAttribute("data-passkey")));
        var ask = pk.hasAttribute("data-cadastro") ? navigator.credentials.create({ publicKey: opts }) : navigator.credentials.get({ publicKey: opts });
        lock(true);
        ask.then(function (c) {
          return window.envguardDecide(pk.getAttribute("data-action"), { csrf: pk.getAttribute("data-csrf"), passkey: pkJSON(c) });
        }, function () {
          lock(false);
          showErr("A passkey foi cancelada ou não respondeu. Tente de novo.");
        });
      });
    });
  }
  document.querySelectorAll("form[data-decide]").forEach(function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      window.envguardDecide(f.action, new FormData(f));
    });
  });
})();
