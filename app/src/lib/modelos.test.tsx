import { renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { modelosConhecidos, registrarModelos, useCarregarModelos } from "@/lib/modelos";

const cfg = { addr: "http://127.0.0.1:1", token: "t" };
const lista = [{ id: "claude-x", agent: "claude", label: "X", context_window: 1000, has_price: true }];

function resp(status: number, corpo: unknown) {
  return Promise.resolve(new Response(JSON.stringify(corpo), { status, headers: { "content-type": "application/json" } }));
}

describe("carregamento do catálogo de modelos (59A)", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    registrarModelos([]);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("daemon fora do ar na primeira vez: tenta de novo com espera e registra quando volta", async () => {
    const f = vi.fn().mockRejectedValueOnce(new TypeError("fetch failed")).mockImplementation(() => resp(200, { models: lista }));
    vi.stubGlobal("fetch", f);
    renderHook(() => useCarregarModelos(cfg));
    await vi.advanceTimersByTimeAsync(0);
    expect(modelosConhecidos()).toEqual([]);
    await vi.advanceTimersByTimeAsync(2_100);
    expect(f).toHaveBeenCalledTimes(2);
    expect(modelosConhecidos()).toEqual(lista);
  });

  it("daemon antigo (404): não insiste", async () => {
    const f = vi.fn().mockImplementation(() => resp(404, { error: { code: "not_found", message: "x" } }));
    vi.stubGlobal("fetch", f);
    renderHook(() => useCarregarModelos(cfg));
    await vi.advanceTimersByTimeAsync(70_000);
    expect(f).toHaveBeenCalledTimes(1);
    expect(modelosConhecidos()).toEqual([]);
  });
});
