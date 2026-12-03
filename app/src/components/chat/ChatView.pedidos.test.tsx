// Plano 41 (bug do dono 30/11): a orquestradora chamou criar_sessao numa pasta fora da área; o item pasta_externa DELA foi para a
// fila, mas o chat dela não mostrou cartão e a linha dizia "Criou a sessão ✓". Aqui: a mesma fila do app entra no ChatView, o cartão
// aparece no chat da sessão, decide pela rota da fila e a linha da ferramenta diz "aguardando você" e depois o resultado.
import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent, QueueItem, Session } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO } from "@/lib/chat/estado";

const ITEM = "01a22f06-6b22-7314-81a3-4dc845527b13";
const SAIDA = `aguardando o dono: o repositório /Users/x/podium fica fora da sua pasta e precisa da aprovação dele (item ${ITEM} na fila Precisa de você). Nenhuma executora foi aberta.`;
const ev: ChatEvent = { seq: 1, ts: "2026-12-01T00:34:39Z", turn: 1, kind: "tool", tool: { id: "c1", name: "mcp__podium__criar_sessao", input: { titulo: "PLANO 41" }, status: "ok", output: SAIDA } };
const estado = aplicarVarios(ESTADO_VAZIO, [ev]);

vi.mock("@/hooks/useChat", () => ({
  useChat: () => ({
    estado, conexao: "conectado", fila: [], erro: null, limparErro: vi.fn(), temMais: false, carregandoMais: false,
    carregarMais: vi.fn(), enviar: vi.fn(), cancelarFila: vi.fn(), reenviar: vi.fn(), parar: vi.fn(), interromperEEnviarFila: vi.fn(),
    parando: false, decidir: vi.fn(), decidirItem: vi.fn(),
  }),
}));
vi.mock("./Compositor", () => ({ Compositor: () => <div data-testid="compositor" /> }));
vi.mock("@/components/artifacts/useAlimentarArtifacts", () => ({ useAlimentarArtifacts: () => {} }));

import { ChatView } from "./ChatView";

const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const S = "01a22ba6-f028-7320-a25e-72db32de1a5c";
const sessao = { id: S, title: "Painel artifact - Podium", status: "ativa", agent: "claude", mode: "chat" } as unknown as Session;
const item = (p: Partial<QueueItem> = {}): QueueItem =>
  ({ id: ITEM, session_id: S, kind: "pasta_externa", command: "/Users/x/podium", risk: "medio", preview: "A orquestradora quer abrir executoras neste repositório, fora da pasta dela.", status: "pendente", reason: "", created_at: "2026-12-01T00:34:39Z", expires_at: null, decided_at: null, ...p }) as QueueItem;

afterEach(() => vi.unstubAllGlobals());

describe("pedido da sessão no próprio chat (plano 41)", () => {
  it("pasta_externa pendente: cartão no chat da sessão e a linha do criar_sessao 'aguardando você'", () => {
    render(<ChatView cfg={cfg} session={sessao} fila={{ pendentes: [item()], onDecidido: vi.fn() }} />);
    const rolagem = screen.getByTestId("chat-rolagem");
    const cartao = within(rolagem).getByTestId("pedido-pendente");
    expect(within(cartao).getByTestId("pedido-o-que").textContent).toBe("/Users/x/podium");
    expect(within(cartao).getByRole("button", { name: "Aprovar" })).toBeEnabled();
    expect(within(cartao).getByRole("button", { name: "Recusar" })).toBeEnabled();
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("aguardando você");
  });

  it("pedido de outra sessão não aparece aqui", () => {
    render(<ChatView cfg={cfg} session={sessao} fila={{ pendentes: [item({ session_id: "outra" })], onDecidido: vi.fn() }} />);
    expect(screen.queryByTestId("pedido-pendente")).toBeNull();
    expect(screen.queryByTestId("pedido-da-ferramenta")).toBeNull();
  });

  it("Aprovar decide o MESMO item pela rota da fila, uma vez, e devolve o item ao app", async () => {
    const aprovado = item({ status: "aprovado", reason: "dono", decided_by: "dono" });
    const f = vi.fn(async () => new Response(JSON.stringify(aprovado), { status: 200, headers: { "content-type": "application/json" } }));
    vi.stubGlobal("fetch", f);
    const onDecidido = vi.fn();
    render(<ChatView cfg={cfg} session={sessao} fila={{ pendentes: [item()], onDecidido }} />);
    await userEvent.click(screen.getByRole("button", { name: "Aprovar" }));
    await waitFor(() => expect(onDecidido).toHaveBeenCalledWith(aprovado));
    // o ChatView também lê os pedidos salvos ao montar: conta só as chamadas de decidir
    const decide = f.mock.calls.filter((c) => String((c as unknown[])[0]).includes("/v1/queue/"));
    expect(decide).toHaveLength(1);
    expect(String((decide[0] as unknown[])[0])).toContain(`/v1/queue/${ITEM}/decide`);
    expect(JSON.parse(String(((decide[0] as unknown[])[1] as RequestInit).body))).toMatchObject({ decision: "aprovar" });
  });

  it("decidido (na fila ou aqui): o cartão some e a linha mostra o resultado", () => {
    render(<ChatView cfg={cfg} session={sessao} fila={{ pendentes: [], decididos: [item({ status: "negado", reason: "dono", decided_by: "dono" })], onDecidido: vi.fn() }} />);
    expect(screen.queryByTestId("pedido-pendente")).toBeNull();
    fireEvent.click(screen.getByTestId("resumo-ferramentas")); // plano 172: decidido, o grupo volta a ficar recolhido
    expect(screen.getByTestId("pedido-da-ferramenta").textContent).toBe("recusado por você");
  });
});
