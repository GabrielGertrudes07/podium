// Plano 179: marcas (seta, círculo, retângulo, texto) desenhadas sobre o print antes de anexar. Coordenadas sempre em
// pixels da imagem original; a tela só escala. Sem dependência: canvas 2D.
import { LADO_FOTO_CELULAR, LIMITE_FOTO_CELULAR, prepararFotoCelular } from "@/lib/chat/compositor";

export type Ferramenta = "seta" | "circulo" | "retangulo" | "texto";
export interface Marca {
  tipo: Ferramenta;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  texto?: string;
}

const NOME: Record<Ferramenta, string> = { seta: "seta", circulo: "círculo", retangulo: "retângulo", texto: "texto" };
export const COR_MARCA = "#e5322d";

/** Legenda automática anexada ao texto da mensagem: "2 marcas: círculo em 640×210; seta de 10×20 até 300×80". */
export function legendaDasMarcas(marcas: Marca[]): string {
  if (marcas.length === 0) return "";
  const r = Math.round;
  const itens = marcas.map((m) => {
    if (m.tipo === "seta") return `seta de ${r(m.x1)}×${r(m.y1)} até ${r(m.x2)}×${r(m.y2)}`;
    if (m.tipo === "texto") return `texto "${m.texto ?? ""}" em ${r(m.x1)}×${r(m.y1)}`;
    return `${NOME[m.tipo]} em ${r((m.x1 + m.x2) / 2)}×${r((m.y1 + m.y2) / 2)}`;
  });
  return `${marcas.length} ${marcas.length === 1 ? "marca" : "marcas"}: ${itens.join("; ")}`;
}

/** Desenha as marcas num contexto; `k` = espessura base em px do contexto (cresce com a imagem). */
export function desenharMarcas(ctx: CanvasRenderingContext2D, marcas: Marca[], k: number) {
  ctx.strokeStyle = COR_MARCA;
  ctx.fillStyle = COR_MARCA;
  ctx.lineWidth = k;
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  for (const m of marcas) {
    ctx.beginPath();
    if (m.tipo === "retangulo") ctx.strokeRect(Math.min(m.x1, m.x2), Math.min(m.y1, m.y2), Math.abs(m.x2 - m.x1), Math.abs(m.y2 - m.y1));
    else if (m.tipo === "circulo") {
      ctx.ellipse((m.x1 + m.x2) / 2, (m.y1 + m.y2) / 2, Math.max(1, Math.abs(m.x2 - m.x1) / 2), Math.max(1, Math.abs(m.y2 - m.y1) / 2), 0, 0, Math.PI * 2);
      ctx.stroke();
    } else if (m.tipo === "seta") {
      const a = Math.atan2(m.y2 - m.y1, m.x2 - m.x1);
      const c = k * 5;
      ctx.moveTo(m.x1, m.y1);
      ctx.lineTo(m.x2, m.y2);
      ctx.moveTo(m.x2 - c * Math.cos(a - 0.45), m.y2 - c * Math.sin(a - 0.45));
      ctx.lineTo(m.x2, m.y2);
      ctx.lineTo(m.x2 - c * Math.cos(a + 0.45), m.y2 - c * Math.sin(a + 0.45));
      ctx.stroke();
    } else {
      ctx.font = `600 ${k * 6}px sans-serif`;
      ctx.textBaseline = "top";
      ctx.fillText(m.texto ?? "", m.x1, m.y1);
    }
  }
}

/** Espessura da marca para uma imagem de lado maior `lado` (visível em print grande e pequeno). */
export const espessura = (lado: number) => Math.max(3, Math.round(lado / 220));

/**
 * Grava as marcas nos pixels e devolve um File PNG. Imagem grande (>2000 px de lado) já sai reduzida; se o PNG ficar acima do
 * limite de foto, passa por `prepararFotoCelular` (o mesmo caminho do #269: JPEG, lado até 2000), então cabe no bloco de 5 MB.
 */
export async function exportarMarcado(img: CanvasImageSource & { naturalWidth?: number; naturalHeight?: number }, marcas: Marca[], nome: string): Promise<File> {
  const w0 = (img as HTMLImageElement).naturalWidth || (img as ImageBitmap).width;
  const h0 = (img as HTMLImageElement).naturalHeight || (img as ImageBitmap).height;
  const e = Math.min(1, LADO_FOTO_CELULAR / Math.max(w0, h0));
  const c = document.createElement("canvas");
  c.width = Math.max(1, Math.round(w0 * e));
  c.height = Math.max(1, Math.round(h0 * e));
  const ctx = c.getContext("2d");
  if (!ctx) throw new Error("o navegador não oferece canvas");
  ctx.drawImage(img, 0, 0, c.width, c.height);
  ctx.save();
  ctx.scale(e, e);
  desenharMarcas(ctx, marcas, espessura(Math.max(w0, h0)));
  ctx.restore();
  const blob = await new Promise<Blob | null>((ok) => c.toBlob(ok, "image/png"));
  if (!blob) throw new Error("não consegui gerar a imagem marcada");
  const arq = new File([blob], nome.replace(/\.[^.]+$/, "") + "-marcado.png", { type: "image/png" });
  return arq.size > LIMITE_FOTO_CELULAR ? prepararFotoCelular(arq) : arq;
}
