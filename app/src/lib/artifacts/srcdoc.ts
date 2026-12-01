// Documento do iframe isolado dos artifacts (plano 67d, Q4): `srcdoc` + <meta> de CSP, sem `allow-same-origin` (origem opaca:
// não lê o token, o localStorage, os cookies nem a API do app). O CSP é a segunda trava: sem rede (connect-src 'none'), sem
// formulário, sem <base>, sem iframe/objeto, imagens só embutidas e script/estilo só em linha ou de CDNs conhecidas.

const CDNS_SCRIPT = ["https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net", "https://unpkg.com", "https://cdn.tailwindcss.com"];
const CDNS_ESTILO = ["https://fonts.googleapis.com", "https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net"];
const CDNS_FONTE = ["https://fonts.gstatic.com", "https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net"];

export const CSP_ARTIFACT = [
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

/** Atributos do iframe: só scripts. Nada de same-origin, popups, navegação do topo, formulários ou download. */
export const SANDBOX_ARTIFACT = "allow-scripts";

const META_CSP = `<meta http-equiv="Content-Security-Policy" content="${CSP_ARTIFACT}">`;
// Qualquer <meta http-equiv=...> do artifact sai (refresh navega sozinho; o valor pode vir com entidades HTML, então não se
// olha o valor) e <base> também (mudaria os endereços relativos).
const RE_HTTP_EQUIV = /<meta\b[^>]*\bhttp-equiv\b[^>]*>/gi;
const RE_BASE = /<base\b[^>]*>/gi;

/**
 * O documento SEMPRE começa por `<!doctype html>` + a meta de CSP, antes de qualquer byte do artifact: não há como o conteúdo
 * (comentário malformado como `<!-->`, doctype falso, texto) empurrar a meta para depois de um script. O doctype do artifact,
 * se houver, vem depois e o parser o ignora.
 */
export function comCsp(html: string): string {
  return "<!doctype html>" + META_CSP + html.replace(RE_HTTP_EQUIV, "").replace(RE_BASE, "");
}

/** SVG vai dentro de uma página mínima (o prólogo <?xml ...?> não pode ficar no meio de um HTML). */
export function srcdocDeSvg(svg: string): string {
  const corpo = svg.replace(/^\s*<\?xml[^>]*\?>/i, "");
  return comCsp(`<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;background:transparent}svg{max-width:100%;height:auto;display:block}</style></head><body>${corpo}</body></html>`);
}

/** srcdoc de um artifact html ou svg. */
export function montarSrcdoc(tipo: "html" | "svg", conteudo: string): string {
  return tipo === "svg" ? srcdocDeSvg(conteudo) : comCsp(conteudo);
}

const escAttr = (t: string) => t.replace(/&/g, "&amp;").replace(/"/g, "&quot;");
const escTexto = (t: string) => t.replace(/&/g, "&amp;").replace(/</g, "&lt;");

/**
 * Página para abrir no navegador padrão ("Abrir no navegador"): fora do app não há sandbox nem CSP do app, então o artifact
 * continua DENTRO de um iframe sandbox (sem same-origin) com a CSP no documento, igual ao que aparece no painel. A página de
 * fora não tem script nenhum. Sem isso, um arquivo .html aberto como file:// teria rede, navegação e o que mais quisesse.
 */
export function paginaParaNavegador(tipo: "html" | "svg", conteudo: string, titulo: string): string {
  return (
    `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><title>${escTexto(titulo)}</title>` +
    `<style>html,body{margin:0;height:100%;background:#fff}iframe{border:0;width:100%;height:100%}</style></head><body>` +
    `<iframe sandbox="${SANDBOX_ARTIFACT}" referrerpolicy="no-referrer" title="${escAttr(titulo)}" srcdoc="${escAttr(montarSrcdoc(tipo, conteudo))}"></iframe></body></html>`
  );
}
