import { describe, expect, it } from "vitest";
import { budgetLevel, budgetPct, diasDoMes, parseDias, readCap, readDays, rotuloDias, saveCap } from "./budget";

const mem = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
};

describe("budgetLevel (teto de US$ 100, limites escritos à mão)", () => {
  it.each([
    [0, "ok"],
    [79.99, "ok"],
    [80, "atencao"], // 80% exato já avisa
    [99.99, "atencao"],
    [100, "estourado"], // 100% exato é estourado
    [250, "estourado"],
  ])("gasto %s → %s", (gasto, nivel) => expect(budgetLevel(gasto, 100)).toBe(nivel));

  it("sem teto configurado não avisa nunca", () => {
    expect(budgetLevel(99999, null)).toBe("sem_teto");
    expect(budgetLevel(10, 0)).toBe("sem_teto");
    expect(budgetLevel(10, -5)).toBe("sem_teto");
  });
  it("porcentagem", () => {
    expect(budgetPct(60, 600)).toBe(10);
    expect(budgetPct(60, null)).toBe(0);
  });
});

describe("configuração do teto", () => {
  it("nunca configurado = sem teto (plano 56: nada de US$ 600 escondido)", () => expect(readCap(mem())).toBeNull());
  it("salva e lê (aceita vírgula)", () => {
    const s = mem();
    expect(saveCap("450,5", s)).toBe(450.5);
    expect(readCap(s)).toBe(450.5);
  });
  it("campo vazio ou inválido = sem teto, e continua sem teto ao reler (não volta a um teto)", () => {
    for (const txt of ["", "  ", "abc", "0", "-3"]) {
      const s = mem();
      expect(saveCap(txt, s)).toBeNull();
      expect(readCap(s)).toBeNull();
    }
  });
});

describe("período do Dashboard", () => {
  it("parseDias aceita só inteiro de 1 a 90", () => {
    expect([parseDias("1"), parseDias(" 45 "), parseDias("90")]).toEqual([1, 45, 90]);
    expect([parseDias("0"), parseDias("91"), parseDias("7,5"), parseDias("-3"), parseDias(""), parseDias("abc")]).toEqual([null, null, null, null, null, null]);
  });
  it("readDays lembra qualquer valor válido e cai em 30", () => {
    expect(readDays({ getItem: () => "45" })).toBe(45);
    expect(readDays({ getItem: () => "500" })).toBe(30);
    expect(readDays({ getItem: () => null })).toBe(30);
  });
  it("diasDoMes usa o dia local de São Paulo", () => {
    expect(diasDoMes(new Date("2026-11-30T12:00:00Z"))).toBe(30);
    expect(diasDoMes(new Date("2026-12-01T01:00:00Z"))).toBe(30); // ainda 30/11 em São Paulo
    expect(diasDoMes(new Date("2026-12-01T12:00:00Z"))).toBe(1);
  });
  it("rótulos", () => {
    expect([rotuloDias(1), rotuloDias(45)]).toEqual(["Hoje", "45 dias"]);
  });
});
