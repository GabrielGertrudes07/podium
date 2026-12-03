import { useId, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import type { CostDay } from "@contrato/types";
import { cn } from "@/lib/cn";
import { formatUsd } from "@/lib/format";
import { dataDoPonto, rotuloEixo, tetoDoEixo } from "@/lib/tokensSerie";
import { hojeEmSaoPaulo, usdEixo } from "./rotulos";

export interface SerieDoDia {
  key: string; // id da conta (chave de CostDay.by_account)
  nome: string;
  cor: string;
}

/** Largura máxima da barra em px: com poucos dias as barras ficam estreitas, nunca um bloco do tamanho do cartão. */
export const BARRA_MAX_PX = 28;
const ALTURA = "h-[170px]";

/**
 * Gasto por dia em US$ (plano 270): barras em HTML (a largura máxima é em px, não esticada com o SVG), eixo Y em US$,
 * no máximo ~6 datas no eixo X e "hoje" escrito no eixo com uma faixa de fundo (sem disputar cor com as contas).
 * Com `series` (todas as contas) cada dia é empilhado por conta, com legenda. Tooltip com o mouse ou ←/→ no gráfico,
 * e uma tabela só para leitor de tela com os mesmos números. Feito para 2 a 90 dias; 1 dia não tem forma e o
 * Dashboard mostra o uso por hora no lugar.
 */
export function GraficoGasto({ days, series, agora }: { days: CostDay[]; series?: SerieDoDia[]; agora?: Date }) {
  const [ativo, setAtivo] = useState<number | null>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipId = useId();
  const empilhado = !!series && series.length > 0 && days.some((d) => d.by_account && Object.keys(d.by_account).length > 0);
  const n = days.length;
  const max = Math.max(0, ...days.map((d) => d.cost_usd));
  const hoje = hojeEmSaoPaulo(agora);

  if (n === 0 || max <= 0) {
    return (
      <p role="status" className="rounded-2xl bg-muted px-4 py-2 text-muted-foreground" data-testid="gasto-vazio">
        Sem gasto neste período.
      </p>
    );
  }

  const teto = tetoDoEixo(max);
  const ticks = [teto, teto / 2, 0];
  const pctY = (v: number) => (v / teto) * 100; // % da altura, de baixo para cima
  const centro = (i: number) => ((i + 0.5) / n) * 100; // % da largura
  const larguraBarra = `min(${BARRA_MAX_PX}px, ${(70 / n).toFixed(3)}%)`;
  const rotuloDia = (date: string) => (date === hoje ? "hoje" : rotuloEixo(date));
  const idxHoje = days.findIndex((d) => d.date === hoje);
  const passo = Math.max(1, Math.ceil(n / 6));
  const rotulos = days.map((d, i) => ({ i, d })).filter(({ i }) => (i % passo === 0 && n - 1 - i >= passo / 2) || i === n - 1);
  const resumo = `Gasto por dia, ${n} dias. Maior dia: ${formatUsd(max)}.${idxHoje >= 0 ? ` Hoje: ${formatUsd(days[idxHoje]!.cost_usd)}.` : ""}`;
  const ladoEsq = ativo !== null && ativo > (n - 1) / 2;

  function mover(e: PointerEvent<HTMLDivElement>) {
    const r = plotRef.current?.getBoundingClientRect();
    if (!r || r.width <= 0) return;
    const f = Math.min(0.9999, Math.max(0, (e.clientX - r.left) / r.width));
    setAtivo(Math.floor(f * n));
  }
  function tecla(e: KeyboardEvent<HTMLDivElement>) {
    if (e.key === "ArrowLeft") setAtivo((a) => Math.max(0, (a ?? n) - 1));
    else if (e.key === "ArrowRight") setAtivo((a) => Math.min(n - 1, (a ?? -1) + 1));
    else if (e.key === "Home") setAtivo(0);
    else if (e.key === "End") setAtivo(n - 1);
    else if (e.key === "Escape") setAtivo(null);
    else return;
    e.preventDefault();
  }

  const dia = ativo !== null ? days[ativo] : undefined;
  const fatias = (d: CostDay) => (empilhado ? series!.map((sr) => ({ sr, v: d.by_account?.[sr.key] ?? 0 })).filter((f) => f.v > 0) : []);

  return (
    <figure className="m-0">
      <div className="flex gap-2">
        <div aria-hidden="true" className={cn("relative w-14 shrink-0 text-right text-[11px] tabular-nums text-muted-foreground", ALTURA)}>
          {ticks.map((t) => (
            <span key={t} className="absolute right-0 -translate-y-1/2 whitespace-nowrap" style={{ top: `${100 - pctY(t)}%` }}>
              {usdEixo(t)}
            </span>
          ))}
        </div>
        <div
          ref={plotRef}
          role="group"
          aria-label={resumo}
          aria-describedby={ativo !== null ? tipId : undefined}
          tabIndex={0}
          data-testid="gasto-plot"
          onPointerMove={mover}
          onPointerLeave={() => setAtivo(null)}
          onFocus={() => setAtivo((a) => a ?? n - 1)}
          onBlur={() => setAtivo(null)}
          onKeyDown={tecla}
          className={cn("relative min-w-0 flex-1 rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", ALTURA)}
        >
          {ticks.map((t) => (
            <span key={t} aria-hidden="true" className="absolute inset-x-0 h-px bg-border" style={{ top: `${100 - pctY(t)}%` }} />
          ))}
          {idxHoje >= 0 && (
            <span
              aria-hidden="true"
              data-testid="faixa-hoje"
              className="absolute inset-y-0 -translate-x-1/2 rounded-md bg-muted"
              style={{ left: `${centro(idxHoje)}%`, width: `min(${BARRA_MAX_PX + 14}px, ${(100 / n).toFixed(3)}%)` }}
            />
          )}
          {days.map((d, i) => {
            const pos = { left: `${centro(i)}%`, width: larguraBarra, height: `${pctY(d.cost_usd)}%` };
            const destaque = ativo === i;
            if (empilhado) {
              return (
                <div
                  key={d.date}
                  data-testid="day-stack"
                  aria-hidden="true"
                  className={cn("absolute bottom-0 flex -translate-x-1/2 flex-col-reverse overflow-hidden rounded-t-[3px]", destaque && "ring-2 ring-foreground/40")}
                  style={pos}
                >
                  {fatias(d).map(({ sr, v }) => (
                    <span key={sr.key} data-testid="day-seg" data-conta={sr.key} data-valor={v} className="block w-full shrink-0" style={{ height: `${(v / d.cost_usd) * 100}%`, background: sr.cor }} />
                  ))}
                </div>
              );
            }
            return (
              <span
                key={d.date}
                data-testid="day-bar"
                data-valor={d.cost_usd}
                aria-hidden="true"
                className={cn("absolute bottom-0 block -translate-x-1/2 rounded-t-[3px]", destaque && "ring-2 ring-foreground/40")}
                style={{ ...pos, minHeight: d.cost_usd > 0 ? 1 : 0, background: "hsl(var(--primary))" }}
              />
            );
          })}
          {dia && (
            <div
              id={tipId}
              role="tooltip"
              data-testid="gasto-tooltip"
              className="pointer-events-none absolute top-0 z-10 min-w-[10rem] rounded-2xl border border-border bg-popover px-3 py-2 text-[12px] shadow-lg"
              style={{ left: `${centro(ativo!)}%`, transform: ladoEsq ? "translateX(calc(-100% - 16px))" : "translateX(16px)" }}
            >
              <div className="mb-1 font-medium">
                {dia.date === hoje ? "Hoje, " : ""}
                {dataDoPonto(dia.date)}
              </div>
              <div className="flex gap-3">
                <span className="flex-1">Total</span>
                <span className="font-medium tabular-nums">{formatUsd(dia.cost_usd)}</span>
              </div>
              {fatias(dia).length > 0 && (
                <ul className="m-0 mt-1 flex list-none flex-col gap-0.5 p-0">
                  {fatias(dia).map(({ sr, v }) => (
                    <li key={sr.key} className="flex items-center gap-2">
                      <span aria-hidden="true" className="inline-block size-2.5 shrink-0 rounded-sm" style={{ background: sr.cor }} />
                      <span className="flex-1">{sr.nome}</span>
                      <span className="tabular-nums">{formatUsd(v)}</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </div>
      </div>
      <div aria-hidden="true" className="relative ml-16 mt-1 h-4 text-[11px] text-muted-foreground" data-testid="gasto-eixo-x">
        {rotulos.map(({ i, d }) => (
          <span key={d.date} className={cn("absolute -translate-x-1/2 whitespace-nowrap", d.date === hoje && "font-semibold text-foreground")} style={{ left: `${centro(i)}%` }}>
            {rotuloDia(d.date)}
          </span>
        ))}
      </div>
      {empilhado && (
        <ul aria-label="Legenda do gráfico: contas" className="m-0 mt-2 flex list-none flex-wrap gap-x-4 gap-y-1 p-0 text-[12px]" data-testid="legenda-contas">
          {series!.map((sr) => (
            <li key={sr.key} className="flex items-center gap-1.5">
              <span aria-hidden="true" className="inline-block size-2.5 rounded-sm" style={{ background: sr.cor }} />
              {sr.nome}
            </li>
          ))}
        </ul>
      )}
      <table className="sr-only">
        <caption>{resumo}</caption>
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
              <th>{dataDoPonto(d.date)}</th>
              <td>{formatUsd(d.cost_usd)}</td>
              {empilhado && series!.map((sr) => <td key={sr.key}>{formatUsd(d.by_account?.[sr.key] ?? 0)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </figure>
  );
}
