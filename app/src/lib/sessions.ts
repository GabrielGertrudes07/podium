// Reducers e seletores puros da lista de sessões (sem React, testáveis).
import type { Area, PodiumEvent, Session, SessionStatus } from "@contrato/types";
import { preservaGit } from "./git";
import { ordenar } from "./ordem";

export type SessionMap = Record<string, Session>;

export function indexSessions(items: Session[]): SessionMap {
  const m: SessionMap = {};
  for (const s of items) m[s.id] = s;
  return m;
}

/** Aplica um evento de /v1/events ao estado; eventos desconhecidos são ignorados (docs/API.md, seção 5). */
export function applyEvent(state: SessionMap, ev: PodiumEvent): SessionMap {
  switch (ev.type) {
    case "session.created":
    case "session.updated":
      return { ...state, [ev.data.id]: preservaGit(state[ev.data.id], ev.data) };
    case "session.status": {
      const cur = state[ev.data.session_id];
      if (!cur) return state;
      // já parada: mantém o instante da parada; salvo a espera de segundo plano que acabou (parada de verdade agora)
      const mantem = cur.status === "parada" && !!cur.stopped_at && !(cur.stopped_reason === "background" && ev.data.stopped_reason !== "background");
      const stoppedAt = ev.data.status !== "parada" ? "" : mantem ? cur.stopped_at : ev.at;
      return { ...state, [cur.id]: { ...cur, status: ev.data.status, stopped_reason: ev.data.stopped_reason ?? "", stopped_detail: ev.data.stopped_detail ?? "", stopped_at: stoppedAt, updated_at: ev.at } };
    }
    case "cost.updated": {
      const cur = state[ev.data.session_id];
      if (!cur) return state;
      const ctx = typeof ev.data.context_tokens === "number" ? ev.data.context_tokens : cur.context_tokens; // daemon antigo não manda
      return { ...state, [cur.id]: { ...cur, cost_usd: ev.data.cost_usd, context_tokens: ctx } };
    }
    default:
      return state;
  }
}

/** O daemon ainda exige `area` ao criar sessão (plano 70: a interface não mostra mais a separação Pessoal/Trabalho); o app manda sempre este valor. */
export const AREA_PADRAO: Area = "pessoal";

export interface Group {
  /** Chave estável do grupo (a lista tem um só; a ordem manual vale dentro dele). */
  area: string;
  label: string;
  sessions: Session[];
}

/**
 * Sessões raiz (orquestradoras e normais; executoras ficam à direita) numa lista só, sem separar por área (plano 70).
 * Ordem padrão: mais recente primeiro; `ordem` (ids salvos, plano 17) sobrepõe isso.
 */
export function groupRoots(map: SessionMap, account = "", ordem: string[] = []): Group[] {
  // Plano 10: a mãe também passa pelo filtro de conta quando uma executora viva dela está nessa conta (executora que ficou na conta
  // antiga depois de a mãe trocar de conta continua achável por ali, sob a mãe).
  const contasDasFilhas = new Map<string, Set<string>>();
  for (const f of Object.values(map)) {
    if (f.parent_id && !f.orphan && f.status !== "encerrada") contasDasFilhas.set(f.parent_id, (contasDasFilhas.get(f.parent_id) ?? new Set()).add(f.account));
  }
  const roots = Object.values(map).filter(
    (s) =>
      (s.parent_id === null || s.orphan) &&
      s.status !== "encerrada" &&
      (account === "" || s.account === account || contasDasFilhas.get(s.id)?.has(account) === true),
  );
  if (roots.length === 0) return [];
  return [{ area: "sessoes", label: "Sessões", sessions: ordenar(roots.sort((a, b) => b.updated_at.localeCompare(a.updated_at)), ordem) }];
}

/** Contas que aparecem nas sessões abertas (para os chips de filtro; não consulta a cota). */
export function accountsInUse(map: SessionMap): string[] {
  const set = new Set<string>();
  for (const s of Object.values(map)) if ((s.parent_id === null || s.orphan) && s.status !== "encerrada") set.add(s.account);
  for (const s of Object.values(map)) {
    const mae = s.parent_id && !s.orphan && s.status !== "encerrada" ? map[s.parent_id] : undefined;
    if (mae && mae.status !== "encerrada") set.add(s.account); // executora viva numa conta diferente da mãe (plano 10)
  }
  return [...set].sort((a, b) => a.localeCompare(b));
}

export function childrenOf(map: SessionMap, parentId: string): Session[] {
  return Object.values(map)
    .filter((s) => s.parent_id === parentId && s.status !== "encerrada")
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
}

/**
 * Plano 71: quantas executoras vivas a orquestradora tem. Vale o maior entre a lista local (que inclui as paradas) e o contador do daemon
 * (`children_active`): lista velha não libera "Voltar a normal" (o daemon recusa de qualquer jeito, 409 orchestrator_has_children).
 */
export function executorasVivas(map: SessionMap, s: Session): number {
  return Math.max(childrenOf(map, s.id).length, s.children_active ?? 0);
}

/**
 * Custo do cartão (plano 16, item G): a soma "sessão + todas as descendentes" é feita uma vez, no daemon
 * (`cost_total_usd`). O cliente só lê; daemon antigo não manda o campo e então vale o custo próprio.
 */
export function custoTotal(s: Session): number {
  return s.cost_total_usd ?? s.cost_usd;
}

/** Nº de executoras vivas que o daemon informa para a orquestradora (0 nas demais e em daemon antigo). */
export function filhasRodando(s: Session): number {
  return s.orchestrator ? (s.children_active ?? 0) : 0;
}

/**
 * Estado mostrado no cartão (plano 16, item A). O status da sessão não muda: orquestradora "parada" que tem
 * executoras trabalhando aparece "ativa". Quem precisa do dono (ela ou, via fila, as filhas) segue como está.
 */
export function statusExibido(s: Session): SessionStatus {
  return s.status === "parada" && (filhasRodando(s) > 0 || esperandoSegundoPlano(s) || acompanhando(s) > 0) ? "ativa" : s.status;
}

/**
 * Plano 07 (N) / 91.11: orquestradora PARADA com executoras TRABALHANDO está acompanhando o trabalho delas. Devolve N (0 se não
 * se aplica). Filha parada ou esperando o dono não conta (era `alive_children`, qualquer status: pintava de verde mãe com a
 * única filha parada há horas, escondendo a frente bloqueada).
 */
export function acompanhando(s: Session): number {
  return s.orchestrator && s.status === "parada" && !esperandoSegundoPlano(s) ? (s.children_active ?? 0) : 0;
}

export function rotuloAcompanhando(n: number): string {
  return n <= 0 ? "" : `acompanhando ${n}`;
}

/** Plano 62: o agente terminou o turno esperando uma tarefa de segundo plano (preflight, Monitor): é trabalho, não parada. */
export function esperandoSegundoPlano(s: Pick<Session, "status" | "stopped_reason">): boolean {
  return s.status === "parada" && s.stopped_reason === "background";
}

/** Plano 62: "esperando segundo plano" (texto do estado) e, no tooltip, o que espera e há quanto tempo ("" se não aplica). */
export const ROTULO_SEGUNDO_PLANO = "esperando segundo plano";

export function dicaSegundoPlano(s: Session, agora: Date): string {
  if (!esperandoSegundoPlano(s)) return "";
  return [s.stopped_detail ? `esperando: ${s.stopped_detail}` : "esperando uma tarefa de segundo plano", tempoParado(s, agora)].filter(Boolean).join(" · ");
}

/** Plano 21: orquestradora = nº de filhas vivas paradas sem ter reportado concluida (do daemon; 0 em daemon antigo). */
export function filhasParadas(s: Session): number {
  return s.orchestrator ? (s.children_stopped ?? 0) : 0;
}

export function rotuloFilhasParadas(n: number): string {
  return n <= 0 ? "" : n === 1 ? "1 filha parada" : `${n} filhas paradas`;
}

/**
 * Plano 21: há quanto tempo a sessão está parada ("" se não está ou o daemon não informa o instante). Devolve a frase
 * inteira, já com o "há" ("há 5 min", "agora há pouco"): quem usa só prefixa o estado ("parada há 5 min"). O prefixo
 * "há" na tela duplicava ("parada há agora há pouco").
 */
export function tempoParado(s: Session, agora: Date): string {
  if (s.status !== "parada" || !s.stopped_at) return "";
  const t = Date.parse(s.stopped_at);
  if (Number.isNaN(t)) return "";
  const min = Math.max(0, Math.floor((agora.getTime() - t) / 60000));
  if (min < 1) return "agora há pouco";
  if (min < 60) return `há ${min} min`;
  const h = Math.floor(min / 60);
  if (h < 24) return `há ${h} h ${min % 60} min`;
  return `há ${Math.floor(h / 24)} d ${h % 24} h`;
}

/** Plano 18: por que a sessão está parada, no texto mostrado ao dono ("" = daemon não sabe ou não está parada). */
export const MOTIVO_PARADA: Record<string, string> = {
  fim_do_turno: "fim do turno",
  daemon_reiniciou: "daemon reiniciou",
  sem_confirmacao: "agente não confirmou o pedido",
  limite_retomadas: "retomadas automáticas esgotadas (3 por hora)",
  erro_api: "erro de API; retomando sozinha",
  erro_api_definitivo: "erro de API que repetir não resolve",
  limite_conta: "limite da conta; não retoma sozinha",
};

export function motivoParada(s: Session): string {
  return s.status === "parada" ? (MOTIVO_PARADA[s.stopped_reason ?? ""] ?? "") : "";
}

/** Plano 29: a filha que reportou concluida=true e parou é encerrada pelo daemon com o motivo "concluido". */
export function motivoEncerrada(s: Session): string {
  return s.status === "encerrada" && s.stopped_reason === "concluido" ? "concluída: encerrou sozinha" : "";
}

export const STATUS_TEXT: Record<SessionStatus, string> = {
  ativa: "ativa",
  precisa_voce: "precisa de você",
  parada: "parada",
  encerrada: "encerrada",
};

/** Cor do ponto (token do DESIGN.md) por status. Sempre acompanhada de texto. */
export const STATUS_TOKEN: Record<SessionStatus, "run" | "wait" | "idle" | "done"> = {
  ativa: "run",
  precisa_voce: "wait",
  parada: "idle",
  encerrada: "done",
};

/** Plano 175: sessões vivas que esperam o dono (status `precisa_voce`, ou com pedido pendente na fila): o número no item Sessões e o ponto na lista. */
export function sessoesEsperando(map: SessionMap, pendentes: { session_id: string; status: string }[] = []): Session[] {
  const comPedido = new Set(pendentes.filter((p) => p.status === "pendente").map((p) => p.session_id));
  return Object.values(map).filter((s) => s.status !== "encerrada" && (s.status === "precisa_voce" || comPedido.has(s.id)));
}
