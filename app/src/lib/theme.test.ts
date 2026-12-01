import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { ANSI_CLARO, applyTheme, hslToHex, nextTheme, terminalTheme } from "./theme";

const css = readFileSync(resolve(import.meta.dirname, "../styles/tokens.css"), "utf8");
const design = readFileSync(resolve(import.meta.dirname, "../../../DESIGN.md"), "utf8");

// Tabela de tokens do DESIGN.md: | nome | escuro | claro |
function designTokens() {
  const rows: Record<string, [string, string]> = {};
  for (const m of design.matchAll(/^\| ([a-z-]+)(?: \([^)]*\))? \| ([\d.]+ [\d.]+% [\d.]+%) \| ([\d.]+ [\d.]+% [\d.]+%) \|$/gm)) rows[m[1]] = [m[2], m[3]];
  return rows;
}

/** Bloco CSS do tema: `:root {…}` (escuro) ou `:root[data-theme="light"] {…}` (claro). */
function block(sel: string) {
  const i = css.indexOf(sel + " {");
  return css.slice(i, css.indexOf("}", i));
}
const val = (b: string, name: string) => new RegExp(`--${name}:\\s*([^;]+);`).exec(b)?.[1].trim();

describe("tokens do DESIGN.md", () => {
  const tokens = designTokens();
  it("a tabela do DESIGN.md foi lida (12 tokens)", () => {
    expect(Object.keys(tokens).sort()).toEqual(
      ["background", "border", "card", "done", "err", "idle", "muted", "primary", "run", "run-suave", "wait", "wait-text"].sort(),
    );
  });
  it.each(Object.entries(tokens))("%s bate com tokens.css nos dois temas", (name, [dark, light]) => {
    expect(val(block(":root"), name)).toBe(dark);
    expect(val(block(':root[data-theme="light"]'), name)).toBe(light);
  });
  it("o tema claro por prefers-color-scheme tem os mesmos valores do data-theme=light", () => {
    const media = css.slice(css.indexOf("@media (prefers-color-scheme: light)"), css.indexOf(':root[data-theme="light"] {'));
    for (const [name, [, light]] of Object.entries(tokens)) expect(val(media, name)).toBe(light);
  });
});

function lum(hsl: string) {
  const hex = hslToHex(hsl);
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
const contrast = (a: string, b: string) => {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
};

// Plano 86 (C): as colunas laterais e a barra lateral ficam sobre `background` (não mais sobre o cartão), e o card
// selecionado sobre `muted`: o texto precisa de 4,5:1 nas três superfícies, nos dois temas. Valores escritos à mão do DESIGN.md.
describe("contraste mínimo AA (4.5:1) dos textos sobre cartão, fundo e muted", () => {
  const dark = { background: "240 6% 4%", card: "240 5% 7%", surfaceMuted: "240 4% 12%", foreground: "240 5% 95%", muted: "240 4% 60%", run: "152 55% 52%", "run-suave": "152 28% 56%", "wait-text": "38 92% 60%", err: "0 80% 66%", done: "217 91% 66%", primary: "248 90% 76%" };
  const light = { background: "240 8% 96.5%", card: "0 0% 100%", surfaceMuted: "240 6% 94.5%", foreground: "240 10% 9%", muted: "240 5% 42%", run: "152 60% 30%", "run-suave": "152 38% 34%", "wait-text": "32 90% 32%", err: "0 70% 48%", done: "217 80% 46%", primary: "248 62% 56%" };
  for (const [nome, t] of [["escuro", dark], ["claro", light]] as const) {
    for (const fundo of ["card", "background", "surfaceMuted"] as const) {
      for (const k of ["foreground", "muted", "run", "run-suave", "wait-text", "err", "done", "primary"] as const) {
        it(`${nome}: ${k} sobre ${fundo}`, () => {
          expect(contrast(t[k], t[fundo])).toBeGreaterThanOrEqual(4.5);
        });
      }
    }
  }
  it("o verde suave do US$ do rodapé é mais fraco que o run (menos saturado) nos dois temas", () => {
    expect(Number.parseFloat(dark["run-suave"].split(" ")[1])).toBeLessThan(Number.parseFloat(dark.run.split(" ")[1]));
    expect(Number.parseFloat(light["run-suave"].split(" ")[1])).toBeLessThan(Number.parseFloat(light.run.split(" ")[1]));
  });
  it("texto sobre botão primário (primary-foreground sobre primary)", () => {
    expect(contrast("248 30% 10%", "248 90% 76%")).toBeGreaterThanOrEqual(4.5);
    expect(contrast("0 0% 100%", "248 62% 56%")).toBeGreaterThanOrEqual(4.5);
  });
});

describe("tema", () => {
  it("hslToHex converte com valor escrito à mão", () => {
    expect(hslToHex("0 0% 100%")).toBe("#ffffff");
    expect(hslToHex("0 0% 0%")).toBe("#000000");
    expect(hslToHex("0 100% 50%")).toBe("#ff0000");
  });
  it("escolha 'sistema' remove data-theme; escuro/claro fixam", () => {
    const el = document.createElement("html");
    applyTheme("claro", el);
    expect(el.getAttribute("data-theme")).toBe("light");
    applyTheme("escuro", el);
    expect(el.getAttribute("data-theme")).toBe("dark");
    applyTheme("sistema", el);
    expect(el.hasAttribute("data-theme")).toBe(false);
    expect([nextTheme("sistema"), nextTheme("escuro"), nextTheme("claro")]).toEqual(["escuro", "claro", "sistema"]);
  });
  it("o terminal usa o fundo do cartão de cada tema", () => {
    expect(terminalTheme("light").background).toBe("#ffffff");
    expect(terminalTheme("dark").background).toBe(hslToHex("240 5% 7%"));
  });
  it("tema claro: faixa do prompt do Claude Code (ansi white/brightBlack) legível, AA com o texto", () => {
    const t = terminalTheme("light");
    const lum = (hex: string) => {
      const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
      return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
    };
    const ratio = (a: string, b: string) => {
      const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
      return (x + 0.05) / (y + 0.05);
    };
    // light-ansi: faixa = white, texto = foreground escuro
    expect(ratio(t.white!, t.foreground!)).toBeGreaterThanOrEqual(4.5);
    // dark-ansi: faixa = brightBlack com texto branco; e brightBlack também segura leitura como texto sobre o fundo
    expect(ratio(t.brightBlack!, "#ffffff")).toBeGreaterThanOrEqual(4.5);
    expect(ratio(t.brightBlack!, t.background!)).toBeGreaterThanOrEqual(4.5);
    // a faixa não é preta: luminância bem acima da do preto
    expect(lum(t.white!)).toBeGreaterThan(0.7);
    expect(t.black).toBe(ANSI_CLARO.black);
  });
  it("tema escuro não ganha paleta ANSI própria (inalterado)", () => {
    const t = terminalTheme("dark");
    expect(t.white).toBeUndefined();
    expect(t.brightBlack).toBeUndefined();
  });
});
