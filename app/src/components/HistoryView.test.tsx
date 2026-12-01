import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { HistoryItem, HistoryList } from "@contrato/types";
import { sess } from "@/test/fixtures";
import { ApiError } from "@/lib/api";
import { HistoryView } from "./HistoryView";

function item(p: Partial<HistoryItem> = {}): HistoryItem {
  return {
    session_id: "s1",
    title: "Câmeras do galpão",
    area: "trabalho",
    agent: "claude",
    model: "claude-opus-5-5",
    account: "principal",
    summary: "Ajustou o stream das câmeras.",
    orchestrator: false,
    context_tokens: 120000,
    cost_usd: 3.5,
    ended_at: "2026-11-28T17:32:00Z",
    ...p,
  };
}
const lista = (items: HistoryItem[], next: string | null = null): HistoryList => ({ items, next_cursor: next });

function montar(api: Record<string, unknown>, extra: Record<string, unknown> = {}) {
  const props = { onRenovar: vi.fn(), onReaberto: vi.fn(), debounceMs: 0, ...extra };
  render(<HistoryView api={api as never} {...props} />);
  return props;
}

describe("HistoryView", () => {
  it("plano 63 (E): worktree pendente de sessão encerrada aparece só aqui, recolhido, com a conexão", async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ items: [] }), text: async () => "" });
    vi.stubGlobal("fetch", fetchMock);
    try {
      montar({ listHistory: vi.fn().mockResolvedValue(lista([item()])) }, { cfg: { addr: "http://127.0.0.1:7420", token: "tok" } });
      await screen.findByText("Câmeras do galpão");
      await waitFor(() => expect(fetchMock).toHaveBeenCalled());
      expect(String(fetchMock.mock.calls[0][0])).toContain("status=encerrada");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("sem conexão (cfg), o Histórico não mostra worktrees", async () => {
    montar({ listHistory: vi.fn().mockResolvedValue(lista([item()])) });
    await screen.findByText("Câmeras do galpão");
    expect(screen.queryByText(/Worktrees pendentes/)).not.toBeInTheDocument();
  });

  it("mostra título, conta, hora de São Paulo, custo e resumo", async () => {
    montar({ listHistory: vi.fn().mockResolvedValue(lista([item()])) });
    expect(await screen.findByText("Câmeras do galpão")).toBeInTheDocument();
    expect(screen.getByText(/claude-opus-5-5 · conta principal/)).toBeInTheDocument();
    expect(screen.getByText(/28\/11 14:32/)).toBeInTheDocument();
    expect(screen.getByText("Ajustou o stream das câmeras.")).toBeInTheDocument();
  });

  it("sem resumo, diz que ainda não há resumo; selo de orquestradora aparece", async () => {
    montar({ listHistory: vi.fn().mockResolvedValue(lista([item({ summary: null, orchestrator: true })])) });
    expect(await screen.findByText(/Sem resumo ainda/)).toBeInTheDocument();
    expect(screen.getByText("Orquestradora")).toBeInTheDocument();
  });

  it("vazio, sem busca: mensagem própria", async () => {
    montar({ listHistory: vi.fn().mockResolvedValue(lista([])) });
    expect(await screen.findByText(/Nenhuma sessão encerrada ainda/)).toBeInTheDocument();
  });

  it("digitar busca pede de novo com q e mostra mensagem de vazio da busca", async () => {
    const listHistory = vi.fn().mockImplementation(async (o: { q?: string }) => (o.q ? lista([]) : lista([item()])));
    montar({ listHistory });
    await screen.findByText("Câmeras do galpão");
    await userEvent.type(screen.getByLabelText("Buscar no histórico"), "xyz");
    expect(await screen.findByText(/Nada no histórico para “xyz”/)).toBeInTheDocument();
    expect(listHistory).toHaveBeenLastCalledWith({ q: "xyz", limit: 20 });
  });

  it("resposta de busca antiga que chega depois não sobrescreve a nova", async () => {
    let soltaVelha: (v: HistoryList) => void = () => {};
    const listHistory = vi.fn().mockImplementation((o: { q?: string }) => {
      if (o.q === "a") return new Promise<HistoryList>((r) => (soltaVelha = r));
      return Promise.resolve(lista(o.q === "ab" ? [item({ session_id: "novo", title: "Resultado novo" })] : []));
    });
    montar({ listHistory });
    const campo = screen.getByLabelText("Buscar no histórico");
    await userEvent.type(campo, "a");
    await userEvent.type(campo, "b");
    expect(await screen.findByText("Resultado novo")).toBeInTheDocument();
    soltaVelha(lista([item({ session_id: "velho", title: "Resultado velho" })]));
    await new Promise((r) => setTimeout(r, 10));
    expect(screen.queryByText("Resultado velho")).not.toBeInTheDocument();
    expect(screen.getByText("Resultado novo")).toBeInTheDocument();
  });

  it("Carregar mais pagina com o cursor e não repete cartão", async () => {
    const listHistory = vi
      .fn()
      .mockResolvedValueOnce(lista([item({ session_id: "a", title: "Primeira" })], "c2"))
      .mockResolvedValueOnce(lista([item({ session_id: "a", title: "Primeira" }), item({ session_id: "b", title: "Segunda" })]));
    montar({ listHistory });
    await userEvent.click(await screen.findByRole("button", { name: "Carregar mais" }));
    expect(await screen.findByText("Segunda")).toBeInTheDocument();
    expect(screen.getAllByTestId("cartao-historico")).toHaveLength(2);
    expect(listHistory).toHaveBeenLastCalledWith({ q: undefined, limit: 20, cursor: "c2" });
    expect(screen.queryByRole("button", { name: "Carregar mais" })).not.toBeInTheDocument();
  });

  it("erro ao carregar mostra alerta e Tentar de novo recarrega", async () => {
    const listHistory = vi.fn().mockRejectedValueOnce(new ApiError(500, "internal", "Falha no daemon.")).mockResolvedValueOnce(lista([item()]));
    montar({ listHistory });
    expect(await screen.findByRole("alert")).toHaveTextContent("Falha no daemon.");
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByText("Câmeras do galpão")).toBeInTheDocument();
  });

  it("Renovar entrega o item ao pai e não chama o daemon", async () => {
    const resumeSession = vi.fn();
    const p = montar({ listHistory: vi.fn().mockResolvedValue(lista([item()])), resumeSession });
    await userEvent.click(await screen.findByRole("button", { name: /Renovar: Câmeras/ }));
    expect(p.onRenovar).toHaveBeenCalledWith(expect.objectContaining({ session_id: "s1" }));
    expect(resumeSession).not.toHaveBeenCalled();
  });

  it("Reabrir completo chama resume e devolve a sessão; erro 429 vira alerta no cartão", async () => {
    const resumeSession = vi.fn().mockResolvedValueOnce(sess({ id: "volta" })).mockRejectedValueOnce(new ApiError(429, "rate_limited", "Cota da conta esgotada."));
    const p = montar({ listHistory: vi.fn().mockResolvedValue(lista([item()])), resumeSession });
    const botao = await screen.findByRole("button", { name: /Reabrir completo/ });
    await userEvent.click(botao);
    await waitFor(() => expect(p.onReaberto).toHaveBeenCalledWith(expect.objectContaining({ id: "volta" })));
    await userEvent.click(screen.getByRole("button", { name: /Reabrir completo/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Cota da conta esgotada\. Escolha outra conta/);
    expect(p.onReaberto).toHaveBeenCalledTimes(1);
  });
});
