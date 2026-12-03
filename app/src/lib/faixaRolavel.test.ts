import { describe, expect, it } from "vitest";
import { rolagemDaRoda, temMais } from "./faixaRolavel";

describe("temMais", () => {
  it.each([
    { nome: "cabe tudo", sl: 0, cw: 300, sw: 300, esperado: { esquerda: false, direita: false } },
    { nome: "folga de subpixel não conta", sl: 0, cw: 300, sw: 300.5, esperado: { esquerda: false, direita: false } },
    { nome: "no início, escondido à direita", sl: 0, cw: 300, sw: 900, esperado: { esquerda: false, direita: true } },
    { nome: "no meio, dos dois lados", sl: 200, cw: 300, sw: 900, esperado: { esquerda: true, direita: true } },
    { nome: "no fim, escondido à esquerda", sl: 600, cw: 300, sw: 900, esperado: { esquerda: true, direita: false } },
    { nome: "quase no fim (arredondamento)", sl: 599.5, cw: 300, sw: 900, esperado: { esquerda: true, direita: false } },
  ])("$nome", ({ sl, cw, sw, esperado }) => {
    expect(temMais(sl, cw, sw)).toEqual(esperado);
  });
});

describe("rolagemDaRoda", () => {
  it.each([
    { nome: "deltaY rola para a direita", dx: 0, dy: 100, sl: 0, cw: 300, sw: 900, esperado: 100 },
    { nome: "deltaY negativo volta", dx: 0, dy: -50, sl: 200, cw: 300, sw: 900, esperado: 150 },
    { nome: "limita no fim", dx: 0, dy: 500, sl: 500, cw: 300, sw: 900, esperado: 600 },
    { nome: "já no fim: deixa a página rolar", dx: 0, dy: 100, sl: 600, cw: 300, sw: 900, esperado: null },
    { nome: "já no início: deixa passar", dx: 0, dy: -100, sl: 0, cw: 300, sw: 900, esperado: null },
    { nome: "touchpad (deltaX) não é interceptado", dx: 40, dy: 10, sl: 0, cw: 300, sw: 900, esperado: null },
    { nome: "sem overflow não intercepta", dx: 0, dy: 100, sl: 0, cw: 300, sw: 300, esperado: null },
  ])("$nome", ({ dx, dy, sl, cw, sw, esperado }) => {
    expect(rolagemDaRoda(dx, dy, sl, cw, sw)).toBe(esperado);
  });
});
