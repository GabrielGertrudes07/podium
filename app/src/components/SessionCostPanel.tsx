import type { Session } from "@contrato/types";
import type { CostStore } from "@/lib/costStore";
import { formatUsd } from "@/lib/format";
import { useSessionCost } from "@/hooks/useCost";
import type { DaemonConfig } from "@/lib/api";
import { ContextMeter } from "./ContextMeter";
import { OrcamentoSessao } from "./OrcamentoSessao";
import { CostRows } from "./CostRows";
import { Button } from "./ui";

function Block({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section aria-label={title} className="mb-4">
      <h3 className="m-0 mb-1 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{title}</h3>
      {children}
    </section>
  );
}

/** Resumo da sessão: total (sessão + executoras) e as três quebras exatamente como a API devolve. */
export function SessionCostPanel({ store, session, cfg }: { store: CostStore; session: Session; cfg?: DaemonConfig }) {
  const e = useSessionCost(store, session.id);
  const c = e.data;
  const executoras = c ? c.by_executor.reduce((a, r) => a + r.cost_usd, 0) : 0;
  const zero = !!c && c.total_usd === 0;
  return (
    <div className="scroll min-h-0 flex-1 overflow-y-auto p-5" aria-label="Resumo do custo da sessão" data-testid="session-cost">
      {!c && e.loading && <p role="status" className="text-muted-foreground">Carregando custo da sessão…</p>}
      {e.error && (
        <div role="alert" className="mb-3 flex items-center gap-3 rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err">
          <span className="flex-1">
            {e.error.status === 404
              ? "O daemon não tem custo registrado para esta sessão (404)."
              : e.error.status === 401
                ? "Token recusado pelo daemon. Confira o token nas configurações."
                : e.error.message}
          </span>
          <Button onClick={() => void store.loadSessionCost(session.id, true)}>Tentar de novo</Button>
        </div>
      )}
      {c && (
        <>
          <div className="mb-4 flex flex-wrap items-end gap-x-6 gap-y-2">
            <div>
              <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">Total</div>
              <div className="text-2xl font-semibold tabular-nums text-run" data-testid="total-usd">
                {formatUsd(c.total_usd)}
              </div>
            </div>
            <div>
              <div className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground" title="Escritas grandes de cache (cache expirado): estimativa só da parte de escrita">Cache frio</div>
              <div className="text-lg font-semibold tabular-nums" data-testid="cache-frio-usd">
                {formatUsd(c.gasto_cache_frio)}
              </div>
            </div>
            {session.orchestrator && (
              <dl className="m-0 flex gap-6 text-[12px]">
                <div>
                  <dt className="text-muted-foreground">Esta orquestradora</dt>
                  <dd className="m-0 font-medium tabular-nums text-run" data-testid="own-usd">
                    {formatUsd(session.cost_usd)}
                  </dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">Executoras ({c.by_executor.length})</dt>
                  <dd className="m-0 font-medium tabular-nums text-run" data-testid="executors-usd">
                    {formatUsd(executoras)}
                  </dd>
                </div>
              </dl>
            )}
          </div>
          <ContextMeter tokens={session.context_tokens} model={session.model} className="mb-4" />
          {cfg && <OrcamentoSessao cfg={cfg} sessionId={session.id} custoUsd={session.cost_usd} contextTokens={session.context_tokens} encerrada={session.ended_at !== null} />}
          {zero && <p className="mb-4 rounded-2xl bg-muted px-4 py-2 text-muted-foreground">Esta sessão ainda não gastou nada: {formatUsd(0)}.</p>}
          <Block title="Por modelo">
            <CostRows rows={c.by_model} empty="Nenhum modelo usado ainda." />
          </Block>
          {(session.orchestrator || c.by_executor.length > 0) && (
            <Block title="Por executora">
              <CostRows rows={c.by_executor} empty="Nenhuma executora ainda." />
            </Block>
          )}
          <Block title="Por tarefa">
            <CostRows rows={c.by_task} empty="Nenhuma tarefa registrada ainda." />
          </Block>
        </>
      )}
    </div>
  );
}
