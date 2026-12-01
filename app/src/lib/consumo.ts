// Plano 59A: avisos de orçamento e de rotação por contexto, vistos pelo app (sem React, testável).
import type { PodiumEvent } from "@contrato/types";

export interface AvisoConsumo {
  tipo: "orcamento" | "rotacao";
  /** Só no orçamento: "aviso" (80%) ou "esgotado" (100%). */
  nivel?: "aviso" | "esgotado";
  message: string;
  at: string;
}

export type ConsumoMap = Record<string, AvisoConsumo>;

/** Guarda o último aviso de consumo de cada sessão (eventos session.budget e session.rotation); os demais passam. */
export function aplicarConsumo(m: ConsumoMap, ev: PodiumEvent): ConsumoMap {
  if (ev.type === "session.budget") {
    const d = ev.data;
    return { ...m, [d.session_id]: { tipo: "orcamento", nivel: d.level, message: d.message, at: ev.at } };
  }
  if (ev.type === "session.rotation") {
    const d = ev.data;
    return { ...m, [d.session_id]: { tipo: "rotacao", message: d.message, at: ev.at } };
  }
  return m;
}

/** Quanto do orçamento já foi gasto, em texto ("62% de US$ 5,00"), sem depender de cor. */
export function textoOrcamento(estado: string, pct: number): string {
  switch (estado) {
    case "esgotado":
      return `esgotado (${Math.round(pct)}%)`;
    case "aviso":
      return `perto do fim (${Math.round(pct)}%)`;
    case "ok":
      return `em dia (${Math.round(pct)}%)`;
    default:
      return "sem orçamento";
  }
}

const JANELA_MS = 60 * 60_000;

/** Texto do selo no cabeçalho da sessão (a frase pronta do daemon), só na última hora; grave = orçamento esgotado. */
export function seloConsumo(a: AvisoConsumo | undefined, agoraMs: number): { message: string; grave: boolean } | undefined {
  if (!a) return undefined;
  const t = Date.parse(a.at);
  if (Number.isNaN(t) || agoraMs - t > JANELA_MS) return undefined;
  return { message: a.message, grave: a.nivel === "esgotado" };
}
