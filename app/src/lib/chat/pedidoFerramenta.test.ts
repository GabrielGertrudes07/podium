import { describe, expect, it } from "vitest";
import type { QueueItem } from "@contrato/types";
import { pedidoDaFerramenta, textoDoPedido, type FerramentaComPedido } from "./pedidoFerramenta";

const it_ = (p: Partial<QueueItem>): QueueItem =>
  ({ id: "q1", session_id: "s1", kind: "pedido_orquestradora", command: "x", risk: "baixo", preview: "", status: "pendente", reason: "", created_at: "2026-12-01T00:00:00Z", expires_at: null, decided_at: null, ...p }) as QueueItem;
const f = (name: string, status: FerramentaComPedido["status"], output = ""): FerramentaComPedido => ({ name, status, output });

describe("pedidoDaFerramenta", () => {
  const tabela: { nome: string; f: FerramentaComPedido; itens: QueueItem[]; quer: string | undefined }[] = [
    { nome: "resposta cita o id (criar_sessao fora da pasta)", f: f("mcp__podium__criar_sessao", "ok", "aguardando o dono … item q9 na fila"), itens: [it_({ id: "q9", kind: "pasta_externa" })], quer: "q9" },
    { nome: "pedir_ao_dono rodando + pedido_orquestradora pendente", f: f("mcp__podium__pedir_ao_dono", "running"), itens: [it_({ id: "q2" })], quer: "q2" },
    { nome: "tornar_orquestradora rodando + virar pendente", f: f("mcp__podium__tornar_orquestradora", "running"), itens: [it_({ id: "q3", kind: "virar_orquestradora" })], quer: "q3" },
    { nome: "vários pendentes do tipo: o mais novo", f: f("mcp__podium__pedir_ao_dono", "running"), itens: [it_({ id: "velho", created_at: "2026-12-01T00:00:00Z" }), it_({ id: "novo", created_at: "2026-12-01T00:05:00Z" })], quer: "novo" },
    { nome: "criar_sessao rodando não casa por tipo (outra criar_sessao não vira 'aguardando')", f: f("mcp__podium__criar_sessao", "running"), itens: [it_({ id: "q4", kind: "pasta_externa" })], quer: undefined },
    { nome: "pedir_ao_dono já terminado sem citar id: sem ligação", f: f("mcp__podium__pedir_ao_dono", "ok", "aprovado"), itens: [it_({ id: "q5" })], quer: undefined },
    { nome: "ferramenta de fora do Podium nunca liga, mesmo citando o id", f: f("Bash", "ok", "q6"), itens: [it_({ id: "q6" })], quer: undefined },
    { nome: "tipo errado para a ferramenta", f: f("mcp__podium__tornar_orquestradora", "running"), itens: [it_({ id: "q7", kind: "pedido_orquestradora" })], quer: undefined },
  ];
  it.each(tabela)("$nome", ({ f, itens, quer }) => {
    expect(pedidoDaFerramenta(f, itens)?.id).toBe(quer);
  });
});

describe("textoDoPedido", () => {
  const tabela: { p: Partial<QueueItem>; texto: string }[] = [
    { p: { status: "pendente" }, texto: "aguardando você" },
    { p: { status: "aprovado", reason: "dono", decided_by: "dono" }, texto: "aprovado por você" },
    { p: { status: "aprovado", reason: "dono", decided_by: "orquestradora:abc" }, texto: "aprovado pela orquestradora" },
    { p: { status: "negado", reason: "dono", decided_by: "dono" }, texto: "recusado por você" },
    { p: { status: "negado", reason: "expirou" }, texto: "venceu sem resposta" },
    { p: { status: "negado", reason: "sessao_encerrada" }, texto: "cancelado: a sessão terminou" },
    { p: { status: "negado", reason: "daemon_reiniciou" }, texto: "cancelado: o daemon reiniciou" },
  ];
  it.each(tabela)("$texto", ({ p, texto }) => {
    expect(textoDoPedido(it_(p)).texto).toBe(texto);
  });
});
