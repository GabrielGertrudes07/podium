import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { sess } from "@/test/fixtures";
import { Api } from "@/lib/api";
import { useEtapasDasExecutoras } from "./useEtapasDasExecutoras";

const cfg = { addr: "http://127.0.0.1:1", token: "t" };
const rep = (id: number, filha: string, etapa: string) => ({ id, kind: "child_report", child_id: filha, report: { etapa } });

describe("useEtapasDasExecutoras (plano 84)", () => {
  let chamadas: { id: string; apos: number }[];
  beforeEach(() => {
    chamadas = [];
  });
  afterEach(() => vi.restoreAllMocks());

  it("lê os avisos da orquestradora com peek e devolve a última etapa de cada executora", async () => {
    const mae = sess({ orchestrator: true });
    const f = sess({ parent_id: mae.id, status: "ativa" });
    vi.spyOn(Api.prototype, "avisosDeFilhas").mockImplementation(async (id, apos) => {
      chamadas.push({ id, apos });
      return { events: [rep(1, f.id, "lendo"), rep(2, f.id, "testando")], cursor: 2 };
    });
    const { result } = renderHook(() => useEtapasDasExecutoras(cfg, mae, [f]));
    await waitFor(() => expect(result.current[f.id]).toBe("testando"));
    expect(chamadas[0]).toEqual({ id: mae.id, apos: 0 });
  });

  it("sessão que não é orquestradora não consulta nada", async () => {
    const normal = sess({ orchestrator: false });
    const spy = vi.spyOn(Api.prototype, "avisosDeFilhas").mockResolvedValue({ events: [], cursor: 0 });
    const { result } = renderHook(() => useEtapasDasExecutoras(cfg, normal, []));
    await new Promise((r) => setTimeout(r, 20));
    expect(spy).not.toHaveBeenCalled();
    expect(result.current).toEqual({});
  });

  it("daemon antigo ou fora do ar: sem etapa e sem quebrar", async () => {
    const mae = sess({ orchestrator: true });
    const f = sess({ parent_id: mae.id });
    const spy = vi.spyOn(Api.prototype, "avisosDeFilhas").mockRejectedValue(new Error("404"));
    const { result } = renderHook(() => useEtapasDasExecutoras(cfg, mae, [f]));
    await waitFor(() => expect(spy).toHaveBeenCalled());
    expect(result.current).toEqual({});
  });

  it("trocar de orquestradora limpa as etapas da anterior", async () => {
    const m1 = sess({ orchestrator: true });
    const m2 = sess({ orchestrator: true });
    const f1 = sess({ parent_id: m1.id });
    vi.spyOn(Api.prototype, "avisosDeFilhas").mockImplementation(async (id) => ({ events: id === m1.id ? [rep(1, f1.id, "só da primeira")] : [], cursor: 1 }));
    const { result, rerender } = renderHook(({ m, fs }) => useEtapasDasExecutoras(cfg, m, fs), { initialProps: { m: m1, fs: [f1] } });
    await waitFor(() => expect(result.current[f1.id]).toBe("só da primeira"));
    rerender({ m: m2, fs: [] });
    await waitFor(() => expect(result.current).toEqual({}));
  });
  it("resposta atrasada da orquestradora antiga não aparece depois da troca", async () => {
    const m1 = sess({ orchestrator: true });
    const m2 = sess({ orchestrator: true });
    const f1 = sess({ parent_id: m1.id });
    let soltar: (v: { events: ReturnType<typeof rep>[]; cursor: number }) => void = () => {};
    vi.spyOn(Api.prototype, "avisosDeFilhas").mockImplementation((id) =>
      id === m1.id ? new Promise((ok) => (soltar = ok)) : Promise.resolve({ events: [], cursor: 0 }),
    );
    const { result, rerender } = renderHook(({ m, fs }) => useEtapasDasExecutoras(cfg, m, fs), { initialProps: { m: m1, fs: [f1] } });
    rerender({ m: m2, fs: [] });
    soltar({ events: [rep(1, f1.id, "etapa velha")], cursor: 1 });
    await new Promise((r) => setTimeout(r, 30));
    expect(result.current).toEqual({});
  });
});
