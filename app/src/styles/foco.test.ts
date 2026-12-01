import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Tailwind v4 usa cascade layers: CSS sem layer vence qualquer utilitário (outline-none),
// o que desenhava um anel roxo dentro do compositor do chat.
function foraDeLayer(css: string): string {
  let nivel = 0;
  let layers: number[] = [];
  let saida = "";
  for (let i = 0; i < css.length; i++) {
    const c = css[i];
    if (c === "{") {
      const cab = css.slice(Math.max(0, css.lastIndexOf("}", i), css.lastIndexOf(";", i)) + 1, i);
      nivel++;
      if (/@layer\b/.test(cab)) layers.push(nivel);
    }
    if (layers.length === 0) saida += c;
    if (c === "}") {
      if (layers[layers.length - 1] === nivel) layers.pop();
      nivel--;
    }
  }
  return saida;
}

describe("index.css: foco", () => {
  it("não deixa regra :focus-visible fora de @layer (senão outline-none é ignorado)", () => {
    const css = readFileSync(join(__dirname, "index.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    expect(foraDeLayer(css)).not.toMatch(/:focus-visible/);
  });
  it("mantém o anel padrão dentro de @layer base", () => {
    const css = readFileSync(join(__dirname, "index.css"), "utf8");
    expect(css).toMatch(/@layer base\s*\{[^@]*:focus-visible\s*\{[^}]*outline:/);
  });
});
