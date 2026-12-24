// Roda o app.js de verdade num DOM mínimo (T268, T259): o pedido guardado
// aparece sem esperar a rede, a cópia do retransmissor não troca o do aviso
// nem volta depois de respondida, e o que falta exige conferir.
"use strict";
const fs = require("fs"), vm = require("vm"), dir = process.argv[2];
const els = {}, on = {}, store = {}, cache = {};
const html = fs.readFileSync(dir + "/index.html", "utf8");
for (const m of html.matchAll(/<(\w+)([^>]*\bid="([^"]+)"[^>]*)>/g)) {
  const l = {};
  els[m[3]] = { hidden: /\bhidden\b/.test(m[2]), textContent: "", value: "", checked: false, disabled: false,
    addEventListener: (e, f) => { l[e] = f; }, fire: (e) => l[e] && l[e](), focus() {}, appendChild() {} };
}
const key = (k) => (typeof k === "string" ? k : k.url);
const box = {
  put: async (k, r) => { cache[key(k)] = r.body; }, delete: async (k) => delete cache[key(k)],
  match: async (k) => (cache[key(k)] ? { json: async () => JSON.parse(cache[key(k)]) } : undefined),
  keys: async () => Object.keys(cache).map((url) => ({ url })),
};
let net = () => new Promise(() => {}), posts = [], tick;
const window = { matchMedia: () => ({ matches: true }), navigator: {}, caches: {}, addEventListener: (e, f) => { on[e] = f; } };
const video = () => ({ getContext: () => ({}) });
const sw = { register() {}, addEventListener: (e, f) => { on.sw = f; } };
const ctx = {
  window, console, Promise, Date, JSON, Uint8Array, URLSearchParams, AbortController, setTimeout, clearTimeout, atob, btoa,
  setInterval: (f) => { tick = f; }, caches: { open: async () => box }, Request: function (u) { this.url = u; }, Response: function (b) { this.body = b; },
  crypto: { subtle: globalThis.crypto.subtle }, TextEncoder, Notification: { requestPermission: async () => "granted" }, location: { hostname: "x", origin: "https://x", pathname: "/", href: "https://x/" }, history: {},
  localStorage: { getItem: (k) => store[k] || null, setItem: (k, v) => { store[k] = v; }, removeItem: (k) => delete store[k] },
  navigator: { serviceWorker: sw, mediaDevices: { getUserMedia: () => new Promise(() => {}) }, credentials: { get: async () => ({ id: "a", rawId: new Uint8Array(1), type: "public-key", response: { clientDataJSON: new Uint8Array(1), authenticatorData: new Uint8Array(1), signature: new Uint8Array(1) } }) } },
  document: { hidden: false, getElementById: (id) => els[id], addEventListener: (e, f) => { on[e] = f; }, createElement: () => Object.assign(video(), { addEventListener() {}, appendChild() {} }) },
  fetch: (u, o) => { if (o.method === "POST") { posts.push(o.body); return Promise.resolve({ status: 200 }); } return net(u, o); },
};
const dorme = (ms) => new Promise((r) => setTimeout(r, ms));
// Espera também o passo do pareamento acabar (o botão volta): numa máquina
// lenta, 30 ms não bastam.
const wait = async (ms) => {
  await dorme(ms || 30);
  for (let i = 0; i < 1000 && (els["parear-botao"].disabled || els.continuar.disabled); i++) await dorme(10);
};
const check = (ok, msg) => { if (!ok) { console.error("FALHOU: " + msg); process.exit(1); } };
const req = (t, more) => Object.assign({ v: 1, t: "a-" + t, r: "https://r", ch: "AA", k: ["AA"], x: Date.now() / 1000 + 100, o: "Liberar os segredos?", p: "loja-api" }, more);
const saved = (r) => { cache["pedido/" + r.t] = JSON.stringify(r); };
(async () => {
  store["envguard.pareados"] = JSON.stringify([{ computador: "NOTE-ANA", relay: "https://r", topico: "c-0123456789" }]);
  vm.runInNewContext(fs.readFileSync(dir + "/app.js", "utf8"), ctx);
  await wait();
  check(!els.vazio.hidden, "sem pedido, mostra vazio");

  // A rede parada não segura o pedido que o aviso já guardou.
  const full = req("00000001", { m: "npm start", d: "/home/ana/api" });
  saved(full); on.pageshow(); await wait();
  check(!els.pedido.hidden && els["pedido-comando"].textContent === "npm start" && !els["pedido-comando"].hidden, "pedido guardado aparece com a rede parada");
  check(els["pedido-pasta"].textContent.includes("/home/ana/api") && !els.aprovar.disabled && els["pedido-conferir"].hidden, "completo: aprova direto");
  els.aprovar.fire("click"); await wait();
  check(posts.length === 1 && !els.feito.hidden, "aprovou");
  process.exitCode = 0;
  check(!cache["pedido/" + full.t], "esquece o respondido");
  saved(full); tick(); await wait();
  check(els.pedido.hidden, "o respondido não volta");

  // Só a cópia, sem o comando: precisa conferir no computador.
  const copy = req("00000002", { f: true });
  saved(copy); on.focus(); await wait();
  check(!els.pedido.hidden && els.aprovar.disabled && !els["pedido-conferir"].hidden, "sem o comando, não aprova direto");
  els.aprovar.fire("click"); await wait();
  check(posts.length === 1, "aprovou sem conferir");
  // O aviso chega depois, com o comando: a tela completa.
  saved(req("00000002", { m: "npm test" })); on.sw(); await wait();
  check(els["pedido-comando"].textContent === "npm test" && !els.aprovar.disabled, "o aviso completa a tela");
  // O mesmo celular, com o app reinstalado (T274): liga os avisos e assina
  // com a chave que já tem, sem o desafio cru; o computador confirma.
  delete store["envguard.pareados"];
  const oferta = { v: 1, t: "r-0123456789", ch: "AAAA", u: "dXN1", c: "NOTE-ANA", x: Date.now() / 1000 + 100, n: ["iPhone da Ana"] };
  const fila = { "/t/p-abcd2345": JSON.stringify(oferta), "/t/r-0123456789-ok": '{"ok":true}' };
  net = async (u) => { const k = u.replace("https://r", ""), m = fila[k]; delete fila[k]; return m ? { status: 200, text: async () => m } : { status: 204 }; };
  store["envguard.vapid"] = JSON.stringify({ pub: "PUB", priv: "PRIV" });
  const inscrita = { options: {}, toJSON: () => ({ endpoint: "https://push.example/ana", keys: { p256dh: "x", auth: "y" } }) };
  sw.ready = Promise.resolve({ pushManager: { getSubscription: async () => null, subscribe: async () => inscrita } });
  let assinou = null, criou = 0;
  const cred = { id: "a", rawId: new Uint8Array(1), type: "public-key" };
  ctx.navigator.credentials.get = async (o) => { assinou = o.publicKey; return Object.assign({ response: { clientDataJSON: new Uint8Array(1), authenticatorData: new Uint8Array(1), signature: new Uint8Array(1), userHandle: Buffer.from("usu") } }, cred); };
  let nomeChave = "";
  ctx.navigator.credentials.create = async (o) => { criou++; nomeChave = o.publicKey.user.name; return Object.assign({ response: { clientDataJSON: new Uint8Array(1), attestationObject: new Uint8Array(1) } }, cred); };
  posts = [];
  els["campo-relay"].value = "https://r"; els["campo-codigo"].value = "abcd-2345";
  els.continuar.fire("click"); await wait();
  check(!els.mesmo.hidden && els["mesmo-nomes"].textContent === "iPhone da Ana", "pergunta se é o mesmo celular");
  els["mesmo-sim"].fire("click");
  check(!els.parear.hidden && els["campo-nome-linha"].hidden && els["parear-botao"].textContent === "Ligar os avisos", "passos do mesmo celular");
  els["parear-botao"].fire("click"); await wait();
  check(!assinou && els["parear-botao"].textContent === "Confirmar", "um toque para cada passo");
  els["parear-botao"].fire("click"); await wait();
  check(Buffer.from(assinou.challenge).toString("hex") === process.argv[3], "o que assina é o mesmo que o computador confere");
  check(!assinou.allowCredentials && criou === 0, "usa a chave que já tem");
  check(posts.length === 1 && JSON.parse(posts[0]).get && !JSON.parse(posts[0]).reg && !els.pronto.hidden, "o computador confirmou");
  check(JSON.parse(store["envguard.pareados"])[0].computador === "NOTE-ANA", "a lista voltou");

  // Chave que o computador não conhece (T275): o app diz, em vez de esperar.
  fila["/t/p-abcd2345"] = JSON.stringify(oferta); fila["/t/r-0123456789-ok"] = '{"m":"chave","ok":false}';
  delete store["envguard.pareados"];
  els.continuar.fire("click"); await wait();
  els["mesmo-sim"].fire("click");
  els["parear-botao"].fire("click"); await wait();
  els["parear-botao"].fire("click"); await wait();
  check(!els.parear.hidden && els["parear-erro"].textContent.includes("não conhece a chave") && !els["parear-outro"].hidden, "chave desconhecida: diz e oferece outro caminho");

  // Cada pareamento tem o seu usuário (T281): vale a lista dos pareados, e uma
  // chave de fora dela não é enviada.
  const nova = Object.assign({}, oferta, { u: "bm92bw", us: ["b3V0cm8", "dXN1"] });
  fila["/t/p-abcd2345"] = JSON.stringify(nova); fila["/t/r-0123456789-ok"] = '{"ok":true}';
  posts = []; els.continuar.fire("click"); await wait();
  els["mesmo-sim"].fire("click");
  els["parear-botao"].fire("click"); await wait();
  els["parear-botao"].fire("click"); await wait();
  check(posts.length === 1 && !els.pronto.hidden, "reconhece a chave de um pareamento anterior");
  fila["/t/p-abcd2345"] = JSON.stringify(Object.assign({}, nova, { us: ["b3V0cm8"] }));
  posts = []; els.continuar.fire("click"); await wait();
  els["mesmo-sim"].fire("click");
  els["parear-botao"].fire("click"); await wait();
  els["parear-botao"].fire("click"); await wait();
  check(posts.length === 0 && els["parear-erro"].textContent.includes("Nada mudou"), "chave de outro computador: diz e não envia");

  // Outro celular: cria a chave, e a recusa do computador aparece.
  fila["/t/p-abcd2345"] = JSON.stringify(oferta); fila["/t/r-0123456789-ok"] = '{"ok":false}';
  posts = []; delete store["envguard.pareados"];
  els.continuar.fire("click"); await wait();
  els["mesmo-nao"].fire("click");
  check(!els["campo-nome-linha"].hidden && els["parear-outro"].hidden, "passos de um celular novo");
  els["parear-botao"].fire("click"); await wait();
  els["parear-botao"].fire("click"); await wait();
  check(criou === 1 && JSON.parse(posts[0]).reg && !els.parear.hidden && els["parear-erro"].textContent.includes("não confirmou") && !store["envguard.pareados"], "a recusa não parece pareado");
  check(/^EnvGuard · NOTE-ANA · \d\d\/\d\d\/\d{4} \d\d:\d\d$/.test(nomeChave), "o nome da chave tem o computador e a data (T282): " + nomeChave);

  // Cancelar a câmera volta para a tela de antes.
  store["envguard.pareados"] = JSON.stringify([{ computador: "NOTE-ANA", relay: "https://r", topico: "c-0123456789" }]);
  Object.keys(cache).forEach((k) => delete cache[k]);
  els.parear.hidden = true; els.vazio.hidden = false;
  els.outro.fire("click"); await wait();
  check(!els["camera-tela"].hidden, "a câmera abriu");
  els["camera-cancelar"].fire("click"); await wait();
  check(!els.vazio.hidden && els.ler.hidden, "cancelar a câmera volta para onde estava");
  console.log("ok");
  process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });
