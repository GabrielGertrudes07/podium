// Plano 167: a fila vira bolhas pendentes no fim da conversa (não mais uma faixa no compositor), com Editar, Cancelar e "Enviar agora".
import { describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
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
const sessao = { id: "01a22ba6-f028-7320-a25e-72db32de1a5c", title: "t", status: "ativa", agent: "claude", mode: "chat" } as unknown as Session;
const montar = () => render(<ChatView cfg={cfg} session={sessao} />);

describe("fila como bolhas (plano 167)", () => {
  it("2 mensagens na fila = 2 bolhas no fim da conversa e nenhuma faixa 'Na fila' no compositor", () => {
    h.fila = [{ id: "m1", texto: "primeira", anexos: [] }, { id: "m2", texto: "segunda", anexos: [] }];
    montar();
    const rolagem = screen.getByTestId("chat-rolagem");
    const bolhas = within(rolagem).getAllByTestId("bolha-fila");
    expect(bolhas.map((b) => b.textContent)).toEqual([expect.stringContaining("primeira"), expect.stringContaining("segunda")]);
    expect(screen.queryByTestId("fila-chat")).toBeNull();
  });

  it("Enviar agora chama a ação do antigo 'Parar e enviar a fila'; Cancelar remove; Editar devolve o texto ao compositor", async () => {
    h.fila = [{ id: "m1", texto: "primeira", anexos: [] }, { id: "m2", texto: "segunda", anexos: [] }];
    const u = userEvent.setup();
    montar();
    await u.click(screen.getByRole("button", { name: /Enviar agora/ }));
    expect(h.pararEEnviarFila).toHaveBeenCalledTimes(1);
    await u.click(screen.getByRole("button", { name: /Cancelar a mensagem na fila: segunda/ }));
    expect(h.cancelarFila).toHaveBeenCalledWith("m2");
    await u.click(screen.getByRole("button", { name: /Editar a mensagem na fila: primeira/ }));
    expect(h.cancelarFila).toHaveBeenCalledWith("m1");
    expect(h.inserirTexto).toHaveBeenCalledWith("primeira");
  });

  it("sem turno rodando não há 'Enviar agora'", () => {
    h.fila = [{ id: "m1", texto: "x", anexos: [] }];
    h.rodando = false;
    montar();
    expect(screen.queryByRole("button", { name: /Enviar agora/ })).toBeNull();
    h.rodando = true;
  });
});
