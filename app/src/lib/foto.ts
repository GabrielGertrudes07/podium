// Foto de perfil: de onde vem (seletor, arrastar, colar, HEIC pelo macOS) e a geometria do recorte circular.
import type { ResultadoFoto } from "./config";

export interface Pos {
  x: number;
  y: number;
}

/** Escala em que a imagem cobre o quadro inteiro (o lado menor encosta no quadro). */
export function escalaBase(w: number, h: number, quadro: number): number {
  return quadro / Math.min(w, h);
}

/** Mantém a imagem cobrindo o quadro: o canto superior esquerdo fica entre (quadro − tamanho) e 0. */
export function limitar(p: Pos, w: number, h: number, escala: number, quadro: number): Pos {
  const minX = quadro - w * escala;
  const minY = quadro - h * escala;
  return { x: Math.min(0, Math.max(minX, p.x)), y: Math.min(0, Math.max(minY, p.y)) };
}

/** Posição que centraliza a imagem no quadro. */
export function centralizar(w: number, h: number, escala: number, quadro: number): Pos {
  return { x: (quadro - w * escala) / 2, y: (quadro - h * escala) / 2 };
}

/** Zoom em torno do centro do quadro: o ponto que está no centro continua no centro. */
export function zoomNoCentro(p: Pos, escalaAntes: number, escalaDepois: number, quadro: number): Pos {
  const c = quadro / 2;
  const k = escalaDepois / escalaAntes;
  return { x: c - (c - p.x) * k, y: c - (c - p.y) * k };
}

/** Pedaço da imagem original que aparece no quadro (para desenhar no canvas). */
export function areaFonte(p: Pos, escala: number, quadro: number): { sx: number; sy: number; lado: number } {
  return { sx: -p.x / escala, sy: -p.y / escala, lado: quadro / escala };
}

const HEIC = /\.(heic|heif)$/i;

function lerComoDataUrl(f: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result));
    r.onerror = () => reject(new Error("Não consegui ler o arquivo."));
    r.readAsDataURL(f);
  });
}

/** O navegador consegue mostrar esta imagem? */
export function decodifica(src: string): Promise<boolean> {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => resolve(img.naturalWidth > 0);
    img.onerror = () => resolve(false);
    img.src = src;
  });
}

/**
 * Arquivo (escolhido, arrastado do Fotos/Finder ou colado) → data URL que o navegador mostra.
 * HEIC (iPhone) e o que o navegador não decodifica passam pelo macOS quando o app roda na casca Electron.
 */
export async function arquivoParaFoto(f: File): Promise<ResultadoFoto> {
  const ponte = typeof window !== "undefined" ? window.podium : undefined;
  const ehHeic = HEIC.test(f.name) || f.type === "image/heic" || f.type === "image/heif";
  if (!ehHeic && f.type !== "" && !f.type.startsWith("image/")) return { ok: false, erro: "Escolha um arquivo de imagem." };
  if (!ehHeic) {
    const src = await lerComoDataUrl(f);
    if (await decodifica(src)) return { ok: true, dataUrl: src };
  }
  const caminho = ponte?.caminhoDoArquivo?.(f) ?? "";
  if (ponte?.lerFoto && caminho) return ponte.lerFoto(caminho);
  return { ok: false, erro: ehHeic ? "Fotos HEIC só abrem no app do Podium no Mac. Exporte como JPEG ou use o botão Escolher foto." : "Não consegui abrir essa imagem." };
}

/** Desenha o recorte circular (quadrado; o círculo é só a máscara na tela) em JPEG de `lado` px. */
export function exportarRecorte(img: HTMLImageElement, p: Pos, escala: number, quadro: number, lado = 320): string {
  const canvas = document.createElement("canvas");
  canvas.width = lado;
  canvas.height = lado;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("Não consegui processar a imagem.");
  const a = areaFonte(p, escala, quadro);
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(img, a.sx, a.sy, a.lado, a.lado, 0, 0, lado, lado);
  return canvas.toDataURL("image/jpeg", 0.88);
}
