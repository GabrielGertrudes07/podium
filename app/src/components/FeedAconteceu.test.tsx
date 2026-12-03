import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Feed } from "@contrato/types";
import { FeedAconteceu } from "./FeedAconteceu";

const feed = (p: Partial<Feed> = {}): Feed => ({ desde: "2026-12-02T09:00:00Z", agora: "2026-12-02T12:00:00Z", itens: [], cortado: false, gasto: [], ...p });
const item = { tipo: "sessao_concluida" as const, id: "s1", titulo: "Sessão concluída: Plano 7", em: "2026-12-02T10:00:00Z", link: "sessao/s1" };

describe("FeedAconteceu", () => {
  it("vazio: 'Nada novo' e sem botão de marcar", async () => {
    const api = { feed: vi.fn(async () => feed()), marcarFeedVisto: vi.fn() };
    render(<FeedAconteceu api={api} onAbrir={vi.fn()} />);
    expect(await screen.findByTestId("feed-vazio")).toHaveTextContent("Nada novo");
    expect(screen.queryByRole("button", { name: /marcar como visto/i })).toBeNull();
  });

  it("item abre o link e marcar visto usa o 'agora' do GET e relê", async () => {
    const f = vi.fn().mockResolvedValueOnce(feed({ itens: [item], gasto: [{ conta: "a", usd: 1.5 }] })).mockResolvedValue(feed());
    const marcar = vi.fn(async () => ({ visto_em: "x" }));
    const onAbrir = vi.fn();
    render(<FeedAconteceu api={{ feed: f, marcarFeedVisto: marcar }} onAbrir={onAbrir} />);
    await userEvent.click(await screen.findByTestId("feed-item"));
    expect(onAbrir).toHaveBeenCalledWith("sessao/s1");
    expect(screen.getByTestId("feed-gasto")).toHaveTextContent("a US$ 1.50");
    await userEvent.click(screen.getByRole("button", { name: /marcar como visto/i }));
    expect(marcar).toHaveBeenCalledWith("2026-12-02T12:00:00Z");
    expect(await screen.findByTestId("feed-vazio")).toBeInTheDocument();
  });

  it("erro do daemon aparece como alerta", async () => {
    const api = { feed: vi.fn(async () => Promise.reject(new Error("daemon fora"))), marcarFeedVisto: vi.fn() };
    render(<FeedAconteceu api={api} onAbrir={vi.fn()} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("daemon fora");
  });
});
