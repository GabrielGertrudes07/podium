import { afterEach, describe, expect, it, vi } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { iniciarAnimacoes, reduceMotion } from "./motion";

const css = readFileSync(resolve(process.cwd(), "src/styles/index.css"), "utf8");
const tokens = readFileSync(resolve(process.cwd(), "src/styles/tokens.css"), "utf8");

function sistemaPede(reduzir: boolean) {
  vi.stubGlobal("matchMedia", (q: string) => ({ matches: reduzir && q.includes("reduce"), media: q, addEventListener() {}, removeEventListener() {} }));
}

describe("motion: sem chave Animações (plano 47, item D)", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    document.documentElement.removeAttribute("data-animacoes");
  });

  it("por padrão segue o sistema: com 'reduzir movimento' ligado não anima", () => {
    document.documentElement.removeAttribute("data-animacoes");
    sistemaPede(true);
    expect(reduceMotion()).toBe(true);
    sistemaPede(false);
    expect(reduceMotion()).toBe(false);
  });

  it("o gancho de teste data-animacoes ainda vale sobre o sistema", () => {
    sistemaPede(false);
    document.documentElement.setAttribute("data-animacoes", "reduzidas");
    expect(reduceMotion()).toBe(true);
    sistemaPede(true);
    document.documentElement.setAttribute("data-animacoes", "ligadas");
    expect(reduceMotion()).toBe(false);
  });

  it("na abertura, o valor antigo da chave removida (localStorage) é descartado e não afeta nada", () => {
    localStorage.setItem("podium.animacoes", "reduzidas");
    sistemaPede(false);
    iniciarAnimacoes();
    expect(localStorage.getItem("podium.animacoes")).toBeNull();
    expect(document.documentElement).not.toHaveAttribute("data-animacoes");
    expect(reduceMotion()).toBe(false);
  });
});

describe("CSS das animações (plano 25, regras)", () => {
  it("duração e easing vivem só em variáveis CSS, dentro de 120–250 ms", () => {
    expect(tokens).toMatch(/--ease-podium:\s*cubic-bezier\(\.2,\s*\.8,\s*\.2,\s*1\)/);
    for (const n of ["--dur-rapida", "--dur-media", "--dur-lenta", "--dur-saida"]) {
      const m = tokens.match(new RegExp(`${n}:\\s*(\\d+)ms`));
      expect(m, n).not.toBeNull();
      expect(Number(m![1])).toBeGreaterThanOrEqual(120);
      expect(Number(m![1])).toBeLessThanOrEqual(250);
    }
  });

  it("os keyframes só mexem em transform e opacity (nada de width, height, top, left, sombra, filtro)", () => {
    const blocos = [...css.matchAll(/@keyframes\s+(podium-[\w-]+)\s*\{([\s\S]*?)\n\}/g)];
    expect(blocos.length).toBeGreaterThan(8);
    for (const [, nome, corpo] of blocos) {
      const props = [...corpo.matchAll(/([a-z-]+)\s*:/g)].map((m) => m[1]);
      for (const prop of props) expect(["transform", "opacity"], `${nome}: ${prop}`).toContain(prop);
    }
  });

  it("movimento reduzido (sistema ou ajuste) desliga cada animação .anim-*", () => {
    const classes = [...new Set([...css.matchAll(/^\.(anim-[\w-]+)\s*\{/gm)].map((m) => m[1]))];
    expect(classes.length).toBeGreaterThan(8);
    const media = css.slice(css.indexOf("@media (prefers-reduced-motion: reduce)"));
    const atributo = css.slice(css.indexOf('[data-animacoes="reduzidas"]'));
    for (const c of classes) {
      expect(media, `media: .${c}`).toContain(`.${c}`);
      expect(atributo, `atributo: .${c}`).toContain(`.${c}`);
    }
    expect(media).toMatch(/animation:\s*none\s*!important/);
    expect(atributo).toMatch(/animation:\s*none\s*!important/);
  });

  it("o terminal (xterm) nunca é animado", () => {
    expect(css).not.toMatch(/\.xterm[^{]*\{[^}]*(animation|transition)/);
  });
});
