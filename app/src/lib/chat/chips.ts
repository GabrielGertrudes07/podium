// Plano 177: chips de resposta rápida acima do compositor. Escolhidos por REGRA (sem LLM) pelo motivo da parada da sessão e pelo que a
// última resposta disse. Cada chip é só uma frase que o dono enviaria; "Faz o deploy" também: o app não dispara nada, só manda a frase.
import type { Session } from "@contrato/types";
import type { Entrada } from "./estado";

export interface Chip {
  /** Estável: serve de chave e de alvo dos testes. */
  id: "continua" | "finaliza" | "mergeia" | "deploy" | "abre" | "sim" | "nao";
  /** O texto do botão E a frase enviada. */
  texto: string;
}

export const CHIP: Record<Chip["id"], Chip> = {
  continua: { id: "continua", texto: "Continua" },
  finaliza: { id: "finaliza", texto: "Finaliza as pendências" },
  mergeia: { id: "mergeia", texto: "Mergeia" },
  deploy: { id: "deploy", texto: "Faz o deploy" },
  abre: { id: "abre", texto: "Abre pra eu ver" },
  sim: { id: "sim", texto: "Sim" },
  nao: { id: "nao", texto: "Não" },
};

export const MAX_CHIPS = 4;

export interface EntradaChips {
  /** Há turno em andamento, fila de mensagens ou o compositor está bloqueado: sem chips. */
  ocupada: boolean;
  status: Session["status"];
  stoppedReason?: string;
  /** Tarefas da lista do agente (TodoWrite) ainda não concluídas. */
  tarefasAbertas: number;
  /** PR da sessão: aberto com checks verdes, ou já mergeado. */
  prVerde: boolean;
  prMergeado: boolean;
  /** A última resposta do agente (texto corrido). */
  ultimaResposta: string;
}

/** A sessão parou porque o agente terminou o turno (o único motivo em que "continua" ou "mergeia" faz sentido). */
export function pararamNoFimDoTurno(status: Session["status"], stoppedReason?: string): boolean {
  return status === "parada" && (!stoppedReason || stoppedReason === "fim_do_turno");
}

const URL_LOCAL = /\bhttps?:\/\/(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])(?::\d{2,5})?(?:\/\S*)?/i;
const MENCIONA_DEPLOY = /\b(?:deploy|deployar|publicar|publica[cç][aã]o|colocar no ar|subir em produ[cç][aã]o)\b/i;
// Pergunta de sim ou não: a última linha termina em "?" e abre com verbo de oferta ("quer que eu…", "posso…"), ou traz "(s/n)", "sim ou não".
const ABRE_COM_OFERTA = /^(?:(?:voce )?(?:quer|deseja|gostaria)|posso|devo|podemos|vamos|continuo|sigo|prossigo|faco|mergeio|abro|rodo|crio|aplico|confirma|ok)\b/;
const SIM_OU_NAO = /\(\s*s\s*\/\s*n\s*\)|\(\s*sim\s*\/\s*n[aã]o\s*\)|\bsim ou n[aã]o\b/i;

function semAcento(s: string): string {
  return s.normalize("NFD").replace(/[̀-ͯ]/g, "");
}

/** A resposta termina numa pergunta que se responde com sim ou não? ("quer A ou B?" é escolha: não conta.) */
export function ehPerguntaSimNao(resposta: string): boolean {
  const linhas = resposta.trim().split("\n").map((l) => l.trim()).filter(Boolean);
  const ultima = linhas[linhas.length - 1] ?? "";
  if (SIM_OU_NAO.test(ultima)) return true;
  if (!/\?\s*[*_)"']*$/.test(ultima)) return false;
  const t = semAcento(ultima.replace(/^[>\-*#\s]+/, "").toLowerCase());
  if (/\bou\b/.test(t)) return false;
  return ABRE_COM_OFERTA.test(t);
}

/** Os chips a mostrar (0 a MAX_CHIPS). Sem chips com o agente trabalhando ou com a sessão fora do fim de turno (o compositor esconde os chips quando há texto digitado). */
export function escolherChips(e: EntradaChips): Chip[] {
  if (e.ocupada || !pararamNoFimDoTurno(e.status, e.stoppedReason)) return [];
  const out: Chip[] = [];
  const add = (c: Chip) => {
    if (!out.some((x) => x.id === c.id)) out.push(c);
  };
  const resposta = e.ultimaResposta;
  if (ehPerguntaSimNao(resposta)) {
    add(CHIP.sim);
    add(CHIP.nao);
  }
  if (e.tarefasAbertas > 0) {
    add(CHIP.continua);
    add(CHIP.finaliza);
  }
  if (e.prVerde) add(CHIP.mergeia);
  if (e.prMergeado && MENCIONA_DEPLOY.test(resposta)) add(CHIP.deploy);
  if (URL_LOCAL.test(resposta)) add(CHIP.abre);
  return out.slice(0, MAX_CHIPS);
}

/** Quantas tarefas da última lista do agente (TodoWrite) ainda não foram concluídas. */
export function tarefasAbertas(entradas: Entrada[]): number {
  for (let i = entradas.length - 1; i >= 0; i--) {
    const e = entradas[i];
    if (e.tipo !== "tool" || e.name !== "TodoWrite") continue;
    const todos = (e.input as { todos?: unknown } | null)?.todos;
    if (!Array.isArray(todos)) return 0;
    return todos.filter((t) => (t as { status?: string } | null)?.status !== "completed").length;
  }
  return 0;
}

/** O texto da última resposta do agente neste turno ("" se o último turno não teve texto). */
export function ultimaResposta(entradas: Entrada[]): string {
  const partes: string[] = [];
  for (let i = entradas.length - 1; i >= 0; i--) {
    const e = entradas[i];
    if (e.tipo === "usuario") break;
    if (e.tipo === "texto") partes.unshift(e.texto);
  }
  return partes.join("\n\n");
}

/** Monta a entrada das regras a partir do que o ChatView já tem. */
export function entradaDosChips(p: {
  session: Pick<Session, "status" | "stopped_reason" | "git">;
  entradas: Entrada[];
  rodando: boolean;
  fila: number;
  bloqueado: boolean;
}): EntradaChips {
  const pr = p.session.git?.pr ?? null;
  return {
    ocupada: p.rodando || p.fila > 0 || p.bloqueado,
    status: p.session.status,
    stoppedReason: p.session.stopped_reason,
    tarefasAbertas: tarefasAbertas(p.entradas),
    prVerde: !!pr && pr.state === "aberto" && pr.checks.state === "ok",
    prMergeado: !!pr && pr.state === "mergeado",
    ultimaResposta: ultimaResposta(p.entradas),
  };
}
