import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { PodiumEvent } from "@contrato/types";
import { funcionario } from "@/test/funcionarioFixtures";
import { useFuncionarios } from "./useFuncionarios";

const api = vi.hoisted(() => ({
  listarFuncionarios: vi.fn(),
  resumoFuncionarios: vi.fn(),
  funcionario: vi.fn(),
  metricasFuncionarios: vi.fn(),
}));
vi.mock("@/lib/api", () => ({
  Api: class {
    constructor() {
      return api;
    }
  },
}));

const cfg = { addr: "http://x", token: "t" };
const ev = (type: string, data: unknown) => ({ type, at: "2026-12-02T12:00:00Z", data }) as unknown as PodiumEvent;
const f1 = funcionario({ id: "f1", nome: "Um" });
const f2 = funcionario({ id: "f2", nome: "Dois" });

beforeEach(() => {
  vi.clearAllMocks();
  api.listarFuncionarios.mockResolvedValue([f1, f2]);
  api.resumoFuncionarios.mockResolvedValue({ gasto_mes_usd: 1, teto_global_mes_usd: 0, atrasados: 0, rodando: 0 });
  api.metricasFuncionarios.mockResolvedValue({ dias: 14, de: "2026-11-19", ate: "2026-12-02", funcionarios: [{ funcionario_id: "f1", execucoes: 0, custo_usd: 0, taxa_sucesso: 0, duracao_mediana_s: 0, duracao_p95_s: 0, serie: [] }, { funcionario_id: "f2", execucoes: 0, custo_usd: 0, taxa_sucesso: 0, duracao_mediana_s: 0, duracao_p95_s: 0, serie: [] }] });
  api.funcionario.mockImplementation(async (id: string) => funcionario({ id, nome: id === "f1" ? "Um (novo)" : "Dois", versao: 2 }));
});

async function pronto() {
  const h = renderHook(() => useFuncionarios(cfg));
  await waitFor(() => expect(h.result.current.carga).toBe("ok"));
  return h;
}

describe("useFuncionarios: evento atualiza só o agente do evento", () => {
  it("evento de execução busca só aquele agente, soma só o tick dele e não recarrega a lista", async () => {
    const h = await pronto();
    expect(api.listarFuncionarios).toHaveBeenCalledTimes(1);
    const antes = h.result.current.lista[1];
    act(() => h.result.current.onEvent(ev("funcionario.execucao_terminada", { funcionario_id: "f1", execucao_id: "e9", estado: "entregue" })));
    await waitFor(() => expect(h.result.current.lista[0]!.nome).toBe("Um (novo)"));
    expect(api.funcionario).toHaveBeenCalledTimes(1);
    expect(api.funcionario).toHaveBeenCalledWith("f1");
    expect(api.listarFuncionarios).toHaveBeenCalledTimes(1);
    expect(h.result.current.ticks).toEqual({ f1: 1 });
    expect(h.result.current.lista[1]).toBe(antes); // o outro cartão não troca de objeto
  });

  it("execução terminada refaz as métricas; evento de início não", async () => {
    const h = await pronto();
    expect(api.metricasFuncionarios).toHaveBeenCalledTimes(1);
    act(() => h.result.current.onEvent(ev("funcionario.execucao_iniciada", { funcionario_id: "f1", estado: "rodando" })));
    await waitFor(() => expect(h.result.current.ticks.f1).toBe(1));
    expect(api.metricasFuncionarios).toHaveBeenCalledTimes(1);
    act(() => h.result.current.onEvent(ev("funcionario.execucao_terminada", { funcionario_id: "f1", estado: "entregue" })));
    await waitFor(() => expect(api.metricasFuncionarios).toHaveBeenCalledTimes(2));
  });

  it("agente criado (ou evento sem funcionario_id) recarrega a lista inteira", async () => {
    const h = await pronto();
    act(() => h.result.current.onEvent(ev("funcionario.criado", { funcionario_id: "f3", estado: "rascunho" })));
    await waitFor(() => expect(api.listarFuncionarios).toHaveBeenCalledTimes(2));
    act(() => h.result.current.onEvent(ev("funcionario.alterado", {})));
    await waitFor(() => expect(api.listarFuncionarios).toHaveBeenCalledTimes(3));
  });

  it("se buscar o agente falhar, recarrega a lista (não deixa o cartão velho)", async () => {
    const h = await pronto();
    api.funcionario.mockRejectedValueOnce(new Error("fora"));
    act(() => h.result.current.onEvent(ev("funcionario.estado", { funcionario_id: "f1", estado: "pausado" })));
    await waitFor(() => expect(api.listarFuncionarios).toHaveBeenCalledTimes(2));
  });

  it("evento de outro assunto é ignorado", async () => {
    const h = await pronto();
    act(() => h.result.current.onEvent(ev("session.updated", {})));
    expect(api.funcionario).not.toHaveBeenCalled();
    expect(h.result.current.tick).toBe(0);
  });
});

describe("useFuncionarios: métricas", () => {
  it("rota ausente (null) ou falha: lista carrega, sem métricas e sem erro", async () => {
    api.metricasFuncionarios.mockResolvedValue(null);
    const h = await pronto();
    expect(h.result.current.metricas).toBeNull();
    expect(h.result.current.carga).toBe("ok");
    api.metricasFuncionarios.mockRejectedValue(new Error("500"));
    await act(async () => h.result.current.reload());
    expect(h.result.current.carga).toBe("ok");
    expect(h.result.current.message).toBe("");
  });

  it("métricas indexadas por agente", async () => {
    const h = await pronto();
    await waitFor(() => expect(h.result.current.metricas?.funcionarios).toHaveLength(2));
  });
});
