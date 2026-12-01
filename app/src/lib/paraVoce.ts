import type { DaemonStatus, QueueItem, Session } from "@contrato/types";

/** O que a tela "Para você" junta (plano 93): só lê o que a API já expõe. */
export interface ItensParaVoce {
  /** Pedidos da fila (aprovações, perguntas, cartões trocar_orquestradora/continuar_sessao…). */
  pedidos: QueueItem[];
  /** Sessões `precisa_voce` que NÃO têm pedido pendente próprio (a que tem já aparece como o pedido; não duplica). */
  sessoes: Session[];
  /** Há binário novo instalado esperando o reinício. */
  reinicioPendente: boolean;
  /** Há sessão `ativa`: reiniciar agora perderia o turno dela. */
  reinicioBloqueado: boolean;
  /** Soma do que espera o dono (contador da aba). */
  total: number;
}

export function itensParaVoce(pedidos: QueueItem[], sessoes: Session[], status: DaemonStatus | null): ItensParaVoce {
  const comPedido = new Set(pedidos.map((p) => p.session_id));
  const soSessao = sessoes.filter((s) => s.status === "precisa_voce" && !comPedido.has(s.id));
  const pendente = !!status?.restart_pending;
  // O bloqueio vem da lista de sessões (ao vivo, por evento) E do status do daemon (foto de até 30 s): vale o mais cauteloso.
  const bloqueado = sessoes.some((s) => s.status === "ativa") || !!status?.restart_blocked;
  return { pedidos, sessoes: soSessao, reinicioPendente: pendente, reinicioBloqueado: bloqueado, total: pedidos.length + soSessao.length + (pendente ? 1 : 0) };
}
