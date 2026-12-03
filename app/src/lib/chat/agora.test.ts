import { describe, expect, it } from "vitest";
import { duracaoCurta, linhaEstimativa, rotuloCI } from "./agora";

describe("duracaoCurta", () => {
  it.each([[0, "0 s"], [45, "45 s"], [60, "1 min"], [419, "7 min"], [3600, "1 h"], [3900, "1 h 05"], [-5, "0 s"]])("%i s → %s", (s, esperado) => {
    expect(duracaoCurta(s)).toBe(esperado);
  });
});

describe("linhaEstimativa", () => {
  const est = { mediana_s: 600, faixa_min_s: 420, faixa_max_s: 900, base: 8 };
  it("sem estimativa não devolve número", () => expect(linhaEstimativa({ concluida: false, encerrada: false })).toBe(""));
  it("com faixa e sem restante: só a faixa e a base", () => {
    expect(linhaEstimativa({ estimativa: est, concluida: false, encerrada: false })).toBe("costuma levar 7–15 min (base: 8 planos parecidos)");
  });
  it("com restante: acrescenta 'faltam'", () => {
    expect(linhaEstimativa({ estimativa: { ...est, restante_s: 300 }, concluida: false, encerrada: false })).toContain("faltam ~5 min");
  });
  it("concluída ou encerrada não estima", () => {
    expect(linhaEstimativa({ estimativa: est, concluida: true, encerrada: false })).toBe("");
    expect(linhaEstimativa({ estimativa: est, concluida: false, encerrada: true })).toBe("");
  });
});

describe("rotuloCI", () => {
  it("mapeia verde e falhou; vazio é nulo", () => {
    expect(rotuloCI("verde")?.tom).toBe("ok");
    expect(rotuloCI("falhou")?.tom).toBe("falhou");
    expect(rotuloCI(undefined)).toBeNull();
  });
});
