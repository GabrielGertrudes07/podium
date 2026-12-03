// Estado da conversa do chat (plano 67B): transforma o fluxo de ChatEvent (histórico + WebSocket) numa lista de entradas
// pronta para desenhar. Função pura: o hook só empurra eventos; quem decide o que aparece é este arquivo.
import type { ChatArtifactEvent, ChatAskEvent, ChatBgTask, ChatBlock, ChatCompactEvent, ChatErrorEvent, ChatEvent, ChatResolved, ChatToolEvent, ChatTurnEndEvent } from "@contrato/types";

export interface Imagem {
  mediaType: string;
  data: string;
}

export type Entrada =
  | { tipo: "usuario"; key: string; seq: number; ts: string; texto: string; imagens: Imagem[]; arquivos: string[] }
  | { tipo: "texto"; key: string; seq: number; ts: string; turn: number; texto: string; streaming: boolean }
  | { tipo: "pensou"; key: string; seq: number; ts: string; turn: number; tokens: number }
  | { tipo: "tool"; key: string; seq: number; ts: string; turn: number; id: string; name: string; input: unknown; status: ChatToolEvent["status"]; output: string; truncated: boolean }
  | { tipo: "ask"; key: string; seq: number; ts: string; turn: number; ask: ChatAskEvent; resolvido: ChatResolved | null }
  | { tipo: "compactou"; key: string; seq: number; ts: string; compact: ChatCompactEvent }
  | { tipo: "fim"; key: string; seq: number; ts: string; turn: number; fim: ChatTurnEndEvent }
  | { tipo: "artifact"; key: string; seq: number; ts: string; artifact: ChatArtifactEvent }
  | { tipo: "erro"; key: string; seq: number; ts: string; erro: ChatErrorEvent };

export interface EstadoChat {
  entradas: Entrada[];
  /** Maior seq já aplicado (o `since` da reconexão). 0 = nada ainda. */
  ultimaSeq: number;
  /** Há um turno em andamento (turn_start sem turn_end). */
  rodando: boolean;
  /** Tarefas em segundo plano (o último evento `background` vale como a lista inteira). */
  segundoPlano: ChatBgTask[];
  /** O processo do claude morreu: o app oferece "Abrir no terminal". */
  fatal: ChatErrorEvent | null;
}

export const ESTADO_VAZIO: EstadoChat = { entradas: [], ultimaSeq: 0, rodando: false, segundoPlano: [], fatal: null };

/** Teto de entradas em memória (a lista só cresce numa sessão longa); o resto fica no histórico do daemon. */
export const MAX_ENTRADAS = 3000;

function partesDaMensagem(blocks: ChatBlock[] | undefined) {
  const texto: string[] = [];
  const imagens: Imagem[] = [];
  const arquivos: string[] = [];
  for (const b of blocks ?? []) {
    if (b.type === "text" && b.text) texto.push(b.text);
    else if (b.type === "image" && b.data) imagens.push({ mediaType: b.media_type ?? "image/png", data: b.data });
  }
  return { texto: texto.join("\n\n"), imagens, arquivos };
}

function ultimo(es: Entrada[]): Entrada | undefined {
  return es[es.length - 1];
}

function guardar(es: Entrada[]): Entrada[] {
  return es.length > MAX_ENTRADAS ? es.slice(es.length - MAX_ENTRADAS) : es;
}

function upsertTool(es: Entrada[], ev: ChatEvent, t: { id: string; name: string; input?: unknown; status: ChatToolEvent["status"]; output?: string; truncated?: boolean }): Entrada[] {
  const i = es.findIndex((e) => e.tipo === "tool" && e.id === t.id);
  if (i < 0) {
    return [...es, { tipo: "tool", key: `t-${t.id}`, seq: ev.seq, ts: ev.ts, turn: ev.turn ?? 0, id: t.id, name: t.name, input: t.input ?? {}, status: t.status, output: t.output ?? "", truncated: !!t.truncated }];
  }
  const a = es[i];
  if (a.tipo !== "tool") return es;
  const novo: Entrada = { ...a, name: t.name || a.name, input: t.input !== undefined && t.input !== null ? t.input : a.input, status: t.status, output: t.output !== undefined ? t.output : a.output, truncated: t.truncated ?? a.truncated };
  const c = es.slice();
  c[i] = novo;
  return c;
}

function parseInput(raw: unknown): unknown {
  return raw ?? undefined;
}

/** Aplica um evento. Evento com seq já vista é ignorado (a reconexão pode repetir); `gap` não passa por aqui. */
export function aplicar(estado: EstadoChat, ev: ChatEvent): EstadoChat {
  if (ev.kind === "gap") return estado;
  if (ev.kind === "queue") return estado; // plano 92: retrato da fila do daemon, tratado no useChat; não é histórico (sem seq)
  if (ev.seq > 0 && ev.seq <= estado.ultimaSeq) return estado;
  let es = estado.entradas;
  let rodando = estado.rodando;
  let segundoPlano = estado.segundoPlano;
  let fatal = estado.fatal;
  const turn = ev.turn ?? 0;
  switch (ev.kind) {
    case "turn_start":
      rodando = true;
      break;
    case "turn_end":
      rodando = false;
      if (ev.turn_end) es = [...es, { tipo: "fim", key: `f-${ev.seq}`, seq: ev.seq, ts: ev.ts, turn, fim: ev.turn_end }];
      break;
    case "text_delta": {
      const u = ultimo(es);
      if (u && u.tipo === "texto" && u.streaming) {
        const c = es.slice();
        c[c.length - 1] = { ...u, texto: u.texto + (ev.text ?? "") };
        es = c;
      } else {
        es = [...es, { tipo: "texto", key: `x-${ev.seq}`, seq: ev.seq, ts: ev.ts, turn, texto: ev.text ?? "", streaming: true }];
      }
      break;
    }
    case "thinking": {
      const i = es.findIndex((e) => e.tipo === "pensou" && e.turn === turn && turn > 0);
      if (i >= 0) {
        const c = es.slice();
        c[i] = { ...(es[i] as Extract<Entrada, { tipo: "pensou" }>), tokens: ev.tokens ?? 0 };
        es = c;
      } else {
        es = [...es, { tipo: "pensou", key: `p-${ev.seq}`, seq: ev.seq, ts: ev.ts, turn, tokens: ev.tokens ?? 0 }];
      }
      break;
    }
    case "message": {
      if (ev.role === "user") {
        const p = partesDaMensagem(ev.blocks);
        es = [...es, { tipo: "usuario", key: `u-${ev.seq}`, seq: ev.seq, ts: ev.ts, texto: p.texto, imagens: p.imagens, arquivos: p.arquivos }];
        break;
      }
      // Assistente: o texto fecha o que veio em pedaços; tool_use/tool_result só viram linha se o `tool` não chegou.
      for (const b of ev.blocks ?? []) {
        if (b.type === "text" && b.text) {
          const u = ultimo(es);
          if (u && u.tipo === "texto" && u.streaming) {
            const c = es.slice();
            c[c.length - 1] = { ...u, texto: b.text, streaming: false };
            es = c;
          } else {
            es = [...es, { tipo: "texto", key: `x-${ev.seq}-${es.length}`, seq: ev.seq, ts: ev.ts, turn, texto: b.text, streaming: false }];
          }
        } else if (b.type === "thinking" && b.text) {
          es = [...es, { tipo: "pensou", key: `p-${ev.seq}-${es.length}`, seq: ev.seq, ts: ev.ts, turn, tokens: Math.max(1, Math.round(b.text.length / 4)) }];
        } else if (b.type === "tool_use" && b.tool_id) {
          if (!es.some((e) => e.tipo === "tool" && e.id === b.tool_id)) es = upsertTool(es, ev, { id: b.tool_id, name: b.name ?? "", input: parseInput(b.input), status: "running" });
        } else if (b.type === "tool_result" && b.tool_id) {
          const t = es.find((e) => e.tipo === "tool" && e.id === b.tool_id);
          if (t && t.tipo === "tool") es = upsertTool(es, ev, { id: t.id, name: t.name, status: b.is_error ? "error" : "ok", output: b.text ?? "" });
        }
      }
      // Um texto que ficou aberto sem mensagem de fechamento (interrupção) não pode ficar "digitando" para sempre.
      break;
    }
    case "tool":
      if (ev.tool) es = upsertTool(es, ev, { id: ev.tool.id, name: ev.tool.name, input: parseInput(ev.tool.input), status: ev.tool.status, output: ev.tool.output, truncated: ev.tool.truncated });
      break;
    case "ask":
      if (ev.ask) {
        if (!es.some((e) => e.tipo === "ask" && e.ask.queue_id === ev.ask!.queue_id)) es = [...es, { tipo: "ask", key: `a-${ev.ask.queue_id}`, seq: ev.seq, ts: ev.ts, turn, ask: ev.ask, resolvido: null }];
        // a ferramenta que pediu permissão fica em "waiting" até a decisão
        if (ev.ask.kind === "permission") {
          const t = [...es].reverse().find((e) => e.tipo === "tool" && e.status === "running" && e.name === ev.ask!.tool);
          if (t && t.tipo === "tool") es = upsertTool(es, ev, { id: t.id, name: t.name, status: "waiting" });
        }
      }
      break;
    case "ask_resolved":
      if (ev.resolved) {
        const r = ev.resolved;
        es = es.map((e) => (e.tipo === "ask" && e.ask.queue_id === r.queue_id ? { ...e, resolvido: r } : e));
        es = es.map((e) => (e.tipo === "tool" && e.status === "waiting" ? { ...e, status: "running" as const } : e));
      }
      break;
    case "artifact":
      if (ev.artifact) es = [...es, { tipo: "artifact", key: `r-${ev.seq}`, seq: ev.seq, ts: ev.ts, artifact: ev.artifact }];
      break;
    case "background":
      segundoPlano = ev.background ?? [];
      break;
    case "compact":
      if (ev.compact) es = [...es, { tipo: "compactou", key: `c-${ev.seq}`, seq: ev.seq, ts: ev.ts, compact: ev.compact }];
      break;
    case "error":
      if (ev.error) {
        es = [...es, { tipo: "erro", key: `e-${ev.seq}`, seq: ev.seq, ts: ev.ts, erro: ev.error }];
        if (ev.error.fatal) {
          fatal = ev.error;
          rodando = false;
        }
      }
      break;
  }
  // Fim de turno (ou erro fatal): nada fica "digitando" nem "girando".
  if (ev.kind === "turn_end" || (ev.kind === "error" && ev.error?.fatal)) {
    es = es.map((e) => (e.tipo === "texto" && e.streaming ? { ...e, streaming: false } : e.tipo === "tool" && (e.status === "running" || e.status === "waiting") ? { ...e, status: "error" as const } : e));
  }
  return { entradas: guardar(es), ultimaSeq: Math.max(estado.ultimaSeq, ev.seq), rodando, segundoPlano, fatal };
}

export function aplicarVarios(estado: EstadoChat, evs: ChatEvent[]): EstadoChat {
  let e = estado;
  for (const ev of evs) e = aplicar(e, ev);
  return e;
}

// ---- agrupamento para desenhar ----

const LEITURAS = new Set(["Read", "Glob", "Grep", "LS", "NotebookRead"]);
const ESCRITAS = new Set(["Write", "Edit", "MultiEdit", "NotebookEdit"]);

export type Bloco =
  | { tipo: "entrada"; entrada: Entrada }
  | { tipo: "leu"; key: string; ferramentas: Extract<Entrada, { tipo: "tool" }>[] }
  | { tipo: "ferramentas"; key: string; itens: ItemDeGrupo[] };

type FerramentaEntrada = Extract<Entrada, { tipo: "tool" }>;
/** Plano 171: escritas seguidas (Write/Edit…, 2 ou mais) viram um resumo "Criou/Editou N arquivos" que expande para a lista. */
export type ItemDeGrupo = FerramentaEntrada | { tipo: "leu"; key: string; ferramentas: FerramentaEntrada[] } | { tipo: "escreveu"; key: string; ferramentas: FerramentaEntrada[] };

/**
 * Leituras seguidas (Read/Glob/Grep/LS sem outra ferramenta no meio) viram uma linha "Leu N arquivos". Ferramentas
 * consecutivas ficam no mesmo bloco `ferramentas` (uma coluna de linhas recolhidas).
 */
export function agrupar(entradas: Entrada[]): Bloco[] {
  const out: Bloco[] = [];
  let corrente: Extract<Bloco, { tipo: "ferramentas" }> | null = null;
  for (const e of entradas) {
    if (e.tipo !== "tool") {
      corrente = null;
      out.push({ tipo: "entrada", entrada: e });
      continue;
    }
    if (!corrente) {
      corrente = { tipo: "ferramentas", key: `g-${e.key}`, itens: [] };
      out.push(corrente);
    }
    const ult = corrente.itens[corrente.itens.length - 1];
    if (LEITURAS.has(e.name)) {
      if (ult && ult.tipo === "leu") ult.ferramentas = [...ult.ferramentas, e];
      else corrente.itens.push({ tipo: "leu", key: `l-${e.key}`, ferramentas: [e] });
    } else if (ESCRITAS.has(e.name)) {
      if (ult && ult.tipo === "escreveu") ult.ferramentas = [...ult.ferramentas, e];
      else if (ult && ult.tipo !== "leu" && ESCRITAS.has(ult.name)) corrente.itens[corrente.itens.length - 1] = { tipo: "escreveu", key: `e-${ult.key}`, ferramentas: [ult, e] };
      else corrente.itens.push(e);
    } else {
      corrente.itens.push(e);
    }
  }
  return out;
}

/** A entrada que o dono precisa ver agora no compositor: o primeiro cartão de decisão aberto. */
export function pedidoAberto(entradas: Entrada[]): Extract<Entrada, { tipo: "ask" }> | null {
  for (const e of entradas) if (e.tipo === "ask" && !e.resolvido) return e;
  return null;
}

/**
 * Plano 88 (H): o agente está trabalhando e nada na tela mostra isso (entre ferramentas, antes do 1º token, durante o raciocínio).
 * Só eventos decidem: turno ativo, sem texto em construção, sem ferramenta rodando (essa já gira na própria linha) e sem pedido
 * esperando o dono (o cartão é o foco). O `result` (turn_end) ou um erro fatal derrubam `rodando` e o indicador some.
 */
export function pensandoAgora(estado: EstadoChat): boolean {
  if (!estado.rodando || estado.fatal) return false;
  if (pedidoAberto(estado.entradas)) return false;
  const ult = estado.entradas[estado.entradas.length - 1];
  if (ult?.tipo === "texto" && ult.streaming) return false;
  return !estado.entradas.some((e) => e.tipo === "tool" && (e.status === "running" || e.status === "waiting"));
}

/**
 * Plano 88 (J): ids das ferramentas que falharam e o próprio agente corrigiu: a chamada seguinte do MESMO turno terminou bem
 * (nome de ferramenta errado, `sed -i` do macOS…). Essas aparecem em tom neutro ("erro, o agente tentou de novo"); só o que
 * ficou sem correção (a seguinte também falhou, ou não houve seguinte) segue em vermelho.
 */
export function ferramentasCorrigidas(entradas: Entrada[]): Set<string> {
  const out = new Set<string>();
  let falha: Extract<Entrada, { tipo: "tool" }> | null = null;
  for (const e of entradas) {
    if (e.tipo !== "tool") continue;
    if (falha && e.turn === falha.turn && e.status === "ok") out.add(falha.id);
    falha = e.status === "error" ? e : null;
  }
  return out;
}
