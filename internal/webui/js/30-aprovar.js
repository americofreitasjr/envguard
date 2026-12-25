// Aprovar: a página de aprovação (e o cadastro de passkey) envia Autorizar e
// Negar por fetch, sem trocar de página, para poder fechar a própria janela
// no fim (doc 06 §19.3: uma janela só se fecha sozinha se o endereço nunca
// mudou). Ligado no cartão da página (data-eg="aprovar"). Sem script, os
// formulários postam como antes e a janela fica com o resultado. Só esta
// página tem connect-src 'self' no CSP; nas outras, o fetch é bloqueado.
// Quando a aprovação começou na home e veio na janela dela (doc 06 §27.3), a
// resposta traz "volta", o endereço da home fixado pelo processo: a página
// vai para lá em vez de se fechar.
EG.comportamento("aprovar", function (card) {
  "use strict";
  function decide(action, fields) {
    return fetch(action, { method: "POST", body: new URLSearchParams(fields), headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin" })
      .then(function (r) { return r.json(); });
  }
  // volta: o endereço da home, quando a página veio na janela dela (doc 06
  // §27.3); posto pelo processo que serve a página, nunca pela página.
  var volta = card.getAttribute("data-volta") || "";
  var sent = false;
  // end mostra o resultado e o motivo ("Pode fechar esta janela." fica para
  // quando a janela não consegue se fechar). Na janela da home, oferece a
  // volta em vez de fechar.
  function end(title, text) {
    sent = true;
    while (card.firstChild) { card.removeChild(card.firstChild); }
    var h = document.createElement("h1");
    h.textContent = title;
    card.appendChild(h);
    var why = (text || "").replace("Pode fechar esta janela.", "").trim();
    if (why && why !== title + ".") {
      var w = document.createElement("p");
      w.className = "sub"; w.textContent = why;
      card.appendChild(w);
    }
    var p = document.createElement("p");
    p.className = "sub";
    card.appendChild(p);
    if (volta) {
      var a = document.createElement("a");
      a.href = volta; a.textContent = "Voltar à home";
      p.appendChild(a);
      return;
    }
    p.textContent = "Esta janela fecha em instantes.";
    setTimeout(function () { window.close(); p.textContent = "Pode fechar esta janela."; }, 2000);
  }
  function lock(on) {
    document.querySelectorAll("button").forEach(function (b) { b.disabled = on; });
  }
  var relogio = 0;
  function answer(d) {
    // Uma resposta nova para a contagem de "já usado" (doc 06 §29.6):
    // senão ela escreveria por cima da mensagem nova.
    clearInterval(relogio);
    if (d.resultado === "continuar") { location.href = d.endereco; return; }
    if (d.resultado === "tentar") {
      var e = document.getElementById("err"), n = document.getElementById("tentativas"), c = document.getElementById("code");
      e.textContent = d.mensagem; e.hidden = false;
      if (n) { n.textContent = d.tentativas + (d.tentativas === 1 ? " tentativa restante" : " tentativas restantes"); }
      if (c) { c.value = ""; c.focus(); }
      var rec = document.getElementById("recuperacao");
      if (rec) { rec.value = ""; rec.focus(); }
      sent = false;
      lock(false);
      // Já usado (doc 06 §29.6): conta até o próximo e limpa o
      // campo; a mensagem vem do servidor, só o número muda.
      if (d.espera > 0) { esperar(e, c, d.mensagem, d.espera); }
      return;
    }
    if (d.volta) { sent = true; location.replace(d.volta); return; }
    end(d.titulo || "Pedido encerrado", d.mensagem);
  }
  function esperar(e, c, msg, n) {
    clearInterval(relogio);
    relogio = setInterval(function () {
      n--;
      if (n <= 0) {
        clearInterval(relogio);
        e.hidden = true;
        if (c) { c.value = ""; c.focus(); }
        return;
      }
      e.textContent = msg.replace(/\(\d+ s\)/, "(" + n + " s)");
    }, 1000);
  }
  function send(action, fields) {
    sent = true;
    lock(true);
    return decide(action, fields).then(answer, function () { end("Pedido encerrado", "Este pedido já foi respondido ou expirou."); });
  }
  // O pedido espera um tempo limitado; quando acaba, o servidor já saiu e a
  // página diz isso, em vez de manter um formulário que não responde mais.
  var expira = parseInt(card.getAttribute("data-expira") || "0", 10);
  if (expira > 0) {
    setTimeout(function () {
      // O que não aconteceu depende da operação (doc 06 §29.4).
      var nada = card.getAttribute("data-nada") || "Nada foi liberado.";
      if (!sent) { end("Pedido expirado", "O tempo para responder acabou. " + nada); }
    }, expira * 1000);
  }
  // Passkey (doc 06 §21): o botão traz as opções publicKey feitas pelo
  // EnvGuard; a resposta vai pelo mesmo send.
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
  // Padrão indisponível (doc 06 §39.4): a passkey deste computador como
  // botão único, num navegador que não a oferece, abre a lista.
  var only = pk && pk.querySelector('button.main[data-tipo="computador"]');
  var other = pk && pk.querySelector("a[data-outro]");
  if (only && other) {
    var avail = window.PublicKeyCredential && PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable;
    if (!avail) { location.replace(other.href + "&motivo=passkey"); }
    else { avail.call(PublicKeyCredential).then(function (ok) { if (!ok) { location.replace(other.href + "&motivo=passkey"); } }, function () {}); }
  }
  if (pk) {
    pk.querySelectorAll("button[data-passkey]").forEach(function (b) {
      b.addEventListener("click", function () {
        if (!window.PublicKeyCredential || !navigator.credentials) { showErr("Este navegador não aceita passkey."); return; }
        var opts = pkOptions(JSON.parse(b.getAttribute("data-passkey")));
        var ask = pk.hasAttribute("data-cadastro") ? navigator.credentials.create({ publicKey: opts }) : navigator.credentials.get({ publicKey: opts });
        lock(true);
        ask.then(function (c) {
          return send(pk.getAttribute("data-action"), { csrf: pk.getAttribute("data-csrf"), passkey: pkJSON(c) });
        }, function () {
          lock(false);
          showErr("A passkey foi cancelada ou não respondeu. Tente de novo.");
        });
      });
    });
  }
  // Celular (doc 06 §39.5): o pedido foi para o celular; a página pergunta
  // ao EnvGuard se ele respondeu e segue a decisão, como se fosse dela.
  var cel = document.getElementById("celular");
  if (cel) {
    var estado = cel.getAttribute("data-estado");
    var vez = function () {
      if (sent) { return; }
      fetch(estado, { headers: { "X-EnvGuard": "fetch" }, credentials: "same-origin", cache: "no-store" })
        .then(function (r) { return r.json(); })
        .then(function (s) {
          if (sent) { return; }
          if (s.decisao) { answer(s.decisao); return; }
          // O retransmissor parou: diz e deixa os outros métodos à mão.
          if (s.aviso) { showErr(s.aviso); }
          if (!s.esperando) { end("Pedido encerrado", "Este pedido já foi respondido."); return; }
          setTimeout(vez, 1500);
        }, function () { setTimeout(vez, 3000); });
    };
    setTimeout(vez, 1500);
  }
  document.querySelectorAll("form[data-decide]").forEach(function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      send(f.action, new FormData(f));
    });
  });
});
