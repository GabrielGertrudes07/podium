import { describe, expect, it } from "vitest";
import { dataDoPonto, familiaDoModelo, linhasDe, MAX_LINHAS, readModoTokens, rotuloEixo, tetoDoEixo } from "./tokensSerie";
import { ponto, serieDeTokens } from "@/test/costFixtures";

const contas = [
  { id: "a", name: "Principal" },
  { id: "b", name: "Trabalho" },
];

describe("linhasDe", () => {
  it("por tipo (padrão): 4 linhas na ordem novo, cache lido, cache escrito, saída, com os valores de cada dia", () => {
    const l = linhasDe("tipo", serieDeTokens(), contas);
    expect(l.map((x) => x.nome)).toEqual(["Novo (entrada)", "Cache lido", "Cache escrito", "Saída"]);
    expect(l[0]!.valores).toEqual([100, 250, 0]);
    expect(l[1]!.valores).toEqual([700, 1750, 0]);
    expect(l[1]!.total).toBe(2450);
    expect(new Set(l.map((x) => x.cor)).size).toBe(4); // cores todas diferentes
  });

  it("por conta: usa o nome da conta, ordena pela que mais usou e completa com zero o dia sem uso", () => {
    const l = linhasDe("conta", serieDeTokens(), contas);
    expect(l.map((x) => [x.key, x.nome, x.valores])).toEqual([
      ["b", "Trabalho", [0, 2000, 0]],
      ["a", "Principal", [1000, 500, 0]],
    ]);
  });

  it("por modelo: agrupa os ids por família (Opus, Sonnet…)", () => {
    const s = serieDeTokens({
      points: [ponto("2026-11-27", [1, 1, 1, 1], {}, { "claude-opus-5-5": 10, "claude-opus-4-1": 5, "claude-sonnet-5-5": 7, "claude-haiku-5-5": 1, "gpt-5.1-codex": 3 })],
    });
    expect(linhasDe("modelo", s, contas).map((x) => [x.nome, x.total])).toEqual([
      ["Opus", 15],
      ["Sonnet", 7],
      ["gpt-5.1-codex", 3],
      ["Haiku", 1],
    ]);
  });

  it("passando de 6 linhas, o resto vira uma linha tracejada \"Outros\" com a soma", () => {
    const by: Record<string, number> = {};
    for (let i = 0; i < MAX_LINHAS + 2; i++) by[`conta${i}`] = 100 - i; // 100, 99, … 93
    const l = linhasDe("conta", serieDeTokens({ points: [ponto("2026-11-28", [0, 0, 0, 0], by)] }), []);
    expect(l).toHaveLength(MAX_LINHAS + 1);
    const outros = l.at(-1)!;
    expect(outros.nome).toBe("Outros (2)");
    expect(outros.total).toBe(94 + 93);
    expect(outros.tracejada).toBe(true);
  });

  it("sem nenhum uso no período: lista vazia (o componente mostra o estado vazio)", () => {
    const vazia = serieDeTokens({ points: [ponto("2026-11-28", [0, 0, 0, 0])] });
    for (const m of ["tipo", "conta", "modelo"] as const) expect(linhasDe(m, vazia, contas)).toEqual([]);
  });
});

describe("formatos", () => {
  it("família do modelo", () => {
    expect(familiaDoModelo("claude-opus-5-5")).toBe("Opus");
    expect(familiaDoModelo("claude-3-5-haiku-20241022")).toBe("Haiku");
    expect(familiaDoModelo("gpt-5.1-codex")).toBe("gpt-5.1-codex");
  });
  it("teto do eixo é um número redondo que cobre o maior valor", () => {
    expect(tetoDoEixo(0)).toBe(1);
    expect(tetoDoEixo(1)).toBe(1);
    expect(tetoDoEixo(2300)).toBe(2500);
    expect(tetoDoEixo(412_000)).toBe(500_000);
    expect(tetoDoEixo(5_000_001)).toBe(10_000_000);
  });
  it("rótulo do eixo e data do tooltip no fuso de São Paulo (sem deslocar o dia)", () => {
    expect(rotuloEixo("2026-11-28")).toBe("28/11");
    expect(rotuloEixo("2026-11-28T09")).toBe("09h");
    expect(dataDoPonto("2026-11-28")).toBe("sáb. 28/11/2026"); // 28/11/2026 é sábado
    expect(dataDoPonto("2026-11-28T23")).toBe("28/11/2026 · 23h–00h");
  });
  it("modo salvo inválido volta para \"por tipo\"", () => {
    expect(readModoTokens({ getItem: () => "xis" })).toBe("tipo");
    expect(readModoTokens({ getItem: () => "modelo" })).toBe("modelo");
  });
});
