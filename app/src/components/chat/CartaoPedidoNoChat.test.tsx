import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { QueueItem } from "@contrato/types";
import { CartaoPedidoGenerico, PedidosNoChat, PedidosNoChat as VirarNoChat } from "./CartaoPedidoNoChat";

const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const item = (p: Partial<QueueItem> = {}): QueueItem =>
  ({ id: "q1", session_id: "s1", kind: "virar_orquestradora", command: "duas frentes independentes", risk: "baixo", preview: "", status: "pendente", reason: "", created_at: "2026-11-30T12:00:00Z", expires_at: null, decided_at: null, ...p }) as QueueItem;

afterEach(() => vi.unstubAllGlobals());

describe("pedido para virar orquestradora no chat (pedido do dono 30/11)", () => {
  it("aparece no próprio chat com o motivo e os dois botões", () => {
    render(<VirarNoChat cfg={cfg} itens={[item()]} sessao="Revisão" onDecidido={vi.fn()} />);
    expect(screen.getByTestId("virar-pendente")).toBeTruthy();
    expect(screen.getByTestId("motivo-virar").textContent).toBe("duas frentes independentes");
    expect(screen.getByRole("button", { name: "Virar orquestradora" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Continuar aqui" })).toBeEnabled();
  });

  it("sem pedido pendente não renderiza nada", () => {
    const { container } = render(<VirarNoChat cfg={cfg} itens={[]} sessao="x" onDecidido={vi.fn()} />);
    expect(container.innerHTML).toBe("");
  });

  it("Continuar aqui nega uma vez só e devolve o item decidido", async () => {
    const decidido = item({ status: "negado", reason: "dono" });
    const f = vi.fn(async () => new Response(JSON.stringify(decidido), { status: 200, headers: { "content-type": "application/json" } }));
    vi.stubGlobal("fetch", f);
    const onDecidido = vi.fn();
    render(<VirarNoChat cfg={cfg} itens={[item()]} sessao="x" onDecidido={onDecidido} />);
    await userEvent.click(screen.getByRole("button", { name: "Continuar aqui" }));
    await waitFor(() => expect(onDecidido).toHaveBeenCalledTimes(1));
    expect(f).toHaveBeenCalledTimes(1);
    expect(String((f.mock.calls[0] as unknown[])[0])).toContain("/v1/queue/q1/decide");
    expect(JSON.parse(String(((f.mock.calls[0] as unknown[])[1] as RequestInit).body))).toMatchObject({ decision: "negar" });
  });

  it("falha ao decidir mostra o erro no próprio cartão e libera os botões", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ code: "x", message: "daemon fora" }), { status: 500, headers: { "content-type": "application/json" } })));
    render(<VirarNoChat cfg={cfg} itens={[item()]} sessao="x" onDecidido={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Virar orquestradora" }));
    await waitFor(() => expect(screen.getByTestId("ask-erro")).toBeTruthy());
    expect(screen.getByRole("button", { name: "Virar orquestradora" })).toBeEnabled();
  });
});

// Plano 41: os outros pedidos que a sessão faz ao dono também viram cartão aqui (antes só o de virar orquestradora).

describe("cartão genérico de pedido no chat (plano 41)", () => {
  const pasta = item({ id: "q9", kind: "pasta_externa", command: "/Users/x/podium", risk: "medio", preview: "Aprovar libera este repositório." });

  it("pasta_externa: diz o repositório, a explicação do daemon, o risco e os dois botões", () => {
    render(<PedidosNoChat cfg={cfg} itens={[pasta]} sessao="Painel" onDecidido={vi.fn()} />);
    const c = screen.getByTestId("pedido-pendente");
    expect(c.textContent).toContain("Abrir executoras em outro repositório");
    expect(screen.getByTestId("pedido-o-que").textContent).toBe("/Users/x/podium");
    expect(c.textContent).toContain("Aprovar libera este repositório.");
    expect(c.textContent).toContain("Risco médio");
    expect(screen.getByRole("button", { name: "Aprovar" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Recusar" })).toBeEnabled();
  });

  it("Recusar nega o mesmo item da fila uma vez só", async () => {
    const f = vi.fn(async () => new Response(JSON.stringify({ ...pasta, status: "negado", reason: "dono" }), { status: 200, headers: { "content-type": "application/json" } }));
    vi.stubGlobal("fetch", f);
    const onDecidido = vi.fn();
    render(<PedidosNoChat cfg={cfg} itens={[pasta]} sessao="x" onDecidido={onDecidido} />);
    await userEvent.click(screen.getByRole("button", { name: "Recusar" }));
    await waitFor(() => expect(onDecidido).toHaveBeenCalledTimes(1));
    expect(f).toHaveBeenCalledTimes(1);
    expect(String((f.mock.calls[0] as unknown[])[0])).toContain("/v1/queue/q9/decide");
    expect(JSON.parse(String(((f.mock.calls[0] as unknown[])[1] as RequestInit).body))).toMatchObject({ decision: "negar" });
  });

  it("erro de um cartão fica nele, não no vizinho", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ code: "x", message: "daemon fora" }), { status: 500, headers: { "content-type": "application/json" } })));
    const outro = item({ id: "q8", kind: "pedido_orquestradora", command: "posso abrir a 9ª?" });
    render(<PedidosNoChat cfg={cfg} itens={[pasta, outro]} sessao="x" onDecidido={vi.fn()} />);
    await userEvent.click(screen.getAllByRole("button", { name: "Recusar" })[0]);
    await waitFor(() => expect(screen.getAllByTestId("ask-erro")).toHaveLength(1));
  });

  it("risco alto: o 1º clique só arma, o 2º confirma (2ª confirmação no próprio chat, sem Fila)", async () => {
    const decidir = vi.fn();
    render(<CartaoPedidoGenerico item={item({ kind: "pedido_orquestradora", risk: "alto" })} ocupado={false} onDecidir={decidir} />);
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    expect(decidir).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Entendo o risco alto: confirmar" }));
    expect(decidir).toHaveBeenCalledWith("aprovar");
  });

  it("o texto do agente é texto puro", () => {
    render(<CartaoPedidoGenerico item={item({ kind: "pedido_orquestradora", command: "<img src=x onerror=alert(1)>" })} ocupado={false} onDecidir={vi.fn()} />);
    expect(screen.getByTestId("pedido-o-que").textContent).toBe("<img src=x onerror=alert(1)>");
    expect(document.querySelector("img")).toBeNull();
  });
});
