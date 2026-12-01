import type { DaemonStatus } from "@contrato/types";

/** Plano 75: o daemon segura turnos novos para reiniciar. Só aparece com `dreno` no GET /v1/status. */
export function FaixaDreno({ status, className = "mx-4 mt-3" }: { status: DaemonStatus | null; className?: string }) {
  const d = status?.dreno;
  if (!d) return null;
  const fila = d.fila === 1 ? "1 na fila" : `${d.fila} na fila`;
  return (
    <div role="status" data-testid="faixa-dreno" className={`${className} rounded-xl border border-wait/50 bg-wait/10 px-4 py-2 text-wait-text`}>
      Reiniciando quando os turnos terminarem ({fila}). Mensagens novas esperam e saem na ordem depois do reinício.
    </div>
  );
}
