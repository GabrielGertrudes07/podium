import { useId, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import type { Account, CostTokenSeries } from "@contrato/types";
import { cn } from "@/lib/cn";
import { formatTokens } from "@/lib/format";
import { dataDoPonto, linhasDe, MODOS_TOKENS, readModoTokens, rotuloEixo, saveModoTokens, tetoDoEixo, totalDaSerie, type ModoTokens } from "@/lib/tokensSerie";
import { Skeleton } from "./Skeleton";

const W = 1000; // coordenadas internas do SVG (esticado à largura do cartão; o traço não estica: non-scaling-stroke)
const H = 100;

/** Filtro de 3 opções (controle segmentado): setas movem e escolhem, Tab entra no grupo uma vez só (padrão radiogroup). */
function Segmentado({ valor, onChange }: { valor: ModoTokens; onChange: (m: ModoTokens) => void }) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  function tecla(e: KeyboardEvent<HTMLButtonElement>, i: number) {
    const n = MODOS_TOKENS.length;
    const para = e.key === "ArrowRight" || e.key === "ArrowDown" ? (i + 1) % n : e.key === "ArrowLeft" || e.key === "ArrowUp" ? (i + n - 1) % n : e.key === "Home" ? 0 : e.key === "End" ? n - 1 : -1;
    if (para < 0) return;
    e.preventDefault();
    onChange(MODOS_TOKENS[para]!.id);
    refs.current[para]?.focus();
  }
  return (
    <div role="radiogroup" aria-label="O que as linhas mostram" className="flex gap-1 rounded-full bg-muted p-1">
      {MODOS_TOKENS.map((m, i) => {
        const on = m.id === valor;
        return (
          <button
            key={m.id}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={on ? 0 : -1}
            onClick={() => onChange(m.id)}
            onKeyDown={(e) => tecla(e, i)}
            className={cn(
              "rounded-full px-3 py-1 text-[12px] font-medium text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              on && "bg-card text-foreground shadow-sm",
            )}
          >
            {m.rotulo}
          </button>
        );
      })}
    </div>
  );
}

/**
 * Tokens ao longo do tempo (plano 39): linhas em SVG, com legenda, tooltip (passe o mouse ou use ←/→ no gráfico) e uma
 * tabela só para leitor de tela com os mesmos números. Eixo X por dia, ou por hora em "Hoje". A cor nunca é a única pista:
 * legenda e tooltip trazem o nome, e "Outros" é tracejado.
 * Estados: `carregando` (esqueleto), `serie` ausente (daemon antigo, sem a série) e sem uso no período.
 */
export function TokensChart({ serie, contas, carregando = false }: { serie?: CostTokenSeries; contas: Account[]; carregando?: boolean }) {
  const [modo, setModo] = useState<ModoTokens>(() => readModoTokens());
  const [ativo, setAtivo] = useState<number | null>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipId = useId();
  const linhas = useMemo(() => (serie ? linhasDe(modo, serie, contas) : []), [modo, serie, contas]);
  const pontos = serie?.points ?? [];
  const n = pontos.length;

  function escolher(m: ModoTokens) {
    saveModoTokens(m);
    setModo(m);
  }

  const filtro = <Segmentado valor={modo} onChange={escolher} />;

  if (carregando) {
    return (
      <div role="status" aria-busy="true" aria-label="Carregando tokens…" data-testid="tokens-carregando">
        <div className="mb-2 flex justify-end">{filtro}</div>
        <Skeleton className="h-[180px] w-full" />
      </div>
    );
  }
  if (!serie) {
    return (
      <p role="alert" className="rounded-2xl border border-err/50 bg-err/10 px-4 py-2 text-err" data-testid="tokens-erro">
        Este daemon ainda não envia a série de tokens. Atualize o daemon para ver o gráfico.
      </p>
    );
  }
  if (linhas.length === 0) {
    return (
      <div>
        <div className="mb-2 flex justify-end">{filtro}</div>
        <p role="status" className="rounded-2xl bg-muted px-4 py-2 text-muted-foreground" data-testid="tokens-vazio">
          Sem uso de tokens neste período. Escolha outro período ou outra conta.
        </p>
      </div>
    );
  }

  const max = Math.max(0, ...linhas.flatMap((l) => l.valores));
  const teto = tetoDoEixo(max);
  const x = (i: number) => (n <= 1 ? 50 : (i / (n - 1)) * 100); // % da largura
  const y = (v: number) => 100 - (v / teto) * 100; // % da altura
  const caminho = (valores: number[]) => valores.map((v, i) => `${i === 0 ? "M" : "L"}${((x(i) / 100) * W).toFixed(1)} ${((y(v) / 100) * H).toFixed(1)}`).join(" ");
  const ticks = [teto, teto / 2, 0];
  const total = totalDaSerie(serie);
  const horas = serie.granularity === "hour";
  const resumo = `Tokens ${horas ? "por hora, hoje" : `por dia, ${n} dias`}, ${MODOS_TOKENS.find((m) => m.id === modo)!.rotulo.toLowerCase()}. Total no período: ${formatTokens(total)}. Pico: ${formatTokens(max)}.`;

  function mover(e: PointerEvent<HTMLDivElement>) {
    const r = plotRef.current?.getBoundingClientRect();
    if (!r || r.width <= 0 || n === 0) return;
    const f = Math.min(1, Math.max(0, (e.clientX - r.left) / r.width));
    setAtivo(n <= 1 ? 0 : Math.round(f * (n - 1)));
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

  // rótulos do eixo X: no máximo ~6, sempre o primeiro e o último
  const passo = Math.max(1, Math.ceil(n / 6));
  const rotulos = pontos.map((p, i) => ({ i, t: p.t })).filter(({ i }) => i % passo === 0 || i === n - 1);
  const ladoEsq = ativo !== null && ativo > (n - 1) / 2; // tooltip vai para o lado com mais espaço

  return (
    <div>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <span className="text-[12px] text-muted-foreground">{horas ? "Por hora (hoje, horário de São Paulo)" : "Por dia (horário de São Paulo)"}</span>
        {filtro}
      </div>
      <figure className="m-0">
        <div className="flex gap-2">
          <div aria-hidden="true" className="relative h-[180px] w-12 shrink-0 text-right text-[11px] tabular-nums text-muted-foreground">
            {ticks.map((t) => (
              <span key={t} className="absolute right-0 -translate-y-1/2" style={{ top: `${y(t)}%` }}>
                {formatTokens(t)}
              </span>
            ))}
          </div>
          <div
            ref={plotRef}
            role="group"
            aria-label={resumo}
            aria-describedby={ativo !== null ? tipId : undefined}
            tabIndex={0}
            data-testid="tokens-plot"
            onPointerMove={mover}
            onPointerLeave={() => setAtivo(null)}
            onFocus={() => setAtivo((a) => a ?? n - 1)}
            onBlur={() => setAtivo(null)}
            onKeyDown={tecla}
            className="relative h-[180px] min-w-0 flex-1 rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true" className="absolute inset-0 size-full overflow-visible">
              {ticks.map((t) => (
                <line key={t} x1="0" x2={W} y1={(y(t) / 100) * H} y2={(y(t) / 100) * H} stroke="hsl(var(--border))" strokeWidth="1" vectorEffect="non-scaling-stroke" />
              ))}
              {linhas.map((l) => (
                <path
                  key={l.key}
                  data-testid="tokens-linha"
                  data-key={l.key}
                  d={caminho(l.valores)}
                  fill="none"
                  stroke={l.cor}
                  strokeWidth="2"
                  strokeLinejoin="round"
                  strokeLinecap="round"
                  strokeDasharray={l.tracejada ? "6 4" : undefined}
                  vectorEffect="non-scaling-stroke"
                />
              ))}
            </svg>
            {/* poucos pontos (ex.: "Hoje" logo após a meia-noite): a linha não tem comprimento, então marca cada ponto */}
            {n <= 2 &&
              linhas.flatMap((l) =>
                l.valores.map((v, i) => (
                  <span key={`${l.key}-${i}`} aria-hidden="true" className="absolute size-2 -translate-x-1/2 -translate-y-1/2 rounded-full" style={{ left: `${x(i)}%`, top: `${y(v)}%`, background: l.cor }} />
                )),
              )}
            {ativo !== null && pontos[ativo] && (
              <>
                <span aria-hidden="true" data-testid="tokens-guia" className="absolute inset-y-0 w-px bg-foreground/30" style={{ left: `${x(ativo)}%` }} />
                {linhas.map((l) => (
                  <span key={l.key} aria-hidden="true" className="absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-card" style={{ left: `${x(ativo)}%`, top: `${y(l.valores[ativo]!)}%`, background: l.cor }} />
                ))}
                <div
                  id={tipId}
                  role="tooltip"
                  data-testid="tokens-tooltip"
                  className="pointer-events-none absolute top-0 z-10 min-w-[9rem] rounded-2xl border border-border bg-popover px-3 py-2 text-[12px] shadow-lg"
                  style={{ left: `${x(ativo)}%`, transform: ladoEsq ? "translateX(calc(-100% - 10px))" : "translateX(10px)" }}
                >
                  <div className="mb-1 font-medium">{dataDoPonto(pontos[ativo]!.t)}</div>
                  <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
                    {linhas.map((l) => (
                      <li key={l.key} className="flex items-center gap-2">
                        <span aria-hidden="true" className="inline-block h-0.5 w-3 shrink-0 rounded" style={{ background: l.cor }} />
                        <span className="flex-1">{l.nome}</span>
                        <span className="tabular-nums">{formatTokens(l.valores[ativo]!)}</span>
                      </li>
                    ))}
                  </ul>
                </div>
              </>
            )}
          </div>
        </div>
        <div aria-hidden="true" className="relative ml-14 mt-1 h-4 text-[11px] text-muted-foreground">
          {rotulos.map(({ i, t }) => (
            <span key={t} className="absolute -translate-x-1/2 whitespace-nowrap" style={{ left: `${x(i)}%` }}>
              {rotuloEixo(t)}
            </span>
          ))}
        </div>
        <ul aria-label="Legenda do gráfico de tokens" data-testid="tokens-legenda" className="m-0 mt-2 flex list-none flex-wrap gap-x-4 gap-y-1 p-0 text-[12px]">
          {linhas.map((l) => (
            <li key={l.key} className="flex items-center gap-1.5">
              <svg aria-hidden="true" width="16" height="4" className="shrink-0">
                <line x1="0" x2="16" y1="2" y2="2" stroke={l.cor} strokeWidth="3" strokeDasharray={l.tracejada ? "4 3" : undefined} />
              </svg>
              {l.nome}
              <span className="tabular-nums text-muted-foreground">{formatTokens(l.total)}</span>
            </li>
          ))}
        </ul>
        <table className="sr-only">
          <caption>{resumo}</caption>
          <thead>
            <tr>
              <th>{horas ? "Hora" : "Dia"}</th>
              {linhas.map((l) => (
                <th key={l.key}>{l.nome}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {pontos.map((p, i) => (
              <tr key={p.t}>
                <th>{dataDoPonto(p.t)}</th>
                {linhas.map((l) => (
                  <td key={l.key}>{formatTokens(l.valores[i]!)}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </figure>
    </div>
  );
}
