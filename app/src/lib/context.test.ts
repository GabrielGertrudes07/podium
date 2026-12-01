import { describe, expect, it } from "vitest";
import { contextLimit, readContext } from "./context";
import { registrarModelos } from "./modelos";

describe("readContext (limite de 200 mil, valores escritos à mão)", () => {
  it.each([
    [0, 0, "normal"],
    [100_000, 50, "normal"], // 50% já não é atenção (plano 65: a faixa começa em 60%)
    [119_999, 59.9995, "normal"],
    [120_000, 60, "atencao"], // 60% exato
    [170_000, 85, "atencao"], // 85% exato ainda é atenção
    [170_002, 85.001, "critico"],
    [128_000, 64, "atencao"],
    [200_000, 100, "critico"],
  ])("%s tokens → %s%% (%s)", (tok, pct, faixa) => {
    const r = readContext(tok, "claude-opus-5-5");
    expect(r.band).toBe(faixa);
    expect(r.pct).toBeCloseTo(pct as number, 3);
    expect(r.limit).toBe(200_000);
  });

  it("modelo sem limite conhecido é 'sem referência', nunca 0%", () => {
    const r = readContext(128_000, "gpt-6.2-astra");
    expect(r).toMatchObject({ band: "sem_referencia", limit: null, label: "sem referência" });
    expect(contextLimit("")).toBeNull();
  });
  it("variante de contexto longo declarada no id usa 1 milhão", () => {
    expect(contextLimit("claude-opus-5-5[1m]")).toBe(1_000_000);
    expect(contextLimit("claude-opus-5-5")).toBe(200_000);
  });
  it("sem catálogo (daemon antigo ou carregando) nada tem referência, nunca 0% nem tabela própria", () => {
    registrarModelos([]);
    expect(contextLimit("claude-opus-5-5")).toBeNull();
    expect(readContext(50_000, "claude-opus-5-5").band).toBe("sem_referencia");
  });
  it("modelo fora do catálogo é sem referência", () => expect(contextLimit("claude-desconhecido-9")).toBeNull());
  it("a janela vem do catálogo: modelo novo de 1 milhão não precisa de código no app", () => {
    registrarModelos([{ id: "claude-novo-9", agent: "claude", label: "Novo 9", context_window: 1_000_000, has_price: true }]);
    expect(contextLimit("claude-novo-9")).toBe(1_000_000);
    expect(readContext(500_000, "claude-novo-9").pct).toBe(50);
  });
  it("contexto negativo vira 0", () => expect(readContext(-5, "claude-haiku-5-5").pct).toBe(0));
});
