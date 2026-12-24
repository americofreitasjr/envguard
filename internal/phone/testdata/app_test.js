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
const sw = { register() {}, addEventListener: (e, f) => { on.sw = f; } };
const ctx = {
  window, console, Promise, Date, JSON, Uint8Array, URLSearchParams, AbortController, setTimeout, clearTimeout, atob, btoa,
  setInterval: (f) => { tick = f; }, caches: { open: async () => box }, Request: function (u) { this.url = u; }, Response: function (b) { this.body = b; },
  crypto: { subtle: {} }, location: { hostname: "x", origin: "https://x", pathname: "/", href: "https://x/" }, history: {},
  localStorage: { getItem: (k) => store[k] || null, setItem: (k, v) => { store[k] = v; }, removeItem: (k) => delete store[k] },
  navigator: { serviceWorker: sw, credentials: { get: async () => ({ id: "a", rawId: new Uint8Array(1), type: "public-key", response: { clientDataJSON: new Uint8Array(1), authenticatorData: new Uint8Array(1), signature: new Uint8Array(1) } }) } },
  document: { hidden: false, getElementById: (id) => els[id], addEventListener: (e, f) => { on[e] = f; }, createElement: () => ({ addEventListener() {}, appendChild() {} }) },
  fetch: (u, o) => { if (o.method === "POST") { posts.push(o.body); return Promise.resolve({ status: 200 }); } return net(u, o); },
};
const wait = (ms) => new Promise((r) => setTimeout(r, ms || 30));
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
  console.log("ok");
  process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });
