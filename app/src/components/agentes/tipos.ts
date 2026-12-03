import type {
  FuncionarioMetrica,
  FuncionarioMetricaDia,
  FuncionariosMetricas,
} from "@contrato/types";

/**
 * Métricas por agente: GET /v1/funcionarios/metricas?dias=14 (plano 140, PR #249). Aliases dos tipos gerados em docs/types.ts
 * (de daemon/internal/api/funcionarios_metricas.go): o daemon é a fonte da verdade, sem cópia local.
 */
export type MetricaDia = FuncionarioMetricaDia;
export type MetricaAgente = FuncionarioMetrica;
export type MetricasFuncionarios = FuncionariosMetricas;

export type FiltroAgente = "todos" | "precisam" | "rodando" | "pausados" | "rascunhos" | "falharam";
