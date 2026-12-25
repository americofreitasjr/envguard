// Roda o relay/worker.js de verdade (T295), com um armazenamento de Durable
// Object em memória. "servir": fica num endereço local, para o teste em Go.
import http from "node:http";
import { pathToFileURL } from "node:url";
const mod = await import(pathToFileURL(process.argv[2]));
const ORIGIN = "https://americofreitasjr.github.io";
const objetos = new Map();
let limitado = false, ips = [];
const env = {
  TOPICOS: {
    idFromName: (n) => n,
    get: (n) => {
      if (!objetos.has(n)) {
        const dados = new Map(), o = { dados, alarme: null };
        o.obj = new mod.Topico({ storage: {
          get: async (k) => dados.get(k), put: async (k, v) => { dados.set(k, structuredClone(v)); }, deleteAll: async () => { dados.clear(); },
          setAlarm: async (t) => { o.alarme = t; }, deleteAlarm: async () => { o.alarme = null; },
        } });
        objetos.set(n, o);
      }
      return { fetch: (u, i) => objetos.get(n).obj.fetch(new Request(u, i)) };
    },
  },
  LIMITE: { limit: async ({ key }) => { ips.push(key); return { success: !limitado }; } },
};
const worker = mod.default;
if (process.argv[3] === "servir") {
  const srv = http.createServer(async (q, r) => {
    const partes = []; for await (const p of q) partes.push(p);
    const resp = await worker.fetch(new Request("http://x" + q.url, { method: q.method, headers: q.headers, body: partes.length ? Buffer.concat(partes) : undefined }), env);
    r.writeHead(resp.status, Object.fromEntries(resp.headers)); r.end(Buffer.from(await resp.arrayBuffer()));
  });
  srv.listen(0, "127.0.0.1", () => process.stdout.write("http://127.0.0.1:" + srv.address().port));
} else {
  const check = (ok, msg) => { if (!ok) { console.error("FALHOU: " + msg); process.exit(1); } };
  const chama = (metodo, topico, corpo, origem = ORIGIN) => worker.fetch(new Request("https://r/t/" + topico, { method: metodo, body: corpo, headers: { Origin: origem, "CF-Connecting-IP": "192.0.2.1" } }), env);
  const T = "a-00000001", agora = Date.now;
  check((await chama("GET", T)).status === 204, "tópico vazio");
  check((await chama("POST", T, "um")).status === 200 && Math.abs(objetos.get(T).alarme - agora() - 300000) < 5000, "guarda por 5 minutos");
  let r = await chama("GET", T);
  check(r.status === 200 && await r.text() === "um" && r.headers.get("Access-Control-Allow-Origin") === ORIGIN, "entrega");
  check((await chama("GET", T)).status === 204 && !objetos.get(T).dados.size && objetos.get(T).alarme === null, "apaga ao entregar");
  await chama("POST", T, "dois");
  Date.now = () => agora() + 301000;
  check((await chama("GET", T)).status === 204, "não entrega depois de 5 minutos");
  Date.now = agora;
  await chama("POST", T, "três"); await objetos.get(T).obj.alarm();
  check(!objetos.get(T).dados.size, "o alarme apaga a que ninguém buscou");
  check((await chama("POST", T, "x".repeat(4097))).status === 413 && (await chama("POST", T, "")).status === 413, "tamanho");
  check((await chama("POST", T, "x".repeat(4096))).status === 200, "4 KB cabem");
  check((await chama("POST", T, "x", "https://outro.example")).status === 403, "só a página do celular envia");
  check((await chama("GET", "CURTO")).status === 404 && (await chama("PUT", T, "x")).status === 405 && (await chama("OPTIONS", T)).status === 204, "outros caminhos");
  limitado = true;
  check((await chama("GET", T)).status === 429 && ips.at(-1) === "192.0.2.1", "limita por endereço de rede");
}
