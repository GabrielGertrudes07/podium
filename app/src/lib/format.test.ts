import { describe, expect, it } from "vitest";
import { formatPct, formatTokens, formatUsd, roundHalfUp } from "./format";

// Valores esperados escritos à mão (pt-BR: vírgula decimal, ponto de milhar).
describe("formatUsd", () => {
  it.each([
    [0, "US$ 0,00"],
    [0.8, "US$ 0,80"],
    [1.005, "US$ 1,01"], // toFixed daria 1,00
    [12.345, "US$ 12,35"],
    [0.004, "US$ 0,00"],
    [0.005, "US$ 0,01"],
    [1234.5, "US$ 1.234,50"],
    [6496.15, "US$ 6.496,15"],
    [1234567.891, "US$ 1.234.567,89"],
    [-2.5, "-US$ 2,50"],
    [1e-7, "US$ 0,00"],
    [NaN, "US$ 0,00"],
  ])("%s → %s", (n, esperado) => expect(formatUsd(n)).toBe(esperado));
});

describe("formatTokens", () => {
  it.each([
    [0, "0"],
    [950, "950"],
    [999, "999"],
    [1000, "1 mil"],
    [12400, "12,4 mil"],
    [99940, "99,9 mil"],
    [128000, "128 mil"],
    [412000, "412 mil"],
    [999400, "999 mil"],
    [999600, "1 mi"], // 999,6 mil arredonda para 1000 mil: sobe de unidade
    [1240000, "1,24 mi"],
    [2000000, "2 mi"],
    [-5, "0"],
  ])("%s → %s", (n, esperado) => expect(formatTokens(n)).toBe(esperado));
});

describe("roundHalfUp e formatPct", () => {
  it("meio para cima sem erro binário", () => {
    expect(roundHalfUp(1.005, 2)).toBe(1.01);
    expect(roundHalfUp(2.675, 2)).toBe(2.68);
    expect(roundHalfUp(-1.005, 2)).toBe(-1.01);
  });
  it("bilhões de tokens ganham separador de milhar (achado da revisão)", () => {
    expect(formatTokens(1_500_000_000)).toBe("1.500 mi");
    expect(formatTokens(266_810_350)).toBe("266,81 mi");
  });
  it("porcentagem inteira", () => {
    expect(formatPct(63.6)).toBe("64%");
    expect(formatPct(79.4)).toBe("79%");
  });
});
