// Plano 41 (item do dono): o cadeado "Mandar credencial" do compositor aparecia sempre. Agora só aparece com pedido de credencial
// pendente DESTA sessão (o mesmo item da fila) e leva ao cartão seguro dele; resolvido, some. Por iniciativa do dono, "Mandar
// credencial" fica no menu "+" e abre o mesmo cartão (o do pedido, se houver; senão o painel livre).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { QueueItem, Session } from "@contrato/types";
import { ESTADO_VAZIO } from "@/lib/chat/estado";

vi.mock("@/hooks/useChat", () => ({
  useChat: () => ({
    estado: ESTADO_VAZIO, conexao: "conectado", fila: [], erro: null, limparErro: vi.fn(), temMais: false, carregandoMais: false,
    carregarMais: vi.fn(), enviar: vi.fn(), cancelarFila: vi.fn(), reenviar: vi.fn(), parar: vi.fn(), pararEEnviarFila: vi.fn(),
    parando: false, decidir: vi.fn(), decidirItem: vi.fn(),
  }),
}));
vi.mock("@/components/artifacts/useAlimentarArtifacts", () => ({ useAlimentarArtifacts: () => {} }));

import { ChatView } from "./ChatView";

const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const S = "s1";
const sessao = { id: S, title: "Sessão", status: "parada", agent: "claude", model: "claude-opus-5-5", effort: "high", folder: "/p", mode: "chat" } as unknown as Session;
const pedidoCred = (p: Partial<QueueItem> = {}): QueueItem =>
  ({ id: "qc1", session_id: S, kind: "credencial", command: JSON.stringify({ servico: "loja", variaveis: ["LOJA_TOKEN"], motivo: "ler pedidos" }), risk: "medio", preview: "", status: "pendente", reason: "", created_at: "2026-12-01T00:00:00Z", expires_at: null, decided_at: null, ...p }) as QueueItem;

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response("[]", { status: 200, headers: { "content-type": "application/json" } })));
});
afterEach(() => vi.unstubAllGlobals());

function monta(itens: QueueItem[]) {
  return render(<ChatView cfg={cfg} session={sessao} onAbrirFila={vi.fn()} credencial={{ itens, onDecidido: vi.fn() }} />);
}

describe("cadeado de credencial só com pedido pendente (plano 41)", () => {
  it("sem pedido pendente o cadeado não aparece", () => {
    monta([]);
    expect(screen.getByTestId("compositor")).toBeTruthy();
    expect(screen.queryByTestId("botao-credencial")).toBeNull();
  });

  it("pedido de outra sessão não acende o cadeado daqui", () => {
    monta([pedidoCred({ session_id: "outra" })]);
    expect(screen.queryByTestId("botao-credencial")).toBeNull();
  });

  it("com pedido pendente aparece e leva ao cartão seguro do MESMO item (foco no campo do valor)", async () => {
    monta([pedidoCred()]);
    const cadeado = screen.getByTestId("botao-credencial");
    await userEvent.click(cadeado);
    const cartao = screen.getByTestId("credencial-pendente");
    expect(cartao.contains(document.activeElement)).toBe(true);
    expect(screen.queryByTestId("painel-credencial")).toBeNull(); // não abre um 2º formulário solto
  });

  it("resolvido o pedido, o cadeado some de novo", () => {
    const { rerender } = monta([pedidoCred()]);
    expect(screen.getByTestId("botao-credencial")).toBeTruthy();
    rerender(<ChatView cfg={cfg} session={sessao} onAbrirFila={vi.fn()} credencial={{ itens: [], onDecidido: vi.fn() }} />);
    expect(screen.queryByTestId("botao-credencial")).toBeNull();
  });

  it("menu +: 'Mandar credencial' sem pedido abre o painel seguro", async () => {
    const u = userEvent.setup();
    monta([]);
    await u.click(screen.getByTestId("botao-anexar"));
    await u.click(await screen.findByTestId("menu-credencial"));
    await waitFor(() => expect(screen.getByTestId("painel-credencial")).toBeTruthy());
    expect(screen.queryByTestId("menu-anexo")).toBeNull(); // o menu fecha
  });

  it("menu +: com pedido pendente leva ao mesmo cartão do cadeado", async () => {
    const u = userEvent.setup();
    monta([pedidoCred()]);
    await u.click(screen.getByTestId("botao-anexar"));
    await u.click(await screen.findByTestId("menu-credencial"));
    await waitFor(() => expect(screen.getByTestId("credencial-pendente").contains(document.activeElement)).toBe(true));
    expect(screen.queryByTestId("painel-credencial")).toBeNull();
  });

  it("celular: nem cadeado nem item no menu (o valor só se digita no Mac)", async () => {
    const u = userEvent.setup();
    render(<ChatView cfg={cfg} session={sessao} celular onAbrirFila={vi.fn()} credencial={{ itens: [pedidoCred()], onDecidido: vi.fn() }} />);
    expect(screen.queryByTestId("botao-credencial")).toBeNull();
    await u.click(screen.getByTestId("botao-anexar"));
    expect(screen.queryByTestId("menu-credencial")).toBeNull();
  });
});
