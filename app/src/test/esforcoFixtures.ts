import type { Esforco, EsforcoPlano } from "@contrato/types";

export function plano(n: number, risk: EsforcoPlano["risk"] = "baixo"): EsforcoPlano {
  return { n, title: `Plano ${n}`, objective: "obj", items: ["i"], done: "go test", risk, budget_usd: 5 };
}

export function esforco(p: Partial<Esforco> = {}): Esforco {
  return {
    id: "e1", title: "Migração", slug: "migracao", orchestrator_id: "o1", state: "executando", version: 1, approvals: [], sessions: [], critico_ok: false,
    budget_usd: 10, budget_before_usd: 0, spent_usd: 1, execution_usd: 1, over_budget: false, created_at: "2026-11-29T10:00:00Z", updated_at: "2026-11-29T10:00:00Z", ...p,
  };
}
