// Plano 281: o chat não mostra mais a faixa de cache frio.
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import type { Session } from "@contrato/types";
import { aplicarVarios, ESTADO_VAZIO } from "@/lib/chat/estado";

const h = vi.hoisted(() => ({ fila: [] as { id: string; texto: string; anexos: [] }[], rodando: true, cancelarFila: vi.fn(), pararEEnviarFila: vi.fn(), inserirTexto: vi.fn() }));
vi.mock("@/hooks/useChat", () => ({
  useChat: () => ({
    estado: { ...aplicarVarios(ESTADO_VAZIO, []), rodando: h.rodando }, conexao: "conectado", fila: h.fila, erro: null, limparErro: vi.fn(), temMais: false, carregandoMais: false,
    carregarMais: vi.fn(), enviar: vi.fn(), cancelarFila: h.cancelarFila, reenviar: vi.fn(), parar: vi.fn(), pararEEnviarFila: h.pararEEnviarFila,
    parando: false, decidir: vi.fn(), decidirItem: vi.fn(),
  }),
}));
vi.mock("./Compositor", async () => {
  const React = await import("react");
  return { Compositor: React.forwardRef((_p: unknown, ref: React.Ref<unknown>) => { React.useImperativeHandle(ref, () => ({ inserirTexto: h.inserirTexto, receberArquivos: vi.fn() })); return <div data-testid="compositor" />; }) };
});
vi.mock("@/components/artifacts/useAlimentarArtifacts", () => ({ useAlimentarArtifacts: () => {} }));

import { ChatView } from "./ChatView";

const cfg = { addr: "http://127.0.0.1:1", token: "t" } as never;
const sessao = { id: "01a22ba6-f028-7320-a25e-72db32de1a5c", title: "t", status: "parada", agent: "claude", mode: "chat", context_tokens: 200000, cache_frio_desde: "2020-01-01T00:00:00Z", custo_retomar_usd: 3.2 } as unknown as Session;


describe("sem aviso de cache frio (plano 281)", () => {
  it("sessão parada com cache expirado e contexto grande não mostra a faixa nem o texto", () => {
    render(<ChatView cfg={cfg} session={sessao} />);
    expect(screen.getByTestId("compositor")).toBeTruthy();
    expect(screen.queryByTestId("aviso-cache-frio")).toBeNull();
    expect(screen.queryByText(/Cache frio/)).toBeNull();
  });
});
