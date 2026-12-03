// Plano 175: com a aba Fila fora, todo item da fila precisa aparecer em algum lugar. Esta é a tabela (tipo de item → destino).
import type { QueueItem, Session } from "@contrato/types";

/** Onde o pedido aparece: no chat da própria sessão; na faixa de pedidos da sessão em terminal; no chat da mãe; ou na linha do topo de Sessões. */
export type DestinoPedido =
  | { onde: "chat"; sessaoId: string }
  | { onde: "faixa-terminal"; sessaoId: string }
  | { onde: "chat-mae"; sessaoId: string }
  | { onde: "topo-sessoes" };

/** Tipos que o dono decide por cartão (no chat ou na faixa). `pergunta` e `plano` só existem como cartão da conversa (ask). */
export const KINDS_DECIDIVEIS_NA_FAIXA: ReadonlySet<string> = new Set(["aprovacao", "virar_orquestradora", "pasta_externa", "pedido_orquestradora", "automacao", "credencial"]);

export function destinoDoPedido(item: QueueItem, sessoes: Record<string, Session>): DestinoPedido {
  const s = sessoes[item.session_id];
  if (!s || s.status === "encerrada") {
    // sem sessão viva: o chat da mãe (se a dona do item tiver mãe viva) ou a linha no topo de Sessões
    const mae = s?.parent_id ? sessoes[s.parent_id] : undefined;
    return mae && mae.status !== "encerrada" ? { onde: "chat-mae", sessaoId: mae.id } : { onde: "topo-sessoes" };
  }
  if (s.mode === "chat") return { onde: "chat", sessaoId: s.id };
  // terminal: pergunta se responde no terminal; o resto vira a faixa de pedidos acima dele
  return KINDS_DECIDIVEIS_NA_FAIXA.has(item.kind) ? { onde: "faixa-terminal", sessaoId: s.id } : { onde: "chat", sessaoId: s.id };
}

/** Pedidos pendentes que ficam na faixa de uma sessão (terminal própria, ou mãe de sessão encerrada) ou no topo de Sessões (`sessaoId` null). */
export function pedidosDaFaixa(pendentes: QueueItem[], sessoes: Record<string, Session>, sessaoId: string | null): QueueItem[] {
  return pendentes.filter((i) => {
    if (i.status !== "pendente") return false;
    const d = destinoDoPedido(i, sessoes);
    if (sessaoId === null) return d.onde === "topo-sessoes";
    return (d.onde === "faixa-terminal" || d.onde === "chat-mae") && d.sessaoId === sessaoId;
  });
}
