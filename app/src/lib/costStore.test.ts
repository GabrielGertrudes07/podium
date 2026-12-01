import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PodiumEvent } from "@contrato/types";
import { ApiError } from "./api";
import { CostStore } from "./costStore";
import { sessionCost, summary } from "@/test/costFixtures";

const cu = (today: number): PodiumEvent => ({ type: "cost.updated", at: "x", data: { session_id: "s1", cost_usd: 1, today_usd: today, context_tokens: 10 } });

function mk(over: Partial<{ getCostSummary: ReturnType<typeof vi.fn>; getSessionCost: ReturnType<typeof vi.fn> }> = {}) {
  const api = {
    getCostSummary: vi.fn(async () => summary()),
    getSessionCost: vi.fn(async (id: string) => sessionCost({ session_id: id, total_usd: 5 })),
    ...over,
  };
  return { api, store: new CostStore(api as never, { debounceMs: 100 }) };
}

describe("CostStore", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("chamadas simultâneas da mesma tela viram um só GET (sem duplicar na carga inicial)", async () => {
    const { api, store } = mk();
    await Promise.all([store.loadSummary(30), store.loadSummary(30), store.loadSummary(30)]);
    expect(api.getCostSummary).toHaveBeenCalledTimes(1);
    await store.loadSummary(30); // dado fresco: não pede de novo
    expect(api.getCostSummary).toHaveBeenCalledTimes(1);
    expect(store.summary(30).data?.totals.today_usd).toBe(123.45);
    expect(store.today).toBe(123.45);
  });

  it("plano 66: cada conta tem o seu resumo no cache; 'todas' não pede conta à API; o gasto ao vivo é só o de todas", async () => {
    const { api, store } = mk({
      getCostSummary: vi.fn(async (_d: number, account?: string) =>
        summary({ totals: { today_usd: account ? 7 : 123.45, last_7d_usd: 1, month_projection_usd: 1, tokens_today: 1, cold_cache_usd: 0 } }),
      ),
    });
    await store.loadSummary(30);
    await store.loadSummary(30, false, "trabalho");
    await store.loadSummary(30, false, "trabalho"); // fresco: sem novo GET
    expect(api.getCostSummary.mock.calls).toEqual([[30], [30, "trabalho"]]);
    expect(store.summary(30).data?.totals.today_usd).toBe(123.45);
    expect(store.summary(30, "trabalho").data?.totals.today_usd).toBe(7);
    expect(store.today).toBe(123.45); // o resumo de uma conta não vira o "hoje" de todas
  });

  it("plano 66: uma conta com erro não derruba o resumo de todas", async () => {
    const { store } = mk({
      getCostSummary: vi.fn(async (_d: number, account?: string) => {
        if (account) throw new ApiError(500, "internal", "falhou");
        return summary();
      }),
    });
    await store.loadSummary(30);
    await store.loadSummary(30, false, "trabalho");
    expect(store.summary(30, "trabalho").error?.status).toBe(500);
    expect(store.summary(30).error).toBeUndefined();
    expect(store.summary(30).data).toBeDefined();
  });

  it("trocar 7/30/90 e voltar mostra o mesmo dado, sem novo GET", async () => {
    const { api, store } = mk();
    await store.loadSummary(30);
    const antes = store.summary(30).data;
    await store.loadSummary(7);
    await store.loadSummary(30);
    expect(store.summary(30).data).toBe(antes);
    expect(api.getCostSummary.mock.calls.map((c) => c[0])).toEqual([30, 7]);
  });

  it("reabrir o custo da sessão não duplica a requisição", async () => {
    const { api, store } = mk();
    await store.loadSessionCost("a");
    await store.loadSessionCost("a");
    expect(api.getSessionCost).toHaveBeenCalledTimes(1);
  });

  it("cost.updated atualiza o gasto de hoje na hora e revalida só o que está sendo olhado, uma vez", async () => {
    const { api, store } = mk();
    await store.loadSummary(30);
    await store.loadSummary(7); // carregado mas ninguém olha
    const unwatch = store.watch("s:30");
    store.onEvent(cu(200));
    store.onEvent(cu(210));
    store.onEvent(cu(220)); // rajada de eventos
    expect(store.today).toBe(220); // imediato, sem GET
    expect(api.getCostSummary).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(100);
    expect(api.getCostSummary.mock.calls.map((c) => c[0])).toEqual([30, 7, 30]); // um GET para a tela aberta; o 7 espera
    expect(store.summary(7).stale).toBe(true);
    unwatch();
    store.onEvent(cu(230));
    await vi.advanceTimersByTimeAsync(100);
    expect(api.getCostSummary).toHaveBeenCalledTimes(3); // ninguém olhando: nada de GET
  });

  it("achado da revisão: evento DURANTE um GET em andamento não deixa a resposta antiga virar dado fresco", async () => {
    let solta!: (v: unknown) => void;
    let n = 0;
    const getCostSummary = vi.fn(() => {
      n++;
      if (n === 1) return new Promise((r) => (solta = r));
      return Promise.resolve(summary({ totals: { today_usd: 300, last_7d_usd: 1, month_projection_usd: 1, tokens_today: 1, cold_cache_usd: 0 } }));
    });
    const { store } = mk({ getCostSummary });
    store.watch("s:30");
    const p = store.loadSummary(30);
    store.onEvent(cu(250)); // chega antes da resposta do 1º GET
    solta(summary({ totals: { today_usd: 100, last_7d_usd: 1, month_projection_usd: 1, tokens_today: 1, cold_cache_usd: 0 } }));
    await p;
    expect(store.summary(30).stale).toBe(true); // nasceu velho
    expect(store.today).toBe(250); // o resumo antigo não faz o "Hoje" regredir
    await vi.advanceTimersByTimeAsync(100);
    expect(getCostSummary).toHaveBeenCalledTimes(2); // revalidou
    expect(store.today).toBe(300);
    expect(store.summary(30).stale).toBe(false);
  });

  it("achado da revisão: eventos a cada poucos segundos não adiam a revalidação para sempre", async () => {
    const { api, store } = mk();
    await store.loadSummary(30);
    store.watch("s:30");
    for (let i = 0; i < 5; i++) {
      store.onEvent(cu(200 + i));
      await vi.advanceTimersByTimeAsync(60); // < debounce de 100 ms, sempre
    }
    expect(api.getCostSummary.mock.calls.length).toBeGreaterThanOrEqual(2); // revalidou no meio da rajada
  });

  it("evento que não é de custo é ignorado", async () => {
    const { api, store } = mk();
    await store.loadSummary(30);
    store.onEvent({ type: "session.status", at: "x", data: { session_id: "s1", status: "parada", previous: "ativa" } });
    await vi.advanceTimersByTimeAsync(1000);
    expect(api.getCostSummary).toHaveBeenCalledTimes(1);
  });

  it("erro 401 vira estado de erro com texto; tentar de novo recupera", async () => {
    let falha = true;
    const { store } = mk({
      getCostSummary: vi.fn(async () => {
        if (falha) throw new ApiError(401, "unauthorized", "Token inválido.");
        return summary();
      }),
    });
    await store.loadSummary(30);
    expect(store.summary(30)).toMatchObject({ loading: false, error: { status: 401, message: "Token inválido." } });
    expect(store.summary(30).data).toBeUndefined();
    falha = false;
    await store.loadSummary(30, true);
    expect(store.summary(30).error).toBeUndefined();
    expect(store.summary(30).data).toBeDefined();
  });

  it("falha na revalidação mantém o último dado bom", async () => {
    let falha = false;
    const { store } = mk({
      getCostSummary: vi.fn(async () => {
        if (falha) throw new ApiError(0, "network", "Não consegui falar com o daemon.");
        return summary();
      }),
    });
    await store.loadSummary(30);
    falha = true;
    await store.loadSummary(30, true);
    const e = store.summary(30);
    expect(e.data?.totals.today_usd).toBe(123.45);
    expect(e.error?.message).toMatch(/daemon/);
  });

  it("resposta fora do formato (ex.: servidor errado) é erro, não quebra a tela", async () => {
    const { store } = mk({ getCostSummary: vi.fn(async () => ({ items: [] })) });
    await store.loadSummary(30);
    expect(store.summary(30).data).toBeUndefined();
    expect(store.summary(30).error?.message).toMatch(/inesperada/);
  });

  it("reconexão do WebSocket revalida na hora o que está aberto", async () => {
    const { api, store } = mk();
    await store.loadSummary(30);
    store.watch("s:30");
    store.onReconnect();
    await vi.advanceTimersByTimeAsync(0);
    expect(api.getCostSummary).toHaveBeenCalledTimes(2);
  });

  it("resumo parcial (importing) é mostrado e a tela olhada é pedida de novo sozinha, até vir completo", async () => {
    let n = 0;
    const { api, store } = mk({
      getCostSummary: vi.fn(async () => summary({ importing: ++n < 3 })),
    });
    store.watch("s:30");
    await store.loadSummary(30);
    expect(store.summary(30).data?.importing).toBe(true);
    await vi.advanceTimersByTimeAsync(3_100);
    expect(api.getCostSummary).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(3_100);
    expect(api.getCostSummary).toHaveBeenCalledTimes(3);
    expect(store.summary(30).data?.importing).toBe(false);
    await vi.advanceTimersByTimeAsync(10_000);
    expect(api.getCostSummary).toHaveBeenCalledTimes(3); // completo: para de insistir
  });
});
