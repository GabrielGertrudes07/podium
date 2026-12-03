// Plano 177: textos do cartão "Agora". Só formatação; os números vêm do daemon (GET /v1/sessions/{id}/agora).
import type { AgoraFilha } from "@contrato/types";

/** "45 s", "7 min", "1 h 05". Arredonda para cima os minutos para não prometer menos do que falta. */
export function duracaoCurta(segundos: number): string {
  const s = Math.max(0, Math.round(segundos));
  if (s < 60) return `${s} s`;
  const min = Math.round(s / 60);
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  const r = min % 60;
  return r === 0 ? `${h} h` : `${h} h ${String(r).padStart(2, "0")}`;
}

/** A linha da estimativa. Sem estimativa (histórico insuficiente) devolve "" : sem número, não chuta. */
export function linhaEstimativa(f: Pick<AgoraFilha, "estimativa" | "concluida" | "encerrada">): string {
  const e = f.estimativa;
  if (!e || f.concluida || f.encerrada) return "";
  const faixa = `costuma levar ${Math.max(1, Math.round(e.faixa_min_s / 60))}–${Math.max(1, Math.round(e.faixa_max_s / 60))} min (base: ${e.base} planos parecidos)`;
  return e.restante_s !== undefined && e.restante_s > 0 ? `${faixa}; faltam ~${duracaoCurta(e.restante_s)}` : faixa;
}

export function rotuloCI(ci?: string): { texto: string; tom: "ok" | "falhou" | "neutro" } | null {
  if (!ci) return null;
  if (ci === "verde" || ci === "ok" || ci === "success") return { texto: "CI verde", tom: "ok" };
  if (ci === "falhou" || ci === "falha" || ci === "failure") return { texto: "CI falhou", tom: "falhou" };
  return { texto: `CI ${ci}`, tom: "neutro" };
}
