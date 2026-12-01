// Funções puras do plano 07 (Histórico, busca, Renovar, paleta e linha do tempo). Sem React, testáveis.
import type { TimelineItem } from "@contrato/types";

export interface Trecho {
  texto: string;
  achado: boolean;
}

/**
 * O daemon marca o achado da busca com « e ». O trecho vem de conteúdo de sessão (dado, nunca HTML):
 * quem renderiza usa estes pedaços como texto, sem `dangerouslySetInnerHTML`.
 */
export function trechos(snippet: string): Trecho[] {
  const out: Trecho[] = [];
  let achado = false;
  let buf = "";
  const solta = () => {
    if (buf) out.push({ texto: buf, achado });
    buf = "";
  };
  for (const c of snippet) {
    if (c === "«" && !achado) {
      solta();
      achado = true;
    } else if (c === "»" && achado) {
      solta();
      achado = false;
    } else buf += c;
  }
  solta();
  return out;
}

const fmtData = new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
const fmtDataAno = new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
const anoSP = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Sao_Paulo", year: "numeric" });

/** UTC no banco, America/Sao_Paulo na tela: "28/11 14:32" (com o ano quando não é o ano de `agora`). */
export function dataHoraSP(iso: string | null | undefined, agora: Date = new Date()): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const mesmoAno = anoSP.format(d) === anoSP.format(agora);
  return (mesmoAno ? fmtData : fmtDataAno).format(d).replace(", ", " ").replace(" às ", " ");
}

/** Sem acento, minúsculas: "Câmeras" casa com "camera". */
export function normaliza(s: string): string {
  return s.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
}

export interface Acao {
  id: string;
  rotulo: string;
  /** Palavras extras que também acham a ação. */
  chaves?: string;
  atalho?: string;
}

/** Filtro da paleta: todas as palavras digitadas precisam aparecer no rótulo ou nas chaves. */
export function filtraAcoes(acoes: Acao[], q: string): Acao[] {
  const palavras = normaliza(q).split(/\s+/).filter(Boolean);
  if (palavras.length === 0) return acoes;
  return acoes.filter((a) => {
    const alvo = normaliza(a.rotulo + " " + (a.chaves ?? ""));
    return palavras.every((p) => alvo.includes(p));
  });
}

/** Rótulo curto do estado de um item da linha do tempo (o estado vai em texto, nunca só em cor). */
export const ESTADO_ROTULO: Record<string, string> = {
  criada: "Criada",
  renovada: "Renovada",
  ativa: "Ativa",
  parada: "Parada",
  pendente: "Pendente",
  erro: "Com erro",
  encerrada: "Encerrada",
};

export function estadoRotulo(state: string): string {
  return ESTADO_ROTULO[state] ?? state;
}

/** Junta uma página nova à lista, sem repetir item (a mesma sessão pode aparecer em duas páginas se algo mudou no meio). */
export function juntaPagina<T>(atual: T[], nova: T[], chave: (t: T) => string | number): T[] {
  const vistos = new Set(atual.map(chave));
  return [...atual, ...nova.filter((t) => !vistos.has(chave(t)))];
}

/** Mantém o custo acumulado da linha do tempo sem retrocesso visual (arredondamento do daemon pode oscilar). */
export function custoDaLinha(itens: TimelineItem[]): number {
  return itens.reduce((m, i) => Math.max(m, i.cost_usd), 0);
}

/** Uma ideia de "conversa longa demais para o resumo": só informa o dono, não bloqueia. */
export const RESUMO_MAX = 20000;
