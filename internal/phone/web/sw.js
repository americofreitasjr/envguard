// Service worker do app do EnvGuard no celular (doc 06 §39.5).
// Recebe o aviso do pedido (Web Push, cifrado para este celular), guarda o
// pedido para o app ler quando abrir (o iPhone abre o app pela tela inicial
// e ignora o endereço do aviso; S13) e mostra a notificação. Nada aqui
// aprova: aprovar exige a passkey, no app.
"use strict";
const CACHE = "envguard-pedidos";

self.addEventListener("install", (e) => { e.waitUntil(self.skipWaiting()); });
self.addEventListener("activate", (e) => { e.waitUntil(self.clients.claim()); });

function valid(p) {
  return p && p.v === 1 && typeof p.t === "string" && /^[a-z0-9-]{8,80}$/.test(p.t) &&
    typeof p.r === "string" && p.r.indexOf("https://") === 0 && typeof p.ch === "string" &&
    Array.isArray(p.k) && typeof p.x === "number";
}

self.addEventListener("push", (e) => {
  let p = null;
  try { p = e.data ? e.data.json() : null; } catch (_) { p = null; }
  if (!valid(p)) return;
  const cmd = p.m ? " · " + (p.m.length > 80 ? p.m.slice(0, 80) + "…" : p.m) : "";
  const body = (p.o || "Liberar os segredos?") + " " + (p.p || "") + cmd + (p.c ? " · " + p.c : "");
  e.waitUntil((async () => {
    const c = await caches.open(CACHE);
    await c.put(new Request("pedido/" + p.t), new Response(JSON.stringify(p), { headers: { "content-type": "application/json" } }));
    const open = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    open.forEach((w) => w.postMessage({ pedido: true }));
    await self.registration.showNotification("EnvGuard", { body: body, tag: p.t, icon: "icone-512.png", requireInteraction: true });
  })());
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  e.waitUntil((async () => {
    const open = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    // Uma janela antiga pode não aceitar o foco: aí o app abre de novo.
    for (const w of open) {
      w.postMessage({ pedido: true });
      try { if (await w.focus()) return; } catch (_) { /* tenta a próxima */ }
    }
    return self.clients.openWindow("./");
  })());
});
