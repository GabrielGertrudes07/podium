import { describe, expect, it } from "vitest";
import { rotuloUsoDoTurno } from "./fim";

describe("rotuloUsoDoTurno (plano 87)", () => {
  it("separa novo, cache e saída e mostra o custo só do turno (medição real: 1ª chamada do chat em Opus)", () => {
    // 2 + 182 novos, 40.713 do cache, 41 de saída: o fixo de ~40 mil NÃO entra como "novo"
    expect(rotuloUsoDoTurno({ input_tokens: 2 + 182 + 40_713, cache_read_tokens: 40_713, output_tokens: 41, cost_usd: 0.01 })).toEqual(["novo 184", "cache 40,7 mil", "saída 41", "US$ 0,01"]);
  });
  it("turno de 5 chamadas: o cache lido de cada chamada soma no cache, nunca no novo (o '135 mil' do dono)", () => {
    const cache = 40_713 + 40_895 + 41_089 + 42_222 + 44_738;
    const novo = 5 * 2 + 182 + 194 + 1133 + 2516 + 136;
    expect(rotuloUsoDoTurno({ input_tokens: novo + cache, cache_read_tokens: cache, output_tokens: 3_900, cost_usd: 0.12 })).toEqual(["novo 4,2 mil", "cache 210 mil", "saída 3,9 mil", "US$ 0,12"]);
  });
  it("1º turno sem cache lido não mostra 'cache'", () => {
    expect(rotuloUsoDoTurno({ input_tokens: 40_700, output_tokens: 100, cost_usd: 0.22 })).toEqual(["novo 40,7 mil", "saída 100", "US$ 0,22"]);
  });
  it("turno barato não vira 'US$ 0,00' (parece erro)", () => {
    expect(rotuloUsoDoTurno({ input_tokens: 41_920, cache_read_tokens: 41_918, output_tokens: 4, cost_usd: 0.0005 }).at(-1)).toBe("< US$ 0,01");
  });
  it("sem tokens e sem custo não mostra nada", () => {
    expect(rotuloUsoDoTurno({ input_tokens: 0, output_tokens: 0, cost_usd: 0 })).toEqual([]);
  });
});
