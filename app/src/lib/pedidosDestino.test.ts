// Plano 175: inventário tipo de item da fila × destino no chat. Cada tipo do daemon (api.Queue*) tem linha aqui.
import { describe, expect, it } from "vitest";
import type { QueueItem, Session } from "@contrato/types";
import { destinoDoPedido, pedidosDaFaixa } from "./pedidosDestino";

const sessao = (o: Partial<Session>): Session => ({ id: "s1", status: "parada", mode: "chat", agent: "claude", ...o }) as Session;
const item = (kind: string, o: Partial<QueueItem> = {}): QueueItem => ({ id: `i-${kind}`, session_id: "s1", kind, status: "pendente", risk: "baixo", command: "x", ...o }) as QueueItem;
const TIPOS = ["aprovacao", "pergunta", "plano", "pedido_orquestradora", "virar_orquestradora", "automacao", "pasta_externa", "credencial"];

describe("destinoDoPedido", () => {
  it.each(TIPOS)("sessão em chat: %s aparece no chat da própria sessão", (k) => {
    expect(destinoDoPedido(item(k), { s1: sessao({}) })).toEqual({ onde: "chat", sessaoId: "s1" });
  });
  it.each([
    ["aprovacao", "faixa-terminal"],
    ["pergunta", "chat"], // responde no terminal
    ["plano", "chat"],
    ["pedido_orquestradora", "faixa-terminal"],
    ["virar_orquestradora", "faixa-terminal"],
    ["automacao", "faixa-terminal"],
    ["pasta_externa", "faixa-terminal"],
    ["credencial", "faixa-terminal"],
  ])("sessão em terminal: %s → %s", (k, onde) => {
    expect(destinoDoPedido(item(k), { s1: sessao({ mode: "terminal" }) }).onde).toBe(onde);
  });
  it.each(TIPOS)("sessão encerrada com mãe viva: %s vai ao chat da mãe", (k) => {
    const m = { m1: sessao({ id: "m1" }), s1: sessao({ status: "encerrada", parent_id: "m1" }) };
    expect(destinoDoPedido(item(k), m)).toEqual({ onde: "chat-mae", sessaoId: "m1" });
  });
  it.each(TIPOS)("sem sessão nem mãe: %s vai para a linha no topo de Sessões", (k) => {
    expect(destinoDoPedido(item(k), {})).toEqual({ onde: "topo-sessoes" });
    expect(destinoDoPedido(item(k), { s1: sessao({ status: "encerrada" }) })).toEqual({ onde: "topo-sessoes" });
  });
});

describe("pedidosDaFaixa", () => {
  const mapa = { s1: sessao({ mode: "terminal" }), s2: sessao({ id: "s2", status: "encerrada" }) };
  const pend = [item("aprovacao"), item("pergunta", { id: "p" }), item("automacao", { id: "o", session_id: "s2" }), item("aprovacao", { id: "f", status: "aprovado" })];
  it("faixa da sessão em terminal só leva o que se decide por cartão e está pendente", () => {
    expect(pedidosDaFaixa(pend, mapa, "s1").map((i) => i.id)).toEqual(["i-aprovacao"]);
  });
  it("topo de Sessões leva só o que não tem sessão viva nem mãe", () => {
    expect(pedidosDaFaixa(pend, mapa, null).map((i) => i.id)).toEqual(["o"]);
  });
});
