// Plano 41: liga a linha de uma ferramenta do Podium ao pedido ao dono que ela gerou (o MESMO item da fila), para a linha dizer
// "aguardando você" enquanto ele está pendente e o resultado depois, em vez do ✓ de "concluído".
// Regras puras, sem React. O item vem da fila (eventos queue.added/queue.decided); nada aqui é fonte de verdade.
import type { QueueItem } from "@contrato/types";

/** Ferramenta MCP do Podium que cria cada tipo de pedido e fica ESPERANDO o dono (a linha está rodando enquanto isso). */
const FERRAMENTA_DO_KIND: Record<string, string> = {
  virar_orquestradora: "mcp__podium__tornar_orquestradora",
  pedido_orquestradora: "mcp__podium__pedir_ao_dono",
  credencial: "mcp__podium__pedir_credencial",
  // pasta_externa (criar_sessao) não entra: a ferramenta responde na hora e cita o id; casar por tipo marcaria outra criar_sessao.
};

export interface FerramentaComPedido {
  name: string;
  status: "running" | "ok" | "error" | "waiting";
  output: string;
}

/**
 * O pedido ligado à ferramenta, se houver. Só ferramentas do Podium. Duas formas, nesta ordem:
 * 1. a resposta da ferramenta cita o id do item (criar_sessao fora da pasta responde na hora "aguardando o dono … item <id> …");
 * 2. a ferramenta ainda roda (tornar_orquestradora, pedir_ao_dono, pedir_credencial esperam a decisão) e há pedido pendente do tipo dela.
 * `itens` são os desta sessão: pendentes e decididos conhecidos.
 */
export function pedidoDaFerramenta(f: FerramentaComPedido, itens: QueueItem[]): QueueItem | undefined {
  if (!f.name.startsWith("mcp__podium__") || itens.length === 0) return undefined;
  if (f.output) {
    const citado = itens.find((i) => i.id && f.output.includes(i.id));
    if (citado) return citado;
  }
  if (f.status === "running" || f.status === "waiting") {
    const pendentes = itens.filter((i) => i.status === "pendente" && FERRAMENTA_DO_KIND[i.kind] === f.name);
    return pendentes.sort((a, b) => (a.created_at < b.created_at ? 1 : -1))[0];
  }
  return undefined;
}

export type TomPedido = "espera" | "ok" | "recusado";

/** O que a linha diz sobre o pedido (texto, nunca só cor). */
export function textoDoPedido(it: QueueItem): { texto: string; tom: TomPedido } {
  if (it.status === "pendente") return { texto: "aguardando você", tom: "espera" };
  // decided_by vence: a mãe decide com reason "dono" também (plano 57), e só o decided_by diz quem foi
  const pelaMae = !!it.decided_by?.startsWith("orquestradora:");
  const porVoce = !pelaMae && (it.decided_by === "dono" || it.reason === "dono");
  if (it.status === "aprovado") return { texto: porVoce ? "aprovado por você" : pelaMae ? "aprovado pela orquestradora" : "aprovado", tom: "ok" };
  if (it.reason === "expirou") return { texto: "venceu sem resposta", tom: "recusado" };
  if (it.reason === "sessao_encerrada") return { texto: "cancelado: a sessão terminou", tom: "recusado" };
  if (it.reason === "daemon_reiniciou") return { texto: "cancelado: o daemon reiniciou", tom: "recusado" };
  return { texto: porVoce ? "recusado por você" : pelaMae ? "recusado pela orquestradora" : "recusado", tom: "recusado" };
}
