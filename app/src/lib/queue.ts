// Regras puras da fila "Precisa de você" (plano 05). Sem React, testáveis.
// O cliente nunca decide por heurística: só mostra o que o daemon classificou e envia a decisão do dono.
import type { Decision, PodiumEvent, QueueItem, Risk } from "@contrato/types";
import { ApiError } from "./api";

export interface RiscoInfo {
  /** Texto curto: o risco nunca é só cor nem só ícone (DESIGN.md). */
  rotulo: string;
  /** Glifo de texto: formas diferentes para o risco aparecer também em preto e branco. */
  icone: string;
  explicacao: string;
}

export const RISCO: Record<Risk, RiscoInfo> = {
  baixo: { rotulo: "Risco baixo", icone: "●", explicacao: "Só leitura ou alteração local fácil de desfazer." },
  medio: { rotulo: "Risco médio", icone: "▲", explicacao: "Altera arquivos ou chama um serviço de fora." },
  alto: { rotulo: "Risco alto", icone: "⬣", explicacao: "Apaga, sobrescreve, publica ou mexe em credenciais: difícil de desfazer." },
};

export const MOTIVO_TEXTO: Record<string, string> = {
  dono: "decidido por você",
  expirou: "expirou sem resposta e foi negado",
  sessao_encerrada: "a sessão terminou e o pedido foi negado",
  daemon_reiniciou: "o daemon reiniciou e o pedido foi cancelado (não foi você); a sessão pede de novo",
  terminal: "respondido no terminal da sessão",
};

export function motivoTexto(reason: string, kind?: string): string {
  if (kind === "virar_orquestradora" && reason === "expirou") return "o pedido para virar orquestradora venceu sem resposta: a sessão continua sozinha";
  return MOTIVO_TEXTO[reason] ?? reason;
}

/** Pedido de uma sessão para virar orquestradora (plano 71): tem cartão próprio, com botões que dizem o que fazem. */
export function ehVirar(it: QueueItem): boolean {
  return it.kind === "virar_orquestradora";
}

/**
 * Plano 41: tipos de pedido que viram cartão no chat da própria sessão por aqui (o MESMO item da fila; decidir num lugar fecha no outro).
 * Ficam de fora os que já têm cartão próprio no chat: aprovacao, pergunta e plano chegam como `ask` do agente, e credencial tem o
 * cartão com o formulário seguro. Repetir esses seria um 2º cartão do mesmo item.
 */
const KINDS_NO_CHAT: ReadonlySet<string> = new Set(["virar_orquestradora", "pasta_externa", "pedido_orquestradora", "automacao"]);

/** Pedidos pendentes desta sessão que viram cartão no próprio chat. */
export function pedidosNoChat(pendentes: QueueItem[], sessionId: string): QueueItem[] {
  return pendentes.filter((i) => i.session_id === sessionId && i.status === "pendente" && KINDS_NO_CHAT.has(i.kind));
}

/** Só aprovação e pedido da orquestradora entram na seleção em lote; "virar orquestradora" e credencial se decidem no próprio cartão. */
export function emLote(it: QueueItem): boolean {
  return decidivel(it) && !ehVirar(it) && it.kind !== "credencial";
}

/** Pergunta aparece na fila, mas só se responde na sessão (terminal ou cartão da conversa): o daemon devolve 400 se tentar decidir daqui. */
export function decidivel(it: QueueItem): boolean {
  return it.kind !== "pergunta" && it.status === "pendente";
}

/** Risco alto (de pedido de aprovação) exige a segunda confirmação, num pedido só ou em lote. */
export function exigeConfirmacaoExtra(items: QueueItem[], decision: Decision): boolean {
  return decision === "aprovar" && items.some((i) => i.risk === "alto");
}

export function contaPorRisco(items: QueueItem[]): Record<Risk, number> {
  const r: Record<Risk, number> = { baixo: 0, medio: 0, alto: 0 };
  for (const i of items) r[i.risk]++;
  return r;
}

/** Fila na ordem em que chegou (a mais antiga primeiro: é a que está esperando há mais tempo). */
export function ordena(items: QueueItem[]): QueueItem[] {
  return [...items].sort((a, b) => (a.created_at < b.created_at ? -1 : a.created_at > b.created_at ? 1 : a.id < b.id ? -1 : 1));
}

export interface FilaEstado {
  pendentes: QueueItem[];
  /** Fechados sem a decisão do dono (expirou, sessão encerrada, terminal…): os últimos, para ele saber o que aconteceu. */
  fechados: QueueItem[];
  /**
   * Plano 41: os últimos itens decididos (por qualquer motivo), vindos dos mesmos eventos queue.decided. Só para o chat mostrar o
   * resultado na linha da ferramenta que fez o pedido; não é fonte de verdade (some ao recarregar o app).
   */
  decididos?: QueueItem[];
}

export const MAX_DECIDIDOS = 50;

export const MAX_FECHADOS = 5;

export const FILA_VAZIA: FilaEstado = { pendentes: [], fechados: [] };

export function daLista(items: QueueItem[]): FilaEstado {
  return { pendentes: ordena(items.filter((i) => i.status === "pendente")), fechados: [] };
}

/** Aplica queue.added/queue.decided. Evento repetido ou fora de ordem não duplica nem reabre item. */
export function aplicaEvento(s: FilaEstado, ev: PodiumEvent): FilaEstado {
  if (ev.type !== "queue.added" && ev.type !== "queue.decided") return s;
  const it = ev.data;
  const sem = s.pendentes.filter((p) => p.id !== it.id);
  if (it.status === "pendente") {
    // queue.added atrasado depois da decisão: o item já está fechado, não volta para a fila.
    if (s.fechados.some((f) => f.id === it.id) || s.decididos?.some((d) => d.id === it.id)) return s;
    return { ...s, pendentes: ordena([...sem, it]) };
  }
  const fechados =
    it.reason && it.reason !== "dono" && !s.fechados.some((f) => f.id === it.id) ? [it, ...s.fechados].slice(0, MAX_FECHADOS) : s.fechados;
  const decididos = [it, ...(s.decididos ?? []).filter((d) => d.id !== it.id)].slice(0, MAX_DECIDIDOS);
  return { pendentes: sem, fechados, decididos };
}

export type ResultadoItem = { id: string; ok: true; item: QueueItem } | { id: string; ok: false; conflito: boolean; mensagem: string };

export interface ResumoLote {
  decididos: number;
  /** Já tinham sido decididos em outro lugar (409): não é falha, só não mudou nada agora. */
  jaDecididos: number;
  falhas: number;
  resultados: ResultadoItem[];
}

type DecideApi = { decideQueue(id: string, decision: Decision): Promise<QueueItem> };

/**
 * Decide um a um (o daemon é a fonte da verdade e cada decisão é idempotente). Um item falhar não desfaz
 * os outros nem para o lote. Sem tentativa automática: repetir é uma ação do dono.
 */
export async function decideLote(api: DecideApi, ids: string[], decision: Decision): Promise<ResumoLote> {
  const resultados: ResultadoItem[] = [];
  for (const id of ids) {
    try {
      resultados.push({ id, ok: true, item: await api.decideQueue(id, decision) });
    } catch (e) {
      const status = e instanceof ApiError ? e.status : 0;
      resultados.push({ id, ok: false, conflito: status === 409, mensagem: (e as Error).message || "Erro desconhecido." });
    }
  }
  return {
    decididos: resultados.filter((r) => r.ok).length,
    jaDecididos: resultados.filter((r) => !r.ok && r.conflito).length,
    falhas: resultados.filter((r) => !r.ok && !r.conflito).length,
    resultados,
  };
}

export function textoResumo(r: ResumoLote, decision: Decision): string {
  const verbo = decision === "aprovar" ? "aprovado" : "negado";
  const partes = [`${r.decididos} ${verbo}${r.decididos === 1 ? "" : "s"}`];
  if (r.jaDecididos) partes.push(`${r.jaDecididos} já ${r.jaDecididos === 1 ? "estava decidido" : "estavam decididos"} em outro lugar`);
  if (r.falhas) partes.push(`${r.falhas} com falha (continuam na fila)`);
  return partes.join(" · ");
}
