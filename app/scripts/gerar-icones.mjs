// Gera os ícones do PWA (public/icons/*.png) sem dependência: três degraus de pódio sobre o fundo do tema escuro.
// Uso: node scripts/gerar-icones.mjs   (os PNGs ficam no repositório; rode de novo só se mudar o desenho)
import { deflateSync } from "node:zlib";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const SS = 4; // supersampling para borda suave
const FUNDO = [11, 11, 14, 255]; // hsl(240 10% 5%), o --background escuro
const COR = [146, 150, 250, 255]; // hsl(236 92% 74%), o --primary escuro

/** Retângulo arredondado dentro de [0,1]²: x0,y0,x1,y1,raio. */
function dentro(px, py, [x0, y0, x1, y1, r]) {
  if (px < x0 || px > x1 || py < y0 || py > y1) return false;
  const cx = px < x0 + r ? x0 + r : px > x1 - r ? x1 - r : px;
  const cy = py < y0 + r ? y0 + r : py > y1 - r ? y1 - r : py;
  return (px - cx) ** 2 + (py - cy) ** 2 <= r * r;
}

/** Degraus: 2º (esquerda, médio), 1º (centro, alto), 3º (direita, baixo); `margem` = zona segura (maskable usa 0.2). */
function degraus(margem) {
  const area = 1 - 2 * margem;
  const larg = area / 3.4;
  const gap = (area - 3 * larg) / 2;
  const base = 1 - margem - area * 0.08;
  const alturas = [0.5, 0.78, 0.36];
  return alturas.map((h, i) => {
    const x0 = margem + i * (larg + gap);
    return [x0, base - area * h, x0 + larg, base, larg * 0.22];
  });
}

function desenha(tam, { maskable }) {
  const cantos = maskable ? null : [0, 0, 1, 1, 0.22];
  const bars = degraus(maskable ? 0.2 : 0.17);
  const buf = Buffer.alloc(tam * tam * 4);
  for (let y = 0; y < tam; y++) {
    for (let x = 0; x < tam; x++) {
      let r = 0, g = 0, b = 0, a = 0;
      for (let sy = 0; sy < SS; sy++) {
        for (let sx = 0; sx < SS; sx++) {
          const px = (x + (sx + 0.5) / SS) / tam;
          const py = (y + (sy + 0.5) / SS) / tam;
          let c = null;
          if (!cantos || dentro(px, py, cantos)) c = bars.some((q) => dentro(px, py, q)) ? COR : FUNDO;
          if (c) {
            r += c[0]; g += c[1]; b += c[2]; a += c[3];
          }
        }
      }
      const n = SS * SS;
      const o = (y * tam + x) * 4;
      const al = a / n;
      buf[o] = al ? Math.round((r / n) * (255 / al)) : 0;
      buf[o + 1] = al ? Math.round((g / n) * (255 / al)) : 0;
      buf[o + 2] = al ? Math.round((b / n) * (255 / al)) : 0;
      buf[o + 3] = Math.round(al);
    }
  }
  return buf;
}

const CRC = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();
const crc32 = (b) => {
  let c = 0xffffffff;
  for (const x of b) c = CRC[(c ^ x) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
};
function chunk(tipo, dados) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(dados.length);
  const corpo = Buffer.concat([Buffer.from(tipo, "ascii"), dados]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(corpo));
  return Buffer.concat([len, corpo, crc]);
}
function png(tam, rgba) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(tam, 0);
  ihdr.writeUInt32BE(tam, 4);
  ihdr[8] = 8; // 8 bits
  ihdr[9] = 6; // RGBA
  const linhas = Buffer.alloc(tam * (tam * 4 + 1));
  for (let y = 0; y < tam; y++) {
    linhas[y * (tam * 4 + 1)] = 0;
    rgba.copy(linhas, y * (tam * 4 + 1) + 1, y * tam * 4, (y + 1) * tam * 4);
  }
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", ihdr), chunk("IDAT", deflateSync(linhas, { level: 9 })), chunk("IEND", Buffer.alloc(0))]);
}

const out = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "icons");
mkdirSync(out, { recursive: true });
for (const [nome, tam, maskable] of [
  ["icon-192.png", 192, false],
  ["icon-512.png", 512, false],
  ["icon-maskable-512.png", 512, true],
  ["apple-touch-icon.png", 180, true],
]) {
  writeFileSync(join(out, nome), png(tam, desenha(tam, { maskable })));
  console.log("gerado", nome);
}
