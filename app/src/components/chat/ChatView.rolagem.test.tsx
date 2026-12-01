// Plano 15: o chat da orquestradora tem UMA região de rolagem; os cartões de esforço entram no fim do log (antes eram um
// segundo bloco rolável abaixo, que espremia a conversa e cortava a roda do mouse).
import { describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import type { Session } from "@contrato/types";
import { ESTADO_VAZIO } from "@/lib/chat/estado";
import { esforco, plano } from "@/test/esforcoFixtures";

vi.mock("@/hooks/useChat", () => ({
  useChat: () => ({
    estado: ESTADO_VAZIO, conexao: "conectado", fila: [], erro: null, limparErro: vi.fn(), temMais: false, carregandoMais: false,
    carregarMais: vi.fn(), enviar: vi.fn(), cancelarFila: vi.fn(), reenviar: vi.fn(), parar: vi.fn(), interromperEEnviarFila: vi.fn(),
    parando: false, decidir: vi.fn(), decidirItem: vi.fn(),
  }),
}));
vi.mock("./Compositor", () => ({ Compositor: () => <div data-testid="compositor" /> }));
vi.mock("@/components/artifacts/useAlimentarArtifacts", () => ({ useAlimentarArtifacts: () => {} }));

import { ChatView } from "./ChatView";

const cfg = { baseUrl: "http://127.0.0.1:1", token: "t" } as never;
const sessao = { id: "s1", status: "ativa", agent: "claude" } as unknown as Session;
const pendente = esforco({ orchestrator_id: "s1", state: "aguardando_aprovacao", pending: "plano", proposal: { version: 1, kind: "plano", plans: [plano(1)], total_usd: 5 } });

describe("ChatView com esforço pendente (plano 15)", () => {
  it("uma só região rolável: o cartão está dentro de chat-rolagem e sem overflow próprio; Aprovar alcançável", () => {
    render(<ChatView cfg={cfg} session={sessao} onAbrirFila={vi.fn()} esforcos={{ lista: [pendente], onAtualizado: vi.fn(), onReload: vi.fn() }} />);
    const rolagem = screen.getByTestId("chat-rolagem");
    const bloco = screen.getByTestId("esforcos-no-chat");
    expect(rolagem.contains(bloco)).toBe(true);
    expect(bloco.className).not.toMatch(/overflow|max-h|overscroll/);
    expect(within(rolagem).getByRole("button", { name: "Aprovar" })).toBeTruthy();
    const roláveis = [...document.querySelectorAll<HTMLElement>("[class*='overflow-y-auto']")].filter((el) => el.closest("[data-testid='chat-view']"));
    expect(roláveis.map((el) => el.dataset.testid)).toEqual(["chat-rolagem"]);
  });
});
