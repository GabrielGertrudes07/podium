// Medidor de contexto: context_tokens contra o limite do modelo. Faixa sempre com texto, não só cor.

import { modeloPorId } from "@/lib/modelos";

/**
 * Janela de contexto do modelo, vinda do catálogo do daemon (plano 59A, item E: sem tabela própria no app).
 * Modelo fora do catálogo, sem janela informada (0) ou catálogo ainda não carregado: null ("sem referência", nunca 0%).
 */
export function contextLimit(model: string): number | null {
  const longo = /\[1m\]$|-1m$/i; // variante de contexto longo, quando o id declara
  const base = model.replace(longo, "");
  const m = modeloPorId(base);
  if (!m) return null;
  if (m.agent === "claude" && base !== model) return 1_000_000;
  return m.context_window > 0 ? m.context_window : null;
}

export type ContextBand = "sem_referencia" | "normal" | "atencao" | "critico";

export interface ContextReading {
  band: ContextBand;
  pct: number; // 0–100+ (pode passar de 100 se o modelo for maior que a tabela)
  limit: number | null;
  label: string; // texto da faixa
}

const ROTULO: Record<ContextBand, string> = {
  sem_referencia: "sem referência",
  normal: "normal",
  atencao: "atenção",
  critico: "renove",
};

/** Faixas (plano 65): abaixo de 60% normal; de 60% até 85% (inclusive) atenção; acima de 85% crítico (renovar). */
export function readContext(tokens: number, model: string): ContextReading {
  const limit = contextLimit(model);
  if (limit === null) return { band: "sem_referencia", pct: 0, limit: null, label: ROTULO.sem_referencia };
  const pct = (Math.max(0, tokens) / limit) * 100;
  const band: ContextBand = pct > 85 ? "critico" : pct >= 60 ? "atencao" : "normal";
  return { band, pct, limit, label: ROTULO[band] };
}
