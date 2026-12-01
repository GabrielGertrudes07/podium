import { afterEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { EsforcoPedido } from "@contrato/types";
import { CaixaDePedidos, RELER_PEDIDOS_MS } from "./CaixaDePedidos";

const ped = (id: number, estado: EsforcoPedido["estado"], texto = `pedido ${id}`): EsforcoPedido => ({
  id, texto, estado, criado_em: "2026-11-30T13:00:00Z", ...(estado === "entregue" ? { entregue_em: "2026-11-30T13:05:00Z" } : {}),
});

afterEach(() => vi.useRealTimers());

describe("CaixaDePedidos", () => {
  it("mostra cada pedido com o estado (pendente/entregue) e a hora em America/Sao_Paulo", async () => {
    const api = { listarPedidos: vi.fn(async () => [ped(1, "entregue"), ped(2, "pendente")]), deixarPedido: vi.fn() };
    render(<CaixaDePedidos esforcoId="e1" api={api} />);
    expect(await screen.findByTestId("pedido-estado-1")).toHaveTextContent("entregue");
    expect(screen.getByTestId("pedido-estado-2")).toHaveTextContent("pendente");
    expect(screen.getByTestId("pedido-1")).toHaveTextContent("30/11, 10:00"); // 13:00Z = 10:00 em Brasília
    expect(api.listarPedidos).toHaveBeenCalledWith("e1");
  });

  it("deixar pedido manda o texto com client_id, limpa o campo e mostra o pedido como pendente", async () => {
    const api = { listarPedidos: vi.fn(async () => []), deixarPedido: vi.fn(async () => ped(7, "pendente", "priorize o plano 2")) };
    render(<CaixaDePedidos esforcoId="e1" api={api} />);
    await userEvent.type(screen.getByRole("textbox", { name: /Deixar um pedido/ }), "  priorize o plano 2 ");
    await userEvent.click(screen.getByRole("button", { name: "Deixar pedido" }));
    await waitFor(() => expect(api.deixarPedido).toHaveBeenCalled());
    expect(api.deixarPedido).toHaveBeenCalledWith("e1", { text: "priorize o plano 2", client_id: expect.any(String) });
    expect(await screen.findByTestId("pedido-estado-7")).toHaveTextContent("pendente");
    expect(screen.getByRole("textbox")).toHaveValue("");
  });

  it("falha ao enviar mantém o texto e o reenvio reaproveita o client_id (o daemon não duplica)", async () => {
    const api = {
      listarPedidos: vi.fn(async () => []),
      deixarPedido: vi.fn().mockRejectedValueOnce(new Error("sem rede")).mockResolvedValueOnce(ped(3, "pendente", "x")),
    };
    render(<CaixaDePedidos esforcoId="e1" api={api} />);
    await userEvent.type(screen.getByRole("textbox"), "x");
    await userEvent.click(screen.getByRole("button", { name: "Deixar pedido" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("sem rede");
    expect(screen.getByRole("textbox")).toHaveValue("x");
    await userEvent.click(screen.getByRole("button", { name: "Deixar pedido" }));
    await waitFor(() => expect(api.deixarPedido).toHaveBeenCalledTimes(2));
    expect(api.deixarPedido.mock.calls[1][1].client_id).toBe(api.deixarPedido.mock.calls[0][1].client_id);
  });

  it("pedido vazio não envia; esforço encerrado só mostra a caixa, sem campo", async () => {
    const api = { listarPedidos: vi.fn(async () => [ped(1, "entregue")]), deixarPedido: vi.fn() };
    const { rerender } = render(<CaixaDePedidos esforcoId="e1" api={api} />);
    expect(screen.getByRole("button", { name: "Deixar pedido" })).toBeDisabled();
    rerender(<CaixaDePedidos esforcoId="e1" api={api} encerrado />);
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(await screen.findByTestId("pedido-1")).toBeInTheDocument();
  });

  it("enquanto há pedido pendente relê a caixa e o estado vira entregue sozinho; sem pendente não relê", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const respostas = [[ped(1, "pendente")], [ped(1, "entregue")]];
    const api = { listarPedidos: vi.fn(async () => respostas.shift() ?? [ped(1, "entregue")]), deixarPedido: vi.fn() };
    render(<CaixaDePedidos esforcoId="e1" api={api} />);
    expect(await screen.findByTestId("pedido-estado-1")).toHaveTextContent("pendente");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(RELER_PEDIDOS_MS + 100);
    });
    await waitFor(() => expect(screen.getByTestId("pedido-estado-1")).toHaveTextContent("entregue"));
    const chamadas = api.listarPedidos.mock.calls.length;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(RELER_PEDIDOS_MS * 3);
    });
    expect(api.listarPedidos.mock.calls.length).toBe(chamadas); // tudo entregue: parou de reler
  });

  it("falha ao ler a caixa não derruba o cartão (aditivo)", async () => {
    const api = { listarPedidos: vi.fn(async () => { throw new Error("fora"); }), deixarPedido: vi.fn() };
    render(<CaixaDePedidos esforcoId="e1" api={api} />);
    await waitFor(() => expect(api.listarPedidos).toHaveBeenCalled());
    expect(screen.getByTestId("caixa-pedidos")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
