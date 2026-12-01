/* Service worker do Podium (plano 09).
 * Só guarda o CASCO do app (HTML, JS, CSS, ícones). Nunca toca em /v1/*, /healthz nem em nada com Authorization:
 * sessão, fila, custo e saída de terminal não ficam em cache de ninguém.
 * Os marcadores abaixo são trocados no build (app/build/casco.ts): sem build o arquivo ainda funciona (casco vazio).
 */
const CASCO_VERSAO = "__CASCO_VERSAO__";
const CASCO_ARQUIVOS = (() => {
  try {
    const v = JSON.parse('__CASCO_ARQUIVOS__');
    return Array.isArray(v) ? v : [];
  } catch {
    return []; // arquivo sem build (marcador não trocado): sem casco, o app só usa a rede
  }
})();
const PREFIXO = "podium-casco-";
const CACHE = PREFIXO + CASCO_VERSAO;

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE)
      .then((c) => c.addAll(CASCO_ARQUIVOS.map((a) => new Request(a, { cache: "reload", credentials: "omit" }))))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((nomes) => Promise.all(nomes.filter((n) => n.startsWith(PREFIXO) && n !== CACHE).map((n) => caches.delete(n))))
      .then(() => self.clients.claim()),
  );
});

/** Só GET do mesmo site, fora da API. Tudo o mais passa direto para a rede (o navegador faz o normal). */
function ehCasco(req) {
  if (req.method !== "GET" || req.headers.has("Authorization")) return false;
  const u = new URL(req.url);
  if (u.origin !== self.location.origin) return false;
  if (u.pathname === "/healthz" || u.pathname === "/v1" || u.pathname.startsWith("/v1/")) return false;
  return true;
}

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (!ehCasco(req)) return;
  if (req.mode === "navigate") {
    // Página: rede primeiro (traz a CSP e a versão novas); sem rede, o casco guardado abre e o app mostra "sem conexão".
    event.respondWith(
      fetch(req).catch(() => caches.open(CACHE).then((c) => c.match(new Request(CASCO_ARQUIVOS[0] || "./index.html"))).then((r) => r || Response.error())),
    );
    return;
  }
  // Arquivo do casco: o do cache primeiro (nomes com hash do conteúdo); o que não está na lista não é guardado.
  event.respondWith(
    caches.open(CACHE).then((c) => c.match(req).then((r) => r || fetch(req))),
  );
});

/** O corpo do push é um JSON de poucas chaves de TEXTO FIXO que o daemon manda; aqui se confere de novo antes de mostrar. */
function lerAviso(event) {
  let d = {};
  try {
    d = event.data ? event.data.json() : {};
  } catch {
    d = {};
  }
  const texto = (v, padrao) => (typeof v === "string" && v.trim() ? v.trim().slice(0, 80) : padrao);
  const url = typeof d.url === "string" && d.url.startsWith("/") && !d.url.startsWith("//") && !d.url.includes("\\") ? d.url : "/";
  // Plano 105: item de fila de risco baixo/médio traz botões e um token de ação de uso único (vale só para aquele item).
  const id = typeof d.queue_id === "string" && /^[A-Za-z0-9_-]{1,64}$/.test(d.queue_id) ? d.queue_id : "";
  const token = typeof d.token === "string" && /^[A-Za-z0-9_-]{8,128}$/.test(d.token) ? d.token : "";
  const botoes = { aprovar: "Aprovar", recusar: "Recusar" };
  const acoes =
    id && token && Array.isArray(d.actions)
      ? d.actions.filter((a) => a && typeof a.action === "string" && Object.prototype.hasOwnProperty.call(botoes, a.action)).map((a) => ({ action: a.action, title: botoes[a.action] }))
      : [];
  return { titulo: texto(d.titulo, "Podium"), corpo: texto(d.corpo, "Tem novidade no Podium"), url, id: acoes.length ? id : "", token: acoes.length ? token : "", acoes };
}

self.addEventListener("push", (event) => {
  const a = lerAviso(event);
  event.waitUntil(
    self.registration.showNotification(a.titulo, {
      body: a.corpo,
      icon: "icons/icon-192.png",
      badge: "icons/icon-192.png",
      tag: "podium",
      renotify: true,
      actions: a.acoes,
      data: { url: a.url, queue_id: a.id, token: a.token },
    }),
  );
});

/** Abre (ou foca) o app na URL do aviso. */
function abrirApp(d) {
  const alvo = new URL(d && typeof d.url === "string" && d.url.startsWith("/") && !d.url.startsWith("//") ? d.url : "/", self.location.origin).href;
  return (
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((janelas) => {
      for (const j of janelas) {
        if (new URL(j.url).origin === self.location.origin && "focus" in j) {
          if ("navigate" in j && alvo !== j.url) return j.focus().then((c) => (c && "navigate" in c ? c.navigate(alvo) : c));
          return j.focus();
        }
      }
      return self.clients.openWindow(alvo);
    })
  );
}

/** Aprovar/Recusar direto do aviso: POST com o token de ação (o SW não tem a credencial do dispositivo). Só diz "Aprovado" ou
 * "Recusado" quando a resposta é 2xx com `status` `aprovado`/`negado` (decisão aplicada, plano 57). Qualquer outro caso
 * (409 `nao_decidido`, 403 token gasto/vencido/risco alto, 4xx/5xx, item `pendente`) avisa que não deu para decidir e
 * abre o app no item; falha de rede só abre o app. */
function decidirDoAviso(acao, d) {
  const id = d && typeof d.queue_id === "string" ? d.queue_id : "";
  const token = d && typeof d.token === "string" ? d.token : "";
  if (!id || !token || !/^[A-Za-z0-9_-]{1,64}$/.test(id)) return abrirApp(d);
  const aviso = (texto) => self.registration.showNotification("Podium", { body: texto, icon: "icons/icon-192.png", badge: "icons/icon-192.png", tag: "podium-decisao" });
  const naoDeu = () => aviso("Não deu para decidir daqui: abra o Podium").then(() => abrirApp(d));
  return fetch(new URL("/v1/queue/" + id + "/push-action", self.location.origin).href, {
    method: "POST",
    credentials: "omit",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token, decision: acao === "aprovar" ? "aprovar" : "negar" }),
  }).then(
    (r) =>
      r.ok
        ? r
            .json()
            .catch(() => ({}))
            .then((item) => {
              const st = item && item.status;
              // o status tem de bater com o botão tocado (plano 57b): "aprovado" ao tocar Recusar não vira confirmação
              if (st === (acao === "aprovar" ? "aprovado" : "negado")) return aviso(st === "negado" ? "Recusado" : "Aprovado");
              return naoDeu();
            })
        : naoDeu(),
    () => abrirApp(d),
  );
}

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const d = event.notification.data;
  const acao = event.action;
  event.waitUntil(acao === "aprovar" || acao === "recusar" ? decidirDoAviso(acao, d) : abrirApp(d));
});
