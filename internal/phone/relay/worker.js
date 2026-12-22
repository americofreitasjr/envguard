// Retransmissor do EnvGuard (doc 06 §39.5). Fica na conta da própria
// pessoa: o celular deixa uma mensagem num tópico (POST) e o computador
// busca e apaga (GET); o mesmo vale no sentido contrário durante o
// pareamento. Só a página do EnvGuard pode enviar; cada mensagem expira em
// 5 minutos e tem no máximo 4 KB. Nada aqui aprova: o computador confere a
// assinatura do celular.
const ORIGIN = 'https://americofreitasjr.github.io';
const cors = { 'Access-Control-Allow-Origin': ORIGIN, 'Access-Control-Allow-Methods': 'GET, POST, OPTIONS', 'Access-Control-Allow-Headers': 'content-type', 'Cache-Control': 'no-store' };

export default {
  async fetch(req, env) {
    if (req.method === 'OPTIONS') return new Response(null, { status: 204, headers: cors });
    const m = new URL(req.url).pathname.match(/^\/t\/([a-z0-9-]{8,80})$/);
    if (!m) return new Response('não encontrado', { status: 404, headers: cors });
    const key = m[1];
    if (req.method === 'POST') {
      if (req.headers.get('Origin') !== ORIGIN) return new Response('origem recusada', { status: 403 });
      const body = await req.text();
      if (!body || body.length > 4096) return new Response('tamanho inválido', { status: 413, headers: cors });
      await env.RELAY.put(key, body, { expirationTtl: 300 });
      return new Response('ok', { headers: cors });
    }
    if (req.method === 'GET') {
      const v = await env.RELAY.get(key);
      if (v === null) return new Response(null, { status: 204, headers: cors });
      await env.RELAY.delete(key);
      return new Response(v, { headers: cors });
    }
    return new Response('método recusado', { status: 405, headers: cors });
  },
};
