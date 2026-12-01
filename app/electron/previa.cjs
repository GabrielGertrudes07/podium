// Plano 67d: prévia de artifact HTML servida por um protocolo próprio (podium-previa://), com a CSP DELA e não a do app.
// Motivo (provado no e2e com a "sonda"): um iframe `srcdoc` herda o CSP do documento que o contém (`script-src 'self'` do app),
// o que bloqueia todo script da prévia. Um documento de protocolo próprio tem a sua política, e o CSP do app não é afrouxado
// (só ganha `frame-src podium-previa:`). Puro: sem Electron aqui, para testar.

const ESQUEMA = "podium-previa";

const CDNS_SCRIPT = ["https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net", "https://unpkg.com", "https://cdn.tailwindcss.com"];
const CDNS_ESTILO = ["https://fonts.googleapis.com", "https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net"];
const CDNS_FONTE = ["https://fonts.gstatic.com", "https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net"];

/** Igual a CSP_ARTIFACT de src/lib/artifacts/srcdoc.ts (um teste confere). */
const CSP_ARTIFACT = [
  "default-src 'none'",
  `script-src 'unsafe-inline' ${CDNS_SCRIPT.join(" ")}`,
  `style-src 'unsafe-inline' ${CDNS_ESTILO.join(" ")}`,
  `font-src data: ${CDNS_FONTE.join(" ")}`,
  "img-src data: blob:",
  "media-src data: blob:",
  "connect-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
  "frame-src 'none'",
  "object-src 'none'",
].join("; ");

const RE_SESSAO = /^[A-Za-z0-9-]{1,64}$/;
const RE_ARTIFACT = /^art_[0-9a-f]{12}$/;

/**
 * Lê podium-previa://<sessao>/<artifact>?path=<abs>[&v=N]. Só aceita o formato exato: o resto (outro esquema, id fora do padrão,
 * caminho sem valor ou enorme, versão que não é inteiro) volta null. Quem valida o CAMINHO de verdade é o daemon.
 * @returns {{sessionId: string, artifactId: string, path: string, versao: number | null} | null}
 */
function lerUrlDaPrevia(url) {
  let u;
  try {
    u = new URL(url);
  } catch {
    return null;
  }
  if (u.protocol !== `${ESQUEMA}:` || u.username || u.password) return null;
  const sessionId = u.hostname; // o navegador entrega em minúsculas; o id de sessão do Podium é uuid minúsculo
  const partes = u.pathname.split("/").filter(Boolean);
  if (!RE_SESSAO.test(sessionId) || partes.length !== 1 || !RE_ARTIFACT.test(partes[0])) return null;
  const path = u.searchParams.get("path") ?? "";
  if (!path || path.length > 4096 || path.includes("\0")) return null;
  let versao = null;
  const v = u.searchParams.get("v");
  if (v !== null) {
    if (!/^[0-9]{1,9}$/.test(v) || Number(v) < 1) return null;
    versao = Number(v);
  }
  return { sessionId, artifactId: partes[0], path, versao };
}

/** Endereço da rota do daemon para o que foi pedido (o token é do processo principal, nunca da URL). */
function urlDoDaemon(addr, p) {
  const qs = new URLSearchParams({ path: p.path });
  if (p.versao) qs.set("v", String(p.versao));
  return `${String(addr).replace(/\/+$/, "")}/v1/sessions/${encodeURIComponent(p.sessionId)}/artifacts/${encodeURIComponent(p.artifactId)}?${qs}`;
}

/** Cabeçalhos da resposta da prévia: a CSP própria, nada de cache, nada de sniffing e só o tipo html. */
function cabecalhosDaPrevia() {
  return {
    "Content-Type": "text/html; charset=utf-8",
    // `sandbox allow-scripts` no cabeçalho: mesmo que o documento um dia seja carregado FORA do iframe, a origem continua opaca.
    "Content-Security-Policy": `${CSP_ARTIFACT}; sandbox allow-scripts`,
    "X-Content-Type-Options": "nosniff",
    "Cache-Control": "no-store",
    "Referrer-Policy": "no-referrer",
  };
}

module.exports = { ESQUEMA, CSP_ARTIFACT, lerUrlDaPrevia, urlDoDaemon, cabecalhosDaPrevia };
