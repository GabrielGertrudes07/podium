import { describe, expect, it } from "vitest";
import { diasTexto, hojeEmSaoPaulo, pctDe, periodoFrase, readUnidade, saveUnidade, usdEixo } from "./rotulos";

describe("rotulos do Dashboard (plano 270)", () => {
  it.each([
    [1, "1 dia"],
    [2, "2 dias"],
    [30, "30 dias"],
  ])("diasTexto(%i) = %s (nunca \"1 dias\")", (n, esperado) => {
    expect(diasTexto(n)).toBe(esperado);
  });

  it("periodoFrase: 1 dia é \"hoje\"", () => {
    expect(periodoFrase(1)).toBe("hoje");
    expect(periodoFrase(7)).toBe("nos últimos 7 dias");
  });

  it.each([
    [40, "US$ 40"],
    [2.5, "US$ 2,5"],
    [0.25, "US$ 0,25"],
    [1000, "US$ 1.000"],
  ])("usdEixo(%s) = %s", (v, esperado) => {
    expect(usdEixo(v)).toBe(esperado);
  });

  it("hojeEmSaoPaulo usa o fuso de São Paulo: 01h UTC ainda é o dia anterior", () => {
    expect(hojeEmSaoPaulo(new Date("2026-11-29T01:00:00Z"))).toBe("2026-11-28");
    expect(hojeEmSaoPaulo(new Date("2026-11-29T04:00:00Z"))).toBe("2026-11-29");
  });

  it("pctDe arredonda e não divide por zero", () => {
    expect(pctDe(12.5, 218.95)).toBe(6);
    expect(pctDe(5, 0)).toBe(0);
  });

  it("unidade do gráfico: padrão US$, lembra Tokens, valor estranho volta a US$", () => {
    const m = new Map<string, string>();
    const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
    expect(readUnidade(st)).toBe("usd");
    saveUnidade("tokens", st);
    expect(readUnidade(st)).toBe("tokens");
    m.set("podium.dash_unidade", "xyz");
    expect(readUnidade(st)).toBe("usd");
  });
});
