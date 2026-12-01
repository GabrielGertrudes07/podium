// Plano 111: pedidos salvos (atalhos /pedido do compositor) e "Enviar para…" (repassar o trecho a outra sessão viva).
import type { PedidoSalvo, Session } from "@contrato/types";

/** `/re` → pedidos cujo atalho começa por "re". Só vale com a barra no começo do texto e sem espaço depois. */
export function pedidosPara(texto: string, lista: PedidoSalvo[]): PedidoSalvo[] {
  const m = /^\/([\w-]*)$/.exec(texto);
  if (!m) return [];
  const p = m[1].toLowerCase();
  return lista.filter((x) => x.atalho.toLowerCase().startsWith(p));
}

/** O que entra no campo ao escolher o pedido: o texto já preenchido pelo daemon (variáveis sem valor continuam escritas). */
export function textoDoPedido(p: PedidoSalvo): string {
  return p.preenchido ?? p.texto;
}

/** Sessões que podem receber o trecho: vivas (não encerradas) e diferentes da de origem. */
export function sessoesDeDestino(lista: Session[], origemId: string): Session[] {
  return lista.filter((s) => s.id !== origemId && s.status !== "encerrada" && !s.ended_at);
}

/** Marca o trecho com a origem, para a sessão de destino saber de onde veio. */
export function textoRepassado(tituloOrigem: string, trecho: string): string {
  return `repassado de ${tituloOrigem}:\n\n${trecho.trim()}`;
}
