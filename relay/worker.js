// Retransmissor do EnvGuard (doc 06 §49): leva a resposta do celular ao
// computador, e o pedido no sentido contrário. Quem envia deixa uma mensagem
// num tópico (POST /t/<tópico>) e quem espera busca (GET), o que a apaga.
// As mensagens chegam cifradas: aqui não há chave, nada é lido, registrado ou
// aprovado. Cada uma dura até 5 minutos e tem até 4 KB.
//
// É o mesmo código do retransmissor do EnvGuard e do de quem usa o seu:
// docs/retransmissor.md.
const ORIGIN = 'https://americofreitasjr.github.io';
const VIDA = 5 * 60 * 1000;
const MAXIMO = 4096;
const cors = { 'Access-Control-Allow-Origin': ORIGIN, 'Access-Control-Allow-Methods': 'GET, POST, OPTIONS', 'Access-Control-Allow-Headers': 'content-type', 'Cache-Control': 'no-store' };
const responder = (corpo, status) => new Response(corpo, { status, headers: cors });

export default {
  async fetch(req, env) {
    if (req.method === 'OPTIONS') return responder(null, 204);
    const m = new URL(req.url).pathname.match(/^\/t\/([a-z0-9-]{8,80})$/);
    if (!m) return responder('não encontrado', 404);
    if (req.method !== 'GET' && req.method !== 'POST') return responder('método recusado', 405);
    if (req.method === 'POST' && req.headers.get('Origin') !== ORIGIN) return responder('origem recusada', 403);
    if (env.LIMITE) {
      const { success } = await env.LIMITE.limit({ key: req.headers.get('CF-Connecting-IP') || 'sem-ip' });
      if (!success) return responder('chamadas demais', 429);
    }
    const topico = env.TOPICOS.get(env.TOPICOS.idFromName(m[1]));
    if (req.method === 'GET') return topico.fetch('https://topico/');
    if (Number(req.headers.get('Content-Length')) > MAXIMO) return responder('tamanho inválido', 413);
    const corpo = await req.text();
    if (!corpo || corpo.length > MAXIMO) return responder('tamanho inválido', 413);
    return topico.fetch('https://topico/', { method: 'POST', body: corpo });
  },
};

// Topico guarda a mensagem de um tópico, uma por vez. O alarme apaga a que
// ninguém buscou.
export class Topico {
  constructor(ctx) { this.guarda = ctx.storage; }

  async fetch(req) {
    if (req.method === 'POST') {
      const ate = Date.now() + VIDA;
      await this.guarda.put('mensagem', { corpo: await req.text(), ate });
      await this.guarda.setAlarm(ate);
      return responder('ok', 200);
    }
    const m = await this.guarda.get('mensagem');
    if (!m) return responder(null, 204);
    await this.apagar();
    return m.ate > Date.now() ? responder(m.corpo, 200) : responder(null, 204);
  }

  async alarm() { await this.apagar(); }

  async apagar() {
    await this.guarda.deleteAlarm();
    await this.guarda.deleteAll();
  }
}
