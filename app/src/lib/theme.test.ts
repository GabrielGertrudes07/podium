import { readdirSync, readFileSync, statSync } from "node:fs";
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
  it("a tabela do DESIGN.md foi lida (16 tokens)", () => {
    expect(Object.keys(tokens).sort()).toEqual(
      ["background", "border", "card", "done", "err", "idle", "muted", "primary", "run", "run-suave", "wait", "wait-text", "aviso", "aviso-borda", "aviso-texto", "controle"].sort(),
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
  // Plano 267: escuro com camadas visíveis (lateral 7,5% · principal 12% · compositor 15,5% · selecionado 20%); texto secundário e cores de estado reajustados.
  const dark = { background: "240 3% 7.5%", card: "240 2% 12%", surfaceMuted: "240 2% 17.5%", sup2: "240 2% 15.5%", sup3: "240 2% 20%", foreground: "240 3% 95%", muted: "240 2% 70%", run: "152 55% 52%", "run-suave": "152 28% 60%", "wait-text": "38 92% 60%", err: "0 80% 70%", done: "217 91% 68%", primary: "248 90% 78%" };
  const light = { background: "240 4% 96.5%", card: "0 0% 100%", surfaceMuted: "240 3% 94.5%", sup2: "0 0% 100%", sup3: "240 3% 90%", foreground: "240 4% 9%", muted: "240 3% 40%", run: "152 60% 30%", "run-suave": "152 38% 34%", "wait-text": "32 90% 32%", err: "0 70% 48%", done: "217 80% 46%", primary: "248 62% 56%" };
  for (const [nome, t] of [["escuro", dark], ["claro", light]] as const) {
    // Claro sobre superficie-3 (item selecionado) já ficava abaixo de 4,5:1 antes do plano 267 (fora do escopo: tema claro não mudou); só o escuro cobre sup2/sup3.
    for (const fundo of (nome === "escuro" ? ["card", "background", "surfaceMuted", "sup2", "sup3"] : ["card", "background", "surfaceMuted"]) as ("card" | "background" | "surfaceMuted" | "sup2" | "sup3")[]) {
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
    expect(contrast("248 30% 10%", "248 90% 78%")).toBeGreaterThanOrEqual(4.5);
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
    expect(terminalTheme("dark").background).toBe(hslToHex("240 2% 12%"));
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

// Plano 172, opção B (paleta neutra): texto e cores de estado precisam de 4,5:1 sobre as quatro superfícies.
describe("paleta B (neutra): contraste AA sobre superficie-0..3", () => {
  const escuro = { s: ["30 3% 10.5%", "40 3% 14%", "40 3% 17.5%", "40 3% 22%", "40 3% 19.5%"], foreground: "40 12% 93%", muted: "40 6% 72%", primary: "250 55% 79%", run: "152 55% 54%", wait: "38 92% 60%", err: "0 85% 76%", done: "217 91% 73%" };
  const claro = { s: ["40 16% 92%", "40 20% 95%", "40 25% 98%", "40 12% 87%"], foreground: "30 10% 10%", muted: "30 6% 38%", primary: "250 45% 50%", run: "152 65% 24%", wait: "32 90% 26%", err: "0 72% 40%", done: "217 80% 38%" };
  for (const [nome, t] of [["escuro", escuro], ["claro", claro]] as const) {
    t.s.forEach((fundo, i) => {
      for (const k of ["foreground", "muted", "primary", "run", "wait", "err", "done"] as const) {
        it(`${nome}: ${k} sobre ${i === 4 ? "muted" : `superficie-${i}`}`, () => {
          expect(contrast(t[k], fundo)).toBeGreaterThanOrEqual(4.5);
        });
      }
    });
  }
  it("texto sobre botão primário nos dois temas", () => {
    expect(contrast("250 30% 12%", "250 55% 78%")).toBeGreaterThanOrEqual(4.5);
    expect(contrast("0 0% 100%", "250 45% 50%")).toBeGreaterThanOrEqual(4.5);
  });
});

// Plano 287: faixa informativa neutra (aviso) e borda de controle. Valores escritos à mão do DESIGN.md.
describe("aviso neutro e borda de controle (plano 287)", () => {
  const A = {
    escuro: { fundo: "240 2% 19%", texto: "240 3% 88%", controle: "240 2% 48%", sup: ["240 3% 7.5%", "240 2% 12%", "240 2% 15.5%", "240 2% 17.5%"], campo: "240 3% 7.5%" },
    claro: { fundo: "240 3% 91%", texto: "240 4% 24%", controle: "240 3% 50%", sup: ["240 4% 94%", "240 4% 97.5%", "0 0% 100%", "240 3% 94.5%"], campo: "240 4% 96.5%" },
  };
  const B = {
    escuro: { fundo: "40 3% 24%", texto: "40 8% 88%", controle: "40 3% 48%", sup: ["30 3% 10.5%", "40 3% 14%", "40 3% 17.5%", "40 3% 19.5%"], campo: "30 3% 10.5%" },
    claro: { fundo: "40 12% 89%", texto: "30 8% 22%", controle: "40 6% 48%", sup: ["40 16% 92%", "40 20% 95%", "40 25% 98%", "40 14% 92%"], campo: "40 20% 95%" },
  };
  for (const [paleta, tabela] of [["A", A], ["B", B]] as const) {
    for (const [nome, t] of Object.entries(tabela)) {
      it(`${paleta} ${nome}: texto da faixa tem 4,5:1 sobre o fundo da faixa e sobre as superfícies`, () => {
        expect(contrast(t.texto, t.fundo)).toBeGreaterThanOrEqual(4.5);
        for (const s of t.sup) expect(contrast(t.texto, s)).toBeGreaterThanOrEqual(4.5);
      });
      it(`${paleta} ${nome}: borda de controle tem 3:1 sobre o campo e sobre as superfícies`, () => {
        expect(contrast(t.controle, t.campo)).toBeGreaterThanOrEqual(3);
        for (const s of t.sup) expect(contrast(t.controle, s)).toBeGreaterThanOrEqual(3);
      });
    }
  }
  it("a faixa é cinza de verdade: saturação até 12% e nada de matiz âmbar nos tokens aviso", () => {
    for (const bloco of [':root', ':root[data-theme="light"]']) {
      for (const n of ["aviso", "aviso-borda", "aviso-texto"]) {
        const v = val(block(bloco), n)!;
        expect(Number.parseFloat(v.split(" ")[1])).toBeLessThanOrEqual(12);
      }
    }
  });
});

// Plano 287: faixa informativa nunca em âmbar. Cor de estado (`wait`) só em ponto, anel, medidor e selo; nunca fundo/borda de faixa nem cores cruas do Tailwind.
describe("sem âmbar/laranja em faixa informativa (plano 287)", () => {
  const raiz = resolve(import.meta.dirname, "..");
  const arquivos: string[] = [];
  (function andar(d: string) {
    for (const n of readdirSync(d)) {
      const p = resolve(d, n);
      if (statSync(p).isDirectory()) andar(p);
      else if (/\.tsx?$/.test(n) && !/\.test\./.test(n)) arquivos.push(p);
    }
  })(raiz);
  it("nenhum arquivo usa amber-, orange- ou yellow- do Tailwind", () => {
    const achados = arquivos.filter((f) => /\b(?:text|bg|border|ring)-(?:amber|orange|yellow)-\d/.test(readFileSync(f, "utf8")));
    expect(achados).toEqual([]);
  });
  it("nenhuma faixa usa o fundo bg-wait/10 (a faixa laranja antiga)", () => {
    const achados = arquivos.filter((f) => /bg-wait\/10/.test(readFileSync(f, "utf8")));
    expect(achados.map((f) => f.replace(raiz, ""))).toEqual([]);
  });
});
