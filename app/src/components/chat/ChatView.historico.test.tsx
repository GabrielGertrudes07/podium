// Plano 199: o chat da sessão rotacionada mostra, acima das mensagens dela, a conversa da anterior com o divisor "Trocou de sessão".
// Sessão que não nasceu de outra não ganha nada disso. Nada do histórico é enviado: o useChat (que envia ao agente) não é chamado.
import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ChatEvent, Session } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO } from "@/lib/chat/estado";

const estadoNova = aplicarVarios(ESTADO_VAZIO, [{ seq: 1, ts: "2026-12-02T18:00:00Z", turn: 1, kind: "message", role: "assistant", blocks: [{ type: "text", text: "mensagem da sessão nova" }] }]);
const enviar = vi.fn();
vi.mock("@/hooks/useChat", () => ({
  useChat: () => ({
    estado: estadoNova, conexao: "conectado", fila: [], erro: null, limparErro: vi.fn(), temMais: false, carregandoMais: false,
    carregarMais: vi.fn(), enviar, cancelarFila: vi.fn(), parar: vi.fn(), pararEEnviarFila: vi.fn(), parando: false, decidir: vi.fn(), decidirItem: vi.fn(),
  }),
}));
vi.mock("./Compositor", () => ({ Compositor: () => <div data-testid="compositor" /> }));
vi.mock("@/components/artifacts/useAlimentarArtifacts", () => ({ useAlimentarArtifacts: () => {} }));

import { ChatView } from "./ChatView";

const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const json = (o: unknown) => new Response(JSON.stringify(o), { status: 200, headers: { "content-type": "application/json" } });
const antiga: { events: ChatEvent[] } = { events: [{ seq: 1, ts: "2026-12-02T16:00:00Z", turn: 1, kind: "message", role: "assistant", blocks: [{ type: "text", text: "fala da sessão antiga" }] }] };
const sessao = (p: Partial<Session> = {}) => ({ id: "nova", title: "PLANO 9 (continuação)", status: "ativa", agent: "claude", mode: "chat", renewed_from: "velha", ...p }) as unknown as Session;

function daemon() {
  const f = vi.fn(async (u: string | URL | Request, init?: RequestInit) => {
    const url = String(u);
    if (init?.method && init.method !== "GET") return json({});
    if (url.endsWith("/anteriores")) return json({ items: [{ id: "velha", title: "PLANO 9", para_id: "nova", para_title: "PLANO 9 (continuação)", trocou_em: "2026-12-02T17:05:00Z", motivo: "contexto", disponivel: true }] });
    if (url.includes("/v1/sessions/velha/conversation")) return json(antiga);
    return json([]); // pedidos salvos e afins
  });
  vi.stubGlobal("fetch", f);
  return f;
}
afterEach(() => vi.unstubAllGlobals());

describe("ChatView com histórico da sessão anterior (plano 199)", () => {
  it("renderiza a conversa antiga ACIMA do divisor e da conversa da nova, sob demanda", async () => {
    const f = daemon();
    render(<ChatView cfg={cfg} session={sessao()} />);
    const rolagem = screen.getByTestId("chat-rolagem");
    await within(rolagem).findByTestId("divisor-troca-sessao");
    expect(within(rolagem).queryByText("fala da sessão antiga")).toBeNull(); // ainda não pediu
    await userEvent.click(within(rolagem).getByTestId("historico-abrir"));
    await within(rolagem).findByText("fala da sessão antiga");
    const txt = rolagem.textContent ?? "";
    expect([txt.indexOf("fala da sessão antiga"), txt.indexOf("Trocou de sessão"), txt.indexOf("mensagem da sessão nova")].every((i, k, a) => i >= 0 && (k === 0 || i > a[k - 1]!))).toBe(true);
    // nada foi enviado: o useChat.enviar não rodou e o app só fez GET
    expect(enviar).not.toHaveBeenCalled();
    expect(f.mock.calls.every((c) => ((c[1] as RequestInit | undefined)?.method ?? "GET") === "GET")).toBe(true);
  });

  it("sessão que não veio de outra: sem divisor e sem consulta à cadeia", async () => {
    const f = daemon();
    render(<ChatView cfg={cfg} session={sessao({ renewed_from: null })} />);
    await screen.findByText("mensagem da sessão nova");
    expect(screen.queryByTestId("divisor-troca-sessao")).toBeNull();
    expect(f.mock.calls.some((c) => String(c[0]).includes("/anteriores"))).toBe(false);
  });
});
