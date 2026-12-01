// Plano 41 (bug do dono 30/11): a orquestradora "Painel artifact - Podium" (modo chat) chamou criar_sessao numa pasta fora da área;
// o daemon criou o item pasta_externa da PRÓPRIA sessão, que foi para a fila, mas o chat dela não mostrou cartão nenhum.
import { describe, expect, it } from "vitest";
import type { QueueItem } from "@contrato/types";
import { pedido } from "@/test/fixtures";
import { pedidosNoChat } from "./queue";

const S = "01a22ba6-f028-7320-a25e-72db32de1a5c";
const OUTRA = "01a22f05-a7b9-7249-98cd-f0c7e832f5b9";

describe("pedidosNoChat: todo pedido ao dono gerado pela sessão vira cartão no chat dela", () => {
  const tabela: { nome: string; item: Partial<QueueItem>; quer: boolean }[] = [
    { nome: "pasta_externa (o caso relatado: criar_sessao fora da área)", item: { kind: "pasta_externa", command: "/Users/x/Projetos/Exemplo/podium", risk: "medio" }, quer: true },
    { nome: "pedido_orquestradora (pedir_ao_dono)", item: { kind: "pedido_orquestradora", command: "posso abrir a 9ª executora?" }, quer: true },
    { nome: "virar_orquestradora (tornar_orquestradora, já coberto pelo #128)", item: { kind: "virar_orquestradora", command: "duas frentes" }, quer: true },
    { nome: "automacao (o daemon pergunta sobre esta sessão)", item: { kind: "automacao", command: "Encerrar a sessão quando terminar" }, quer: true },
    // estes já têm cartão próprio no chat (ask do agente, ou o cadeado da credencial): repetir seria um 2º cartão do mesmo item
    { nome: "aprovacao (cartão do ask)", item: { kind: "aprovacao" }, quer: false },
    { nome: "pergunta (cartão do ask)", item: { kind: "pergunta" }, quer: false },
    { nome: "plano (cartão do ask)", item: { kind: "plano" }, quer: false },
    { nome: "credencial (cartão próprio)", item: { kind: "credencial" }, quer: false },
  ];
  it.each(tabela)("$nome", ({ item, quer }) => {
    const it = pedido({ session_id: S, ...item });
    expect(pedidosNoChat([it], S).map((i) => i.id)).toEqual(quer ? [it.id] : []);
  });

  it("pedido de outra sessão não aparece neste chat", () => {
    expect(pedidosNoChat([pedido({ session_id: OUTRA, kind: "pasta_externa" })], S)).toEqual([]);
  });

  it("decidido não aparece (some no chat quando some da fila)", () => {
    expect(pedidosNoChat([pedido({ session_id: S, kind: "pasta_externa", status: "aprovado" })], S)).toEqual([]);
  });
});
