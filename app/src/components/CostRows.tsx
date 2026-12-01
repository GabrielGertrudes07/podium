import type { CostRow } from "@contrato/types";
import { formatTokens, formatUsd } from "@/lib/format";

export function rowTokens(r: CostRow): number {
  return r.tokens_in + r.tokens_out + r.tokens_cache;
}

/** Linhas de custo: rótulo à esquerda, US$ à direita na cor `run` (DESIGN.md), barra proporcional ao maior valor. */
export function CostRows({
  rows,
  empty,
  onOpen,
  canOpen,
  contaDe,
}: {
  rows: CostRow[];
  empty: string;
  /** Plano 66: nome da conta de uma linha (texto secundário); ausente ou null = não mostra a conta. */
  contaDe?: (r: CostRow) => string | null;
  onOpen?: (sessionId: string) => void;
  canOpen?: (sessionId: string) => boolean;
}) {
  if (rows.length === 0) return <p className="text-muted-foreground">{empty}</p>;
  const max = Math.max(0, ...rows.map((r) => r.cost_usd));
  return (
    <ul className="m-0 list-none p-0">
      {rows.map((r) => {
        const link = onOpen && r.session_id && (canOpen ? canOpen(r.session_id) : true) ? r.session_id : null;
        const body = (
          <>
            <span className="flex min-w-0 items-baseline justify-between gap-3">
              <span className="min-w-0 truncate font-medium" title={r.label || r.key}>
                {r.label || r.key}
              </span>
              <span className="flex-none font-medium tabular-nums text-run">{formatUsd(r.cost_usd)}</span>
            </span>
            <span className="mt-0.5 flex items-center justify-between gap-3 text-[11px] text-muted-foreground">
              <span className="truncate">
                {contaDe?.(r) ? `${contaDe(r)} · ` : ""}
                {r.project ? `${r.project} · ` : ""}
                {r.model || "—"} · {formatTokens(rowTokens(r))} tokens
              </span>
            </span>
            <span aria-hidden="true" className="mt-1 block h-1 overflow-hidden rounded-full bg-muted">
              <span className="block h-full rounded-full bg-done/60" style={{ width: max > 0 ? `${(r.cost_usd / max) * 100}%` : "0%" }} />
            </span>
          </>
        );
        return (
          <li key={r.key} className="mb-1.5" data-testid="cost-row">
            {link ? (
              <button
                type="button"
                onClick={() => onOpen!(link)}
                aria-label={`Abrir a sessão ${r.label || r.key}`}
                className="block w-full rounded-2xl px-3 py-2 text-left hover:bg-muted"
              >
                {body}
              </button>
            ) : (
              <div className="rounded-2xl px-3 py-2">{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
