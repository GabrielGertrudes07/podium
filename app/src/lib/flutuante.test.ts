import { describe, expect, it } from "vitest";
import { ajustarPopover, alturaDoSubmenu, areaDaJanela, areaVisivel, ladoDoSubmenu } from "./flutuante";

const caixa = (left: number, top: number, w: number, h: number) => ({ left, top, right: left + w, bottom: top + h });
const J600 = areaDaJanela(600, 800);

describe("ajustarPopover (plano 274)", () => {
  it("botão colado na esquerda com painel alinhado à direita: empurra o painel para dentro da janela (margem 8)", () => {
    const r = ajustarPopover(caixa(0, 700, 120, 32), { largura: 300, altura: 200 }, J600, { alinhar: "fim", preferir: "acima" });
    expect(r.dx).toBe(188); // natural: 120-300 = -180; vai para 8
  });
  it("botão colado na direita com painel alinhado ao início: puxa para a esquerda", () => {
    const r = ajustarPopover(caixa(520, 700, 80, 32), { largura: 300, altura: 200 }, J600, { alinhar: "inicio", preferir: "acima" });
    expect(r.dx).toBe(-228); // natural: 520..820; limite direito 592-300 = 292
  });
  it("cabe: não mexe", () => {
    const r = ajustarPopover(caixa(300, 700, 100, 32), { largura: 300, altura: 200 }, J600, { alinhar: "fim", preferir: "acima" });
    expect(r).toEqual({ dx: 0, vertical: "acima", alturaMax: 700 - 8 - 8, rolagem: false });
  });
  it("sem espaço acima e mais espaço abaixo: vira para baixo", () => {
    const r = ajustarPopover(caixa(100, 40, 100, 32), { largura: 300, altura: 300 }, J600, { alinhar: "inicio", preferir: "acima" });
    expect(r.vertical).toBe("abaixo");
    expect(r.alturaMax).toBe(800 - 72 - 16);
  });
  it("não cabe nem acima nem abaixo: fica no melhor lado e rola (rolagem=true)", () => {
    const r = ajustarPopover(caixa(100, 300, 100, 32), { largura: 300, altura: 900 }, areaDaJanela(600, 600), { alinhar: "inicio", preferir: "acima" });
    expect(r.rolagem).toBe(true);
    expect(r.alturaMax).toBeGreaterThanOrEqual(120);
  });
  it("janela mais estreita que o painel: encosta na margem esquerda, sem deslocamento absurdo", () => {
    const r = ajustarPopover(caixa(200, 700, 100, 32), { largura: 300, altura: 100 }, areaDaJanela(280, 800), { alinhar: "fim", preferir: "acima" });
    expect(r.dx).toBe(-28); // largura efetiva 264; natural 300-264 = 36, vai para 8
  });
});

describe("ladoDoSubmenu (plano 274)", () => {
  it("print do dono: janela de 600 com o painel em 100..400: nem esquerda nem direita cabe -> empilhado", () => {
    expect(ladoDoSubmenu(caixa(100, 400, 300, 300), 260, J600, { preferir: "esquerda" })).toBe("empilhado");
  });
  it("prefere a esquerda quando cabe", () => {
    expect(ladoDoSubmenu(caixa(700, 400, 300, 300), 260, areaDaJanela(1280, 800), { preferir: "esquerda" })).toBe("esquerda");
  });
  it("sem espaço à esquerda mas com à direita: flip para a direita", () => {
    expect(ladoDoSubmenu(caixa(8, 400, 300, 300), 260, J600, { preferir: "esquerda" })).toBe("direita");
  });
  it("limite exato: gap 8 + margem 8 contam (1 px a menos já não cabe)", () => {
    expect(ladoDoSubmenu(caixa(276, 0, 100, 10), 260, J600, { preferir: "esquerda" })).toBe("esquerda");
    expect(ladoDoSubmenu(caixa(275, 0, 100, 10), 260, J600, { preferir: "esquerda" })).toBe("empilhado");
  });
});

describe("área visível: contêiner que recorta (print do dono: submenu cortado pela coluna do chat, não pela janela)", () => {
  it("o painel em 460..760 numa janela de 900 cabe à esquerda na janela, mas a coluna do chat começa em 308: não cabe -> empilhado", () => {
    const janela = areaDaJanela(900, 800);
    const coluna = { ...janela, left: 308 };
    expect(ladoDoSubmenu(caixa(462, 500, 298, 200), 260, janela, { preferir: "esquerda" })).toBe("esquerda"); // só a janela: parecia caber
    expect(ladoDoSubmenu(caixa(462, 500, 298, 200), 260, coluna, { preferir: "esquerda" })).toBe("empilhado");
  });
  it("ajustarPopover respeita o recorte lateral", () => {
    const r = ajustarPopover(caixa(320, 700, 100, 32), { largura: 300, altura: 100 }, { left: 308, top: 0, right: 900, bottom: 800 }, { alinhar: "fim", preferir: "acima" });
    expect(r.dx).toBe(8 + 308 - (420 - 300)); // natural 120 -> 316
  });
  it("areaVisivel corta a janela pelos ancestrais com overflow", () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 900 });
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 800 });
    document.body.innerHTML = '<div id="coluna" style="overflow:hidden"><div id="meio"><div id="painel"></div></div></div>';
    const r = { left: 308, top: 40, right: 900, bottom: 760, width: 592, height: 720, x: 308, y: 40, toJSON: () => ({}) } as DOMRect;
    document.getElementById("coluna")!.getBoundingClientRect = () => r;
    expect(areaVisivel(document.getElementById("painel")!)).toEqual({ left: 308, top: 40, right: 900, bottom: 760 });
    expect(areaVisivel(document.getElementById("coluna")!)).toEqual({ left: 0, top: 0, right: 900, bottom: 800 }); // o próprio contêiner não conta
  });
});

describe("alturaDoSubmenu", () => {
  it("limita pelo topo da janela e respeita o teto", () => {
    expect(alturaDoSubmenu(900, 384)).toBe(384);
    expect(alturaDoSubmenu(300, 384)).toBe(292);
    expect(alturaDoSubmenu(40, 384)).toBe(120);
    expect(alturaDoSubmenu(500, 384, 200)).toBe(292);
  });
});
