import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { TimelineItem, TimelineList } from "@contrato/types";
import { ApiError } from "@/lib/api";
import { Timeline } from "./Timeline";

function it_(p: Partial<TimelineItem> = {}): TimelineItem {
  return { id: 1, at: "2026-11-28T17:32:00Z", type: "created", state: "criada", session_id: "e1", session_title: "Executora A", label: "Executora criada", cost_usd: 0.5, ...p };
}
const lista = (items: TimelineItem[], next: string | null = null): TimelineList => ({ items, next_cursor: next });

describe("Timeline", () => {
  it("mostra hora de São Paulo, estado em texto, rótulo, título e custo", async () => {
    const getTimeline = vi.fn().mockResolvedValue(lista([it_()]));
    render(<Timeline api={{ getTimeline }} sessionId="orq" versao="v1" />);
    expect(await screen.findByText("Executora criada")).toBeInTheDocument();
    expect(screen.getByText(/28\/11 14:32/)).toBeInTheDocument();
    expect(screen.getByText("Criada")).toBeInTheDocument();
    expect(screen.getByText("Executora A")).toBeInTheDocument();
    expect(getTimeline).toHaveBeenCalledWith("orq", { limit: 50 });
    expect(screen.getByRole("list")).toBeInstanceOf(HTMLOListElement);
  });

  it("vazio tem mensagem própria", async () => {
    render(<Timeline api={{ getTimeline: vi.fn().mockResolvedValue(lista([])) }} sessionId="orq" versao="v1" />);
    expect(await screen.findByText(/Nada aconteceu ainda/)).toBeInTheDocument();
  });

  it("estado de erro vai em texto, não só em cor", async () => {
    render(<Timeline api={{ getTimeline: vi.fn().mockResolvedValue(lista([it_({ state: "erro", label: "Executora falhou" })])) }} sessionId="orq" versao="v1" />);
    expect(await screen.findByText("Com erro")).toBeInTheDocument();
  });

  it("muda a versão (executora mudou de estado): recarrega", async () => {
    const getTimeline = vi.fn().mockResolvedValue(lista([it_()]));
    const { rerender } = render(<Timeline api={{ getTimeline }} sessionId="orq" versao="e1:ativa" />);
    await screen.findByText("Executora criada");
    rerender(<Timeline api={{ getTimeline }} sessionId="orq" versao="e1:parada" />);
    await screen.findByText("Executora criada");
    expect(getTimeline).toHaveBeenCalledTimes(2);
  });

  it("Carregar mais usa o cursor e não repete item", async () => {
    const getTimeline = vi
      .fn()
      .mockResolvedValueOnce(lista([it_({ id: 2, label: "Segundo" })], "c"))
      .mockResolvedValueOnce(lista([it_({ id: 2, label: "Segundo" }), it_({ id: 1, label: "Primeiro" })]));
    render(<Timeline api={{ getTimeline }} sessionId="orq" versao="v" />);
    await userEvent.click(await screen.findByRole("button", { name: "Carregar mais" }));
    expect(await screen.findByText("Primeiro")).toBeInTheDocument();
    expect(screen.getAllByTestId("item-linha")).toHaveLength(2);
    expect(getTimeline).toHaveBeenLastCalledWith("orq", { limit: 50, cursor: "c" });
  });

  it("erro mostra alerta e Tentar de novo recarrega", async () => {
    const getTimeline = vi.fn().mockRejectedValueOnce(new ApiError(404, "not_found", "Não é orquestradora.")).mockResolvedValueOnce(lista([it_()]));
    render(<Timeline api={{ getTimeline }} sessionId="orq" versao="v" />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Não é orquestradora.");
    await userEvent.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByText("Executora criada")).toBeInTheDocument();
  });
});
