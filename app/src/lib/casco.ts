// Casco do PWA (plano 09): versão do cache e lista de arquivos que o service worker guarda.
// Roda só no build (vite.config.ts chama estas funções); o app em si nunca importa este arquivo.
import { createHash } from "node:crypto";

export interface ArquivoDoCasco {
  /** Caminho relativo à pasta do build, com "/" (ex.: "assets/index-abc.js"). */
  nome: string;
  conteudo: Uint8Array | string;
}

/**
 * Versão do casco = hash do CONTEÚDO de todos os arquivos (menos o próprio sw.js), independente da ordem.
 * Mudou um byte do app, o nome do cache muda e o service worker novo apaga o velho: ninguém fica com casco antigo.
 */
export function versaoDoCasco(arquivos: ArquivoDoCasco[]): string {
  const h = createHash("sha256");
  for (const a of [...arquivos].filter((x) => x.nome !== "sw.js").sort((x, y) => (x.nome < y.nome ? -1 : x.nome > y.nome ? 1 : 0))) {
    h.update(`${a.nome}\0${typeof a.conteudo === "string" ? a.conteudo.length : a.conteudo.byteLength}\0`);
    h.update(a.conteudo);
    h.update("\0");
  }
  return h.digest("hex").slice(0, 16);
}

/** O que o service worker pré-carrega: a página, o manifesto, os ícones e os arquivos de assets (JS, CSS, fontes). Nada de API. */
export function arquivosDoCasco(nomes: string[]): string[] {
  const ok = (n: string) =>
    n === "index.html" ||
    n === "manifest.webmanifest" ||
    (n.startsWith("icons/") && n.endsWith(".png")) ||
    (n.startsWith("assets/") && !n.endsWith(".map"));
  const lista = nomes.filter(ok).sort();
  return ["./index.html", ...lista.filter((n) => n !== "index.html").map((n) => "./" + n)];
}

/** Troca os marcadores do sw.js. A lista vai como JSON dentro de aspas simples (nomes de arquivo do Vite não têm aspas). */
export function aplicarCasco(fonte: string, versao: string, arquivos: string[]): string {
  if (!fonte.includes("__CASCO_VERSAO__") || !fonte.includes("__CASCO_ARQUIVOS__")) throw new Error("sw.js sem os marcadores do casco");
  if (/['\\]/.test(JSON.stringify(arquivos))) throw new Error("nome de arquivo do casco com aspa ou barra invertida");
  return fonte.split("__CASCO_VERSAO__").join(versao).split("__CASCO_ARQUIVOS__").join(JSON.stringify(arquivos));
}
