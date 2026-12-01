import type { CostRow, CostSummary, CostTokenPoint, CostTokenSeries, SessionCost } from "@contrato/types";

export function row(p: Partial<CostRow> & { key: string }): CostRow {
  return { label: p.key, model: "claude-sonnet-5-5", agent: "claude", session_id: null, tokens_in: 0, tokens_out: 0, tokens_cache: 0, cost_usd: 0, ...p };
}

/** Ponto da série de tokens (plano 39): por tipo [novo, cache lido, cache escrito, saída], com as quebras por conta e por modelo. */
export function ponto(t: string, tipo: [number, number, number, number], by_account: Record<string, number> = {}, by_model: Record<string, number> = {}): CostTokenPoint {
  return { t, by_type: { input: tipo[0], cache_read: tipo[1], cache_write: tipo[2], output: tipo[3] }, by_account, by_model };
}

/** Série escrita à mão: 3 dias, o do meio só com uso do Opus na conta "b". Totais por dia: 1.000, 2.500 e 0. */
export function serieDeTokens(p: Partial<CostTokenSeries> = {}): CostTokenSeries {
  return {
    granularity: "day",
    points: [
      ponto("2026-11-26", [100, 700, 100, 100], { a: 1000 }, { "claude-opus-5-5": 600, "claude-sonnet-5-5": 400 }),
      ponto("2026-11-27", [250, 1750, 250, 250], { a: 500, b: 2000 }, { "claude-opus-5-5": 2500 }),
      ponto("2026-11-28", [0, 0, 0, 0]),
    ],
    ...p,
  };
}

/** Resumo escrito à mão (números redondos para conferir a tela sem recalcular). */
export function summary(p: Partial<CostSummary> = {}): CostSummary {
  return {
    totals: { today_usd: 123.45, last_7d_usd: 1234.5, month_projection_usd: 6496.15, tokens_today: 412000, cold_cache_usd: 12.5 },
    by_day: [
      { date: "2026-11-26", cost_usd: 40 },
      { date: "2026-11-27", cost_usd: 55.5 },
      { date: "2026-11-28", cost_usd: 123.45 },
    ],
    by_model: [row({ key: "claude-opus-5-5", model: "claude-opus-5-5", tokens_in: 1000, tokens_out: 2000, tokens_cache: 9000, cost_usd: 100 })],
    by_session: [],
    alerts: [],
    tokens_series: serieDeTokens(),
    importing: false,
    ...p,
  };
}

export function sessionCost(p: Partial<SessionCost> & { session_id: string }): SessionCost {
  return { total_usd: 0, by_model: [], by_executor: [], by_task: [], gasto_cache_frio: 0, ultimo_uso: "", ttl_cache: 0, custo_proximo_turno_estimado: null, ...p };
}

/** Resposta JSON de fetch. */
export const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
