import type { CostDay } from "@contrato/types";
import { formatUsd } from "@/lib/format";

const W = 640;
const H = 150;
const PAD = { t: 8, b: 4 };

/** "2026-11-28" → "28/11" (sem passar por Date: evita deslocar o dia por fuso). */
export function shortDate(iso: string): string {
  const [, m, d] = iso.split("-");
  return `${d}/${m}`;
}

export interface SerieDoDia {
  key: string; // id da conta (chave de CostDay.by_account)
  nome: string;
  cor: string;
}

/**
 * Barras de gasto por dia em SVG. Acessível: o gráfico é `role="img"` com resumo, cada barra tem <title>,
 * e uma tabela só para leitor de tela traz os mesmos números. O último dia (hoje) usa a cor primária;
 * os demais, a cor `done` suavizada — ambas dos tokens, boas nos dois temas. Com `series` (plano 66, todas as contas) cada dia
 * é empilhado por conta, com legenda; a cor nunca é a única pista (nome na legenda, no <title> e na tabela).
 */
export function DayChart({ days, series }: { days: CostDay[]; series?: SerieDoDia[] }) {
  const empilhado = !!series && series.length > 0 && days.some((d) => d.by_account && Object.keys(d.by_account).length > 0);
  const max = Math.max(0, ...days.map((d) => d.cost_usd));
  const n = Math.max(1, days.length);
  const slot = W / n;
  const bw = Math.max(2, slot * 0.7);
  const resumo = `Gasto por dia, ${days.length} dias. Maior: ${formatUsd(max)}. Hoje: ${formatUsd(days.at(-1)?.cost_usd ?? 0)}.`;
  const first = days[0];
  const last = days.at(-1);
  return (
    <figure className="m-0">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={resumo} className="h-[150px] w-full" preserveAspectRatio="none">
        <line x1="0" x2={W} y1={H - PAD.b} y2={H - PAD.b} stroke="hsl(var(--border))" strokeWidth="1" />
        {empilhado &&
          days.map((d, i) => {
            // plano 66: uma fatia por conta, de baixo para cima na ordem da legenda; a altura total é a do dia
            let base = H - PAD.b;
            return (
              <g key={d.date} data-testid="day-stack">
                {series!.map((sr) => {
                  const v = d.by_account?.[sr.key] ?? 0;
                  const h = max > 0 ? ((H - PAD.t - PAD.b) * v) / max : 0;
                  if (v <= 0) return null;
                  base -= h;
                  return (
                    <rect
                      key={sr.key}
                      data-testid="day-seg"
                      data-conta={sr.key}
                      x={i * slot + (slot - bw) / 2}
                      y={base}
                      width={bw}
                      height={Math.max(h, 1)}
                      fill={sr.cor}
                    >
                      <title>{`${shortDate(d.date)} · ${sr.nome}: ${formatUsd(v)}`}</title>
                    </rect>
                  );
                })}
              </g>
            );
          })}
        {!empilhado &&
          days.map((d, i) => {
            const h = max > 0 ? ((H - PAD.t - PAD.b) * d.cost_usd) / max : 0;
            const hoje = i === days.length - 1;
            return (
              <rect
                key={d.date}
                data-testid="day-bar"
                x={i * slot + (slot - bw) / 2}
                y={H - PAD.b - h}
                width={bw}
                height={Math.max(h, d.cost_usd > 0 ? 1 : 0)}
                rx={Math.min(3, bw / 2)}
                fill={hoje ? "hsl(var(--primary))" : "hsl(var(--done) / 0.55)"}
              >
                <title>{`${shortDate(d.date)}: ${formatUsd(d.cost_usd)}`}</title>
              </rect>
            );
          })}
      </svg>
      {empilhado && (
        <ul
          aria-label="Legenda do gráfico: contas"
          className="m-0 mt-2 flex list-none flex-wrap gap-x-4 gap-y-1 p-0 text-[12px]"
          data-testid="legenda-contas"
        >
          {series!.map((sr) => (
            <li key={sr.key} className="flex items-center gap-1.5">
              <span aria-hidden="true" className="inline-block size-2.5 rounded-sm" style={{ background: sr.cor }} />
              {sr.nome}
            </li>
          ))}
        </ul>
      )}
      <figcaption className="mt-1 flex justify-between text-[11px] text-muted-foreground">
        <span>{first ? shortDate(first.date) : ""}</span>
        <span>
          <span aria-hidden="true">■ </span>
          <span className="text-primary">hoje</span> {last ? shortDate(last.date) : ""}
        </span>
      </figcaption>
      <table className="sr-only">
        <caption>Gasto por dia</caption>
        <thead>
          <tr>
            <th>Dia</th>
            <th>Gasto</th>
            {empilhado && series!.map((sr) => <th key={sr.key}>{sr.nome}</th>)}
          </tr>
        </thead>
        <tbody>
          {days.map((d) => (
            <tr key={d.date}>
              <td>{shortDate(d.date)}</td>
              <td>{formatUsd(d.cost_usd)}</td>
              {empilhado && series!.map((sr) => <td key={sr.key}>{formatUsd(d.by_account?.[sr.key] ?? 0)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  );
}
