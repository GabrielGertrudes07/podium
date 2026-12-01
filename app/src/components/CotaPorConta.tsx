import type { Account, QuotaWindow } from "@contrato/types";
import { clampPct, resetEmSP, semData, semJanelaAtiva } from "@/lib/accounts";

function Linha({ conta, rotulo, w }: { conta: Account; rotulo: string; w: QuotaWindow }) {
  const sem = semData(w.resets_at);
  return (
    <li data-testid={`conta-${rotulo === "5 h" ? "5h" : "7d"}-${conta.id}`} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 py-1.5">
      <span className="w-12 flex-none text-muted-foreground">{rotulo}</span>
      {sem ? (
        <span className="text-muted-foreground">{semJanelaAtiva(conta, w) ? "sem janela ativa" : "sem dado"}</span>
      ) : (
        <>
          <span className="tabular-nums">
            usado <b className="font-medium">{Math.round(clampPct(w.used_pct))}%</b>
          </span>
          <span className="tabular-nums text-muted-foreground">renova {resetEmSP(w.resets_at)}</span>
        </>
      )}
    </li>
  );
}

/** Cota real de cada conta (5 h e 7 d), como o provedor informa. Não há estimativa por sessão (plano 34). */
export function CotaPorConta({ contas }: { contas: Account[] }) {
  if (contas.length === 0) return <p className="text-muted-foreground">Nenhuma conta com leitura de cota.</p>;
  return (
    <ul aria-label="Cota por conta" className="divide-y divide-border">
      {contas.map((c) => (
        <li key={c.id} className="py-1.5">
          <div className="font-medium">{c.name}</div>
          <ul>
            <Linha conta={c} rotulo="5 h" w={c.window_5h} />
            <Linha conta={c} rotulo="Semana" w={c.window_7d} />
          </ul>
        </li>
      ))}
    </ul>
  );
}
