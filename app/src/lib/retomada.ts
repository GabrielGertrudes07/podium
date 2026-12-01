// Plano 42: a retomada automática após erro de API, vista pelo app (sem React, testável).
import type { PodiumEvent } from "@contrato/types";

export interface RetomadaAuto {
  n: number;
  max: number;
  message: string;
  at: string;
}

export type RetomadaMap = Record<string, RetomadaAuto>;

/** Guarda a última retomada automática de cada sessão (evento session.auto_resume); os demais eventos passam. */
export function aplicarRetomada(m: RetomadaMap, ev: PodiumEvent): RetomadaMap {
  if (ev.type !== "session.auto_resume") return m;
  const d = ev.data;
  return { ...m, [d.session_id]: { n: d.n, max: d.max, message: d.message, at: ev.at } };
}

const JANELA_MS = 60 * 60_000; // o limite do daemon é de 3 por hora

/** Texto do selo "Retomada automática n/3 após <erro>" no cabeçalho da sessão ("" = nada a mostrar). */
export function seloRetomada(r: RetomadaAuto | undefined, agoraMs: number): string {
  if (!r) return "";
  const t = Date.parse(r.at);
  if (Number.isNaN(t) || agoraMs - t > JANELA_MS) return "";
  return r.message;
}
