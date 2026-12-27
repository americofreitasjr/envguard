// App do EnvGuard no celular (doc 06 §39.5 e §40). Página estática; a única
// biblioteca é o leitor de QR (jsqr.js, para o iPhone, que não lê QR pela
// página). Pareia com o computador (passkey deste celular e inscrição de
// avisos, entregues cifradas pelo retransmissor) e aprova os pedidos que
// chegam como aviso, assinando o hash do pedido com a passkey. O computador
// confere a assinatura; nada que esta página diga aprova sem ela.
"use strict";
(function () {
  var CACHE = "envguard-pedidos";
  var WORKER = "envguard-retransmissor";
  // O retransmissor do EnvGuard (doc 06 §49), o mesmo de phone.CommonRelay.
  // Vazio: só há o da própria pessoa.
  var COMUM = "https://retransmissor-envguard.americofreitas.dev";
  var $ = function (id) { return document.getElementById(id); };
  var telas = ["instalar", "ler", "camera-tela", "mesmo", "parear", "esperando", "pronto", "pedido", "lista", "feito", "vazio"];
  function mostrar(id) { telas.forEach(function (t) { $(t).hidden = t !== id; }); }
  var instalado = window.matchMedia("(display-mode: standalone)").matches || window.navigator.standalone === true;

  // ---- base64url
  function dec(s) {
    s = s.replace(/-/g, "+").replace(/_/g, "/");
    while (s.length % 4) s += "=";
    var b = atob(s), out = new Uint8Array(b.length);
    for (var i = 0; i < b.length; i++) out[i] = b.charCodeAt(i);
    return out;
  }
  function enc(buf) {
    var b = new Uint8Array(buf), s = "";
    for (var i = 0; i < b.length; i++) s += String.fromCharCode(b[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  // ---- retransmissor
  function relayCurto(r) {
    if (COMUM && r === COMUM) return "";
    var m = /^https:\/\/envguard-retransmissor\.([a-z0-9-]+)\.workers\.dev$/.exec(r || "");
    return m ? m[1] : (r || "");
  }
  function relayCompleto(s) {
    s = (s || "").trim();
    if (!s) return COMUM;
    if (s.indexOf("/") < 0 && s.indexOf(".") < 0) s = "https://" + WORKER + "." + s.toLowerCase() + ".workers.dev";
    else if (s.indexOf("://") < 0) s = "https://" + s;
    if (!/^https:\/\/[^\/@?#]+(\/[^?#]*)?$/.test(s)) return "";
    return s.replace(/\/+$/, "");
  }
  function topicoOk(t) { return /^[a-z0-9-]{8,80}$/.test(t); }
  function pegar(relay, topico) {
    // Com prazo: ao voltar do fundo, o celular às vezes deixa o pedido de
    // rede parado para sempre.
    var ctl = new AbortController(), prazo = setTimeout(function () { ctl.abort(); }, 8000);
    return fetch(relay + "/t/" + topico, { cache: "no-store", credentials: "omit", signal: ctl.signal }).then(function (r) {
      if (r.status === 200) return r.text();
      if (r.status === 204) return "";
      throw new Error("o retransmissor respondeu " + r.status);
    }).then(function (m) { clearTimeout(prazo); return m; }, function (e) { clearTimeout(prazo); throw e; });
  }
  function deixar(relay, topico, corpo) {
    return fetch(relay + "/t/" + topico, { method: "POST", body: corpo, headers: { "content-type": "text/plain" }, credentials: "omit" }).then(function (r) {
      if (r.status !== 200) throw new Error("o retransmissor respondeu " + r.status);
    });
  }
  function esperar(relay, topico, ms) {
    var fim = Date.now() + ms;
    return new Promise(function (ok, falha) {
      (function vez() {
        pegar(relay, topico).then(function (m) {
          if (m) return ok(m);
          if (Date.now() > fim) return falha(new Error("tempo esgotado"));
          setTimeout(vez, 2000);
        }, function () {
          if (Date.now() > fim) return falha(new Error("tempo esgotado"));
          setTimeout(vez, 2000);
        });
      })();
    });
  }

  // ---- cifra (doc 06 §49.2), a mesma de internal/phone/seal.go: o
  // retransmissor não lê nem troca o que passa por ele. Só WebCrypto.
  var texto = new TextEncoder();
  function chaveAES(chave, uso) { return crypto.subtle.importKey("raw", chave, "AES-GCM", false, [uso]); }
  function doTopico(iv, topico) { return { name: "AES-GCM", iv: iv, additionalData: texto.encode("envguard-retransmissor-1\n" + topico) }; }
  function cifrar(chave, topico, corpo) {
    var iv = crypto.getRandomValues(new Uint8Array(12));
    return chaveAES(chave, "encrypt").then(function (k) {
      return crypto.subtle.encrypt(doTopico(iv, topico), k, texto.encode(corpo));
    }).then(function (c) {
      var tudo = new Uint8Array(12 + c.byteLength);
      tudo.set(iv); tudo.set(new Uint8Array(c), 12);
      return "1." + enc(tudo);
    });
  }
  function abrir(chave, topico, m) {
    if (m.slice(0, 2) !== "1.") return Promise.reject(new Error("mensagem sem cifra"));
    return Promise.resolve().then(function () {
      var b = dec(m.slice(2));
      return chaveAES(chave, "decrypt").then(function (k) { return crypto.subtle.decrypt(doTopico(b.slice(0, 12), topico), k, b.slice(12)); });
    }).then(function (c) { return new TextDecoder().decode(c); });
  }
  // doCodigo tira do código do QR o tópico e a chave do pareamento; o código
  // em si nunca vai ao retransmissor.
  function doCodigo(codigo) {
    return crypto.subtle.importKey("raw", texto.encode(codigo.replace(/-/g, "")), "HKDF", false, ["deriveBits"]).then(function (k) {
      var tirar = function (info, bits) {
        return crypto.subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt: new Uint8Array(0), info: texto.encode("envguard-retransmissor-1 " + info) }, k, bits);
      };
      return Promise.all([tirar("topico", 128), tirar("chave", 256)]);
    }).then(function (r) { return { topico: "p-" + hex(new Uint8Array(r[0])), chave: new Uint8Array(r[1]) }; });
  }
  function hex(b) {
    var s = "";
    for (var i = 0; i < b.length; i++) s += ("0" + b[i].toString(16)).slice(-2);
    return s;
  }
  function chaveOk(s) {
    try { return typeof s === "string" && dec(s).length === 32; } catch (_) { return false; }
  }

  // ---- guardado neste celular
  function lerJSON(k, padrao) { try { return JSON.parse(localStorage.getItem(k)) || padrao; } catch (_) { return padrao; } }
  function gravarJSON(k, v) { localStorage.setItem(k, JSON.stringify(v)); }

  // Chaves dos avisos: feitas aqui, uma vez, para a mesma inscrição servir a
  // todos os computadores pareados; cada computador recebe a privada no
  // pareamento (só serve para mandar avisos a este celular).
  function chavesAviso() {
    var salvo = lerJSON("envguard.vapid", null);
    if (salvo && salvo.pub && salvo.priv) return Promise.resolve(salvo);
    return crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign"]).then(function (par) {
      return crypto.subtle.exportKey("jwk", par.privateKey);
    }).then(function (jwk) {
      var x = dec(jwk.x), y = dec(jwk.y), pub = new Uint8Array(65);
      pub[0] = 4; pub.set(x, 1); pub.set(y, 33);
      var v = { pub: enc(pub), priv: jwk.d };
      gravarJSON("envguard.vapid", v);
      return v;
    });
  }

  // ---- WebAuthn em JSON (o formato que o go-webauthn lê)
  function regJSON(c) {
    var r = c.response;
    return { id: c.id, rawId: enc(c.rawId), type: c.type, authenticatorAttachment: c.authenticatorAttachment || undefined,
      clientExtensionResults: {}, response: { clientDataJSON: enc(r.clientDataJSON), attestationObject: enc(r.attestationObject),
        transports: r.getTransports ? r.getTransports() : [] } };
  }
  function getJSON(c) {
    var r = c.response;
    return { id: c.id, rawId: enc(c.rawId), type: c.type, authenticatorAttachment: c.authenticatorAttachment || undefined,
      clientExtensionResults: {}, response: { clientDataJSON: enc(r.clientDataJSON), authenticatorData: enc(r.authenticatorData),
        signature: enc(r.signature), userHandle: r.userHandle ? enc(r.userHandle) : undefined } };
  }

  // ---- pareamento
  var oferta = null, relayAtual = "", registro = null, chavePar = null;
  function normalCodigo(s) {
    s = (s || "").toUpperCase().replace(/[^0-9A-Z]/g, "");
    return s.length === 20 ? s.match(/.{4}/g).join("-") : "";
  }
  function continuar(sozinho) {
    var relay = relayCompleto($("campo-relay").value), codigo = normalCodigo($("campo-codigo").value);
    $("ler-erro").textContent = "";
    if (!relay) { $("ler-erro").textContent = "Confira o retransmissor."; return; }
    if (!codigo) { $("ler-erro").textContent = "O código tem 20 letras e números."; return; }
    $("continuar").disabled = true;
    var par = null;
    doCodigo(codigo).then(function (d) {
      par = d;
      return pegar(relay, d.topico);
    }).then(function (m) {
      return m ? abrir(par.chave, par.topico, m).then(null, function () { return ""; }) : "";
    }).then(function (m) {
      var o = m ? JSON.parse(m) : null;
      if (!o || o.v !== 2 || !chaveOk(o.k) || !topicoOk(o.t) || !o.ch || !o.u || !o.c || o.x * 1000 < Date.now()) {
        throw new Error("Código não encontrado ou vencido. Peça um novo no computador.");
      }
      oferta = o; relayAtual = relay; registro = null; chavePar = par.chave;
      localStorage.removeItem("envguard.pareando");
      var nomes = Array.isArray(o.n) ? o.n.filter(function (n) { return typeof n === "string" && n; }) : [];
      if (!nomes.length) { preparar(false); return; }
      $("mesmo-computador").textContent = o.c;
      $("mesmo-nomes").textContent = nomes.join(", ");
      mostrar("mesmo");
    }).catch(function (e) {
      // Um QR antigo, guardado, não tira da tela quem já está pareado.
      if (sozinho && lerJSON("envguard.pareados", []).length) {
        localStorage.removeItem("envguard.pareando");
        mostrar("vazio"); atualizar();
        return;
      }
      $("ler-erro").textContent = e.message || "Não deu para ler o código.";
    }).then(function () { $("continuar").disabled = false; });
  }

  // Dois toques, porque o iPhone pede um toque da pessoa para cada um.
  // Celular novo: cria a passkey e liga os avisos. O mesmo celular, com o app
  // reinstalado (doc 06 §45): liga os avisos e assina com a passkey que já
  // tem; o computador reconhece e só troca o endereço dos avisos.
  var mesmo = false, inscricao = null;
  function preparar(eOMesmo) {
    mesmo = eOMesmo; registro = null; inscricao = null;
    $("parear-computador").textContent = oferta.c;
    $("parear-texto").textContent = mesmo ? "A chave deste celular continua nele. Falta só ligar os avisos de novo."
      : "Este celular vai poder aprovar os pedidos do EnvGuard desse computador, com Face ID ou digital.";
    $("campo-nome-linha").hidden = mesmo;
    $("passo-1").textContent = mesmo ? "Ligar os avisos" : "Criar a chave (Face ID ou digital)";
    $("passo-2").textContent = mesmo ? "Confirmar com Face ID ou digital" : "Ligar os avisos";
    $("passo-1").className = $("passo-2").className = "";
    $("parear-botao").textContent = mesmo ? "Ligar os avisos" : "Parear";
    $("parear-outro").hidden = !mesmo;
    $("parear-erro").textContent = "";
    mostrar("parear");
  }
  function parear() {
    var botao = $("parear-botao");
    $("parear-erro").textContent = "";
    botao.disabled = true;
    var passo = mesmo ? (inscricao ? confirmar() : inscrever().then(function () { feito1("Confirmar"); }))
      : (registro ? inscrever().then(function () { return entregar({ reg: registro, n: $("campo-nome").value || "" }, registro.rawId); }) : criarPasskey());
    passo.catch(function (e) {
      var cancelou = e && e.name === "NotAllowedError";
      $("parear-erro").textContent = cancelou ? (mesmo ? "Cancelado, ou a chave não está neste celular. Toque para tentar de novo." : "Cancelado. Toque de novo para tentar.") : (e.message || "Não deu para parear.");
    }).then(function () { botao.disabled = false; });
  }
  function feito1(proximo) {
    $("passo-1").className = "feito";
    $("parear-botao").textContent = proximo;
  }
  function criarPasskey() {
    // A data distingue as chaves do mesmo computador no app Senhas (§46.3).
    var agora = new Date(), dois = function (n) { return ("0" + n).slice(-2); };
    var nome = "EnvGuard · " + oferta.c + " · " + dois(agora.getDate()) + "/" + dois(agora.getMonth() + 1) + "/" + agora.getFullYear() + " " + dois(agora.getHours()) + ":" + dois(agora.getMinutes());
    return navigator.credentials.create({ publicKey: {
      challenge: dec(oferta.ch), rp: { id: location.hostname, name: "EnvGuard" },
      user: { id: dec(oferta.u), name: nome, displayName: nome },
      pubKeyCredParams: [{ type: "public-key", alg: -7 }, { type: "public-key", alg: -257 }],
      authenticatorSelection: { authenticatorAttachment: "platform", residentKey: "preferred", userVerification: "required" },
      attestation: "none", timeout: 120000 } }).then(function (c) {
      registro = regJSON(c);
      feito1("Ligar os avisos");
    });
  }
  // inscrever liga os avisos e, para o mesmo celular, já deixa pronto o que
  // ele vai assinar: o iPhone quer a passkey logo depois do toque.
  function inscrever() {
    return Notification.requestPermission().then(function (p) {
      if (p !== "granted") throw new Error("Sem os avisos, os pedidos não chegam. Permita os avisos do EnvGuard nos Ajustes.");
      return Promise.all([chavesAviso(), navigator.serviceWorker.ready]);
    }).then(function (r) {
      var v = r[0], reg = r[1];
      return reg.pushManager.getSubscription().then(function (s) {
        var chave = s && s.options && s.options.applicationServerKey ? enc(s.options.applicationServerKey) : "";
        if (s && chave === v.pub) return s;
        var antes = s ? s.unsubscribe() : Promise.resolve();
        return antes.then(function () { return reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: dec(v.pub) }); });
      }).then(function (s) {
        var sub = s.toJSON();
        return desafioReligar(oferta.ch, relayAtual, sub, v.pub).then(function (d) { inscricao = { sub: sub, vk: v, desafio: d }; });
      });
    });
  }
  // O que o mesmo celular assina: um resumo só para isto, com o endereço dos
  // avisos (como phone.relinkChallenge). Nunca o desafio cru: um QR de outro
  // programa não vira a aprovação de um pedido.
  function desafioReligar(ch, relay, sub, pub) {
    var partes = ["envguard-religar-1", ch, relay, sub.endpoint, sub.keys.p256dh, sub.keys.auth, pub];
    return crypto.subtle.digest("SHA-256", new TextEncoder().encode(partes.join("\n")));
  }
  // confirmar deixa o celular mostrar as chaves do EnvGuard que tem: a oferta
  // não diz quais são as pareadas.
  function confirmar() {
    return navigator.credentials.get({ publicKey: {
      challenge: inscricao.desafio, rpId: location.hostname, userVerification: "required", timeout: 120000 } }).then(function (c) {
      var g = getJSON(c);
      // Cada pareamento tem o seu usuário (§46.2); sem a lista, é o da oferta.
      var usuarios = Array.isArray(oferta.us) ? oferta.us : [oferta.u];
      if (g.response.userHandle && usuarios.indexOf(g.response.userHandle) < 0) {
        throw new Error("Essa chave é de outro computador ou de uma instalação antiga. Nada mudou. Toque de novo e escolha outra de " + oferta.c + ".");
      }
      return entregar({ get: g }, g.rawId);
    });
  }
  // Por que o computador recusou a resposta (phone.Refused…, doc 06 §45.2).
  var RECUSAS = {
    chave: "O computador não conhece a chave que este celular usou. Se apareceu mais de uma, toque em Confirmar e escolha outra. Senão, toque em É outro celular para criar uma nova.",
    assinatura: "O computador recebeu a resposta, mas ela não conferiu. Toque em Confirmar para tentar de novo.",
    resposta: "O computador não entendeu a resposta. Feche o app, abra de novo e leia o QR."
  };
  // entregar leva a resposta ao computador e espera ele confirmar.
  function entregar(corpo, rawId) {
    corpo.sub = inscricao.sub; corpo.vk = inscricao.vk;
    return cifrar(chavePar, oferta.t, JSON.stringify(corpo)).then(function (c) { return deixar(relayAtual, oferta.t, c); }).then(function () {
      $("esperando-texto").textContent = mesmo ? "Um instante." : "Agora confirme no computador que é você.";
      mostrar("esperando");
      return esperar(relayAtual, oferta.t + "-ok", 12 * 60 * 1000).catch(function () {
        throw new Error("O computador não confirmou a tempo. Clique em Parear no computador e leia o QR de novo.");
      });
    }).then(function (m) {
      return abrir(chavePar, oferta.t + "-ok", m).then(null, function () { return ""; });
    }).then(function (m) {
      var r = {};
      try { r = JSON.parse(m); } catch (_) { r = {}; }
      if (r.ok !== true && r.m) throw new Error(RECUSAS[r.m] || RECUSAS.resposta);
      if (r.ok !== true) throw new Error("O computador não confirmou este celular. Clique em Parear no computador e leia o QR de novo.");
      $("passo-2").className = "feito";
      return topicoDe(rawId);
    }).then(function (topico) {
      var lista = lerJSON("envguard.pareados", []).filter(function (p) { return p.computador !== oferta.c; });
      lista.push({ computador: oferta.c, relay: relayAtual, topico: topico, chave: oferta.k });
      gravarJSON("envguard.pareados", lista);
      $("pronto-computador").textContent = oferta.c;
      mostrar("pronto");
    }).catch(function (e) {
      if (!$("esperando").hidden) mostrar("parear");
      throw e;
    });
  }

  // ---- pedidos
  // O tópico deste celular no retransmissor (doc 06 §40.3): o computador
  // deixa ali cada pedido, além do aviso; o app busca ao abrir. Vem do ID da
  // passkey, como no computador (phone.PhoneTopic).
  function topicoDe(rawId) {
    return crypto.subtle.digest("SHA-256", dec(rawId)).then(function (h) {
      return "c-" + hex(new Uint8Array(h).slice(0, 16));
    });
  }
  function valido(p) {
    return p && p.v === 1 && typeof p.t === "string" && topicoOk(p.t) && typeof p.r === "string" &&
      p.r.indexOf("https://") === 0 && typeof p.ch === "string" && Array.isArray(p.k) && typeof p.x === "number" && (p.s === undefined || chaveOk(p.s));
  }
  // buscar traz os pedidos deixados nos tópicos deste celular para a mesma
  // lista que o aviso preenche.
  function buscar() {
    if (!("caches" in window)) return Promise.resolve();
    var lista = lerJSON("envguard.pareados", []).filter(function (p) { return p.topico && topicoOk(p.topico); });
    return Promise.all(lista.map(function (p) {
      return pegar(p.relay, p.topico).then(function (m) {
        // Pareado com chave: só vale o que vier cifrado com ela.
        return m && p.chave ? abrir(dec(p.chave), p.topico, m) : m;
      }).then(function (m) {
        var x = null;
        try { x = m ? JSON.parse(m) : null; } catch (_) { x = null; }
        if (!valido(x) || x.r !== p.relay) return;
        return caches.open(CACHE).then(function (c) {
          // O do aviso é o completo (com o comando): a cópia não o troca.
          return c.match("pedido/" + x.t).then(function (r) {
            if (r) return;
            return c.put(new Request("pedido/" + x.t), new Response(JSON.stringify(x), { headers: { "content-type": "application/json" } }));
          });
        });
      }, function () {});
    }));
  }
  var atual = null;
  // Respondidos nesta abertura: a cópia do retransmissor pode chegar depois
  // da resposta e não volta à tela.
  var respondidos = {};
  function pedidos() {
    if (!("caches" in window)) return Promise.resolve([]);
    return caches.open(CACHE).then(function (c) {
      return c.keys().then(function (ks) {
        return Promise.all(ks.map(function (k) {
          return c.match(k).then(function (r) { return r.json(); }).then(function (p) {
            if (!p || p.x * 1000 < Date.now() || respondidos[p.t]) { c.delete(k); return null; }
            return p;
          }, function () { c.delete(k); return null; });
        }));
      });
    }).then(function (l) { return l.filter(Boolean); });
  }
  function esquecer(p) { return caches.open(CACHE).then(function (c) { return c.delete("pedido/" + p.t); }); }
  function mostrarPedido(p) {
    atual = p;
    $("pedido-op").textContent = p.o || "Liberar os segredos?";
    $("pedido-projeto").textContent = p.p || "";
    $("pedido-linha").textContent = [p.e, p.c].filter(Boolean).join(" · ");
    $("pedido-comando").textContent = p.m || "";
    $("pedido-comando").hidden = !p.m;
    $("pedido-pasta").textContent = p.d ? "Na pasta " + p.d : "";
    $("pedido-pasta").hidden = !p.d;
    // O que falta aqui está no computador: só aprova quem diz que viu lá.
    $("pedido-conferir").hidden = !p.f;
    $("pedido-vi").checked = false;
    $("aprovar").disabled = !!p.f;
    $("pedido-erro").textContent = "";
    mostrar("pedido");
  }
  var respondendo = false, buscando = false;
  function ocupado() { return ["mesmo", "parear", "esperando", "camera-tela"].some(function (t) { return !$(t).hidden; }); }
  // atualizar mostra na hora o que já está no celular (o aviso guardou) e só
  // depois pergunta ao retransmissor.
  function atualizar() {
    if (!instalado) return;
    pedidos().then(desenhar).then(function () {
      if (buscando) return;
      buscando = true;
      return buscar().then(pedidos).then(desenhar).then(function () { buscando = false; }, function () { buscando = false; });
    }, function () {});
  }
  function desenhar(l) {
      if (respondendo || ocupado()) return;
      var mesmo = atual && !$("pedido").hidden ? l.filter(function (p) { return p.t === atual.t; })[0] : null;
      if (mesmo) {
        if (mesmo.m && !atual.m) mostrarPedido(mesmo);
        return;
      }
      if (l.length === 1) return mostrarPedido(l[0]);
      if (l.length > 1) {
        var ul = $("lista-itens");
        ul.textContent = "";
        l.forEach(function (p) {
          var li = document.createElement("li"), b = document.createElement("button");
          b.className = "btn"; b.type = "button";
          b.textContent = (p.o || "Liberar os segredos?") + " " + (p.p || "") + (p.c ? " · " + p.c : "");
          b.addEventListener("click", function () { mostrarPedido(p); });
          li.appendChild(b); ul.appendChild(li);
        });
        return mostrar("lista");
      }
      if (!$("feito").hidden || !$("pronto").hidden || !$("ler").hidden) return;
      mostrar(lerJSON("envguard.pareados", []).length ? "vazio" : "ler");
  }
  function responder(aprovar) {
    var p = atual;
    if (!p || respondendo || (aprovar && p.f && !$("pedido-vi").checked)) return;
    respondendo = true;
    $("aprovar").disabled = $("negar").disabled = true;
    $("pedido-erro").textContent = "";
    var corpo = aprovar ? navigator.credentials.get({ publicKey: {
      challenge: dec(p.ch), rpId: location.hostname, userVerification: "required", timeout: 120000,
      allowCredentials: p.k.map(function (id) { return { type: "public-key", id: dec(id) }; }) } }).then(function (c) { return JSON.stringify(getJSON(c)); })
      : Promise.resolve('{"negar":true}');
    corpo.then(function (c) { return p.s ? cifrar(dec(p.s), p.t, c) : c; }).then(function (c) { return deixar(p.r, p.t, c); }).then(function () {
      respondidos[p.t] = true;
      return esquecer(p);
    }).then(function () {
      atual = null;
      $("feito-selo").textContent = aprovar ? "✓" : "✕";
      $("feito-selo").className = aprovar ? "selo ok" : "selo negado";
      $("feito-titulo").textContent = aprovar ? "Aprovado" : "Negado";
      $("feito-texto").textContent = aprovar ? "Pode voltar ao computador." : "O pedido foi negado no computador. Se não foi você, troque as senhas do projeto.";
      mostrar("feito");
    }).catch(function (e) {
      $("pedido-erro").textContent = (e && e.name === "NotAllowedError") ? "Cancelado. Toque de novo para aprovar." : "Não deu para responder: " + (e.message || e);
    }).then(function () {
      respondendo = false;
      $("negar").disabled = false;
      $("aprovar").disabled = !!(atual && atual.f && !$("pedido-vi").checked);
    });
  }

  // ---- câmera dentro do app (doc 06 §40.2): BarcodeDetector onde houver;
  // no iPhone, o leitor embutido (jsqr.js) olha cada quadro do vídeo.
  var fluxo = null, antesDaCamera = "ler";
  function pararCamera() {
    if (fluxo) fluxo.getTracks().forEach(function (t) { t.stop(); });
    fluxo = null;
    $("video").srcObject = null;
  }
  function semCamera(msg) {
    pararCamera();
    mostrar("ler");
    $("manual").hidden = false;
    $("ler-erro").textContent = msg;
  }
  function lerQR() {
    antesDaCamera = telas.filter(function (t) { return !$(t).hidden && t !== "camera-tela"; })[0] || "ler";
    $("ler-erro").textContent = "";
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) return semCamera("Este navegador não abre a câmera. Digite o código.");
    var video = $("video"), det = null, tela = document.createElement("canvas"), ctx = tela.getContext("2d", { willReadFrequently: true });
    if ("BarcodeDetector" in window) { try { det = new window.BarcodeDetector({ formats: ["qr_code"] }); } catch (_) { det = null; } }
    mostrar("camera-tela");
    navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" }, audio: false }).then(function (s) {
      fluxo = s;
      video.srcObject = s;
      video.play();
      var achou = function (texto) {
        var x = lerLink(texto);
        if (!x) return false;
        pararCamera(); preencher(x); mostrar("ler"); continuar(false);
        return true;
      };
      (function vez() {
        if (!fluxo) return;
        if (video.readyState < 2 || !video.videoWidth) { setTimeout(vez, 150); return; }
        if (det) {
          det.detect(video).then(function (cs) {
            if (cs.some(function (c) { return achou(c.rawValue); })) return;
            setTimeout(vez, 150);
          }, function () { det = null; setTimeout(vez, 150); });
          return;
        }
        var w = Math.min(video.videoWidth, 640), h = Math.round(video.videoHeight * w / video.videoWidth);
        tela.width = w; tela.height = h;
        ctx.drawImage(video, 0, 0, w, h);
        var q = window.jsQR ? window.jsQR(ctx.getImageData(0, 0, w, h).data, w, h, { inversionAttempts: "dontInvert" }) : null;
        if (q && achou(q.data)) return;
        setTimeout(vez, 200);
      })();
    }, function (e) {
      semCamera(e && e.name === "NotAllowedError" ? "Sem acesso à câmera. Permita em Ajustes → EnvGuard, ou digite o código." : "Não deu para abrir a câmera. Digite o código.");
    });
  }
  // lerLink só aceita o endereço desta página com o retransmissor e o
  // código depois do # (T238): um QR qualquer não pareia.
  function lerLink(s) {
    s = s || "";
    var aqui = location.origin + location.pathname, i = s.indexOf("#");
    if (i < 0 || s.slice(0, i) !== aqui) return null;
    var q = new URLSearchParams(s.slice(i + 1)), r = q.get("r"), c = q.get("c");
    return r && c && relayCompleto(r) ? { r: r, c: c } : null;
  }
  function preencher(x) { $("campo-relay").value = relayCurto(x.r); $("campo-codigo").value = x.c; }

  // ---- início
  if ("serviceWorker" in navigator) navigator.serviceWorker.register("sw.js");
  var doQR = lerLink(location.href);
  if (doQR) {
    // Guardado para o app instalado (no Android ele lê o que o navegador
    // guardou; no iPhone, não: por isso a tela mostra o código).
    gravarJSON("envguard.pareando", doQR);
    history.replaceState(null, "", location.pathname);
  }
  $("continuar").addEventListener("click", function () { continuar(false); });
  $("mesmo-sim").addEventListener("click", function () { preparar(true); });
  $("mesmo-nao").addEventListener("click", function () { preparar(false); });
  $("parear-outro").addEventListener("click", function () { preparar(false); });
  $("parear-botao").addEventListener("click", parear);
  $("aprovar").addEventListener("click", function () { responder(true); });
  $("negar").addEventListener("click", function () { responder(false); });
  $("outro").addEventListener("click", lerQR);
  $("outro-qr").addEventListener("click", lerQR);
  $("pedido-vi").addEventListener("change", function () { $("aprovar").disabled = respondendo || !$("pedido-vi").checked; });
  $("camera").addEventListener("click", lerQR);
  $("camera-cancelar").addEventListener("click", function () { pararCamera(); mostrar(antesDaCamera); atualizar(); });
  $("digitar").addEventListener("click", function () { $("manual").hidden = false; $("digitar").hidden = true; $("campo-codigo").focus(); });
  if (COMUM) $("campo-relay").placeholder = "vazio: o do EnvGuard";
  if (!instalado) {
    var x = doQR || lerJSON("envguard.pareando", null);
    $("instalar-codigo").textContent = x ? (relayCurto(x.r) + "  " + x.c).trim() : "";
    $("instalar-alt").hidden = !x;
    mostrar("instalar");
    return;
  }
  var guardado = lerJSON("envguard.pareando", null);
  if (guardado) { preencher(guardado); $("manual").hidden = false; }
  else { var ult = lerJSON("envguard.pareados", []).slice(-1)[0]; if (ult) $("campo-relay").value = relayCurto(ult.relay); }
  if (navigator.serviceWorker) navigator.serviceWorker.addEventListener("message", atualizar);
  // O iPhone nem sempre avisa que o app voltou: ouve os três sinais e, com o
  // app na tela, olha de novo a cada poucos segundos.
  document.addEventListener("visibilitychange", function () { if (!document.hidden) atualizar(); });
  window.addEventListener("pageshow", atualizar);
  window.addEventListener("focus", atualizar);
  setInterval(function () { if (!document.hidden) atualizar(); }, 4000);
  mostrar(guardado || !lerJSON("envguard.pareados", []).length ? "ler" : "vazio");
  // No Android, o app instalado lê o que o navegador guardou do QR: segue
  // direto para o pareamento, sem pedir para ler de novo.
  if (guardado) continuar(true); else atualizar();
})();
