import type { Account, CostRow } from "@contrato/types";
import { semData } from "@/lib/accounts";
import { corDaConta, nomeDaConta, ordemDeContas, SEM_CONTA } from "@/lib/contaCusto";
import { formatPct, formatTokens, formatUsd } from "@/lib/format";
import { rowTokens } from "./CostRows";

/** Texto curto da cota real da conta ("5 h 45% · semana 63%"); vazio se a conta não tem leitura. */
function cotaCurta(c: Account | undefined): string {
  if (!c) return "";
  const partes: string[] = [];
  if (!semData(c.window_5h.resets_at)) partes.push(`5 h ${Math.round(c.window_5h.used_pct)}%`);
  if (!semData(c.window_7d.resets_at)) partes.push(`semana ${Math.round(c.window_7d.used_pct)}%`);
  return partes.join(" · ");
}

/**
 * Cartão "Por conta" (plano 66): custo e tokens de cada conta no período, com a cota real quando a conta a tem.
 * Sempre lista todas as contas com uso (não muda com o seletor); clicar numa linha escolhe a conta no seletor.
 */
export function CustoPorConta({
  rows,
  contas,
  escolhida,
  onEscolher,
}: {
  rows: CostRow[];
  contas: Account[];
  /** Id da conta escolhida no seletor ("" = todas). */
  escolhida: string;
  onEscolher: (id: string) => void;
}) {
  if (rows.length === 0) return <p className="text-muted-foreground">Nenhum uso por conta no período.</p>;
  const total = rows.reduce((t, r) => t + r.cost_usd, 0);
  const ordem = ordemDeContas({ by_account: rows });
  return (
    <ul aria-label="Custo por conta" className="m-0 list-none p-0">
      {rows.map((r) => {
        const nome = nomeDaConta(r.key, contas);
        const cota = r.key === SEM_CONTA ? "" : cotaCurta(contas.find((c) => c.id === r.key));
        const sel = escolhida === r.key;
        const pct = total > 0 ? (r.cost_usd / total) * 100 : 0;
        return (
          <li key={r.key} className="mb-1.5" data-testid="custo-conta">
            <button
              type="button"
              aria-pressed={sel}
              aria-label={`${sel ? "Mostrando" : "Mostrar só"} a conta ${nome}`}
              onClick={() => onEscolher(sel ? "" : r.key)}
              className={`block w-full rounded-2xl px-3 py-2 text-left hover:bg-muted ${sel ? "bg-muted" : ""}`}
            >
              <span className="flex min-w-0 items-baseline justify-between gap-3">
                <span className="flex min-w-0 items-center gap-2 font-medium">
                  <span
                    aria-hidden="true"
                    className="inline-block size-2.5 flex-none rounded-sm"
                    style={{ background: corDaConta(r.key, ordem) }}
                  />
                  <span className="truncate" title={nome}>
                    {nome}
                  </span>
                </span>
                <span className="flex-none font-medium tabular-nums text-run">{formatUsd(r.cost_usd)}</span>
              </span>
              <span className="mt-0.5 flex items-center justify-between gap-3 text-[11px] text-muted-foreground">
                <span className="truncate">
                  {formatPct(pct)} do total · <span data-testid="tokens-fundo" className="text-muted-foreground/75">{formatTokens(rowTokens(r))} tokens</span>
                </span>
                {cota && <span className="flex-none tabular-nums">{cota}</span>}
              </span>
              <span aria-hidden="true" className="mt-1 block h-1 overflow-hidden rounded-full bg-muted">
                <span className="block h-full rounded-full" style={{ width: `${pct}%`, background: corDaConta(r.key, ordem) }} />
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}
