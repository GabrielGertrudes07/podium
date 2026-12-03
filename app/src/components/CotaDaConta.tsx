import type { ReactNode } from "react";
import type { Account } from "@contrato/types";
import { clampPct, motivoDaCota, resetEmSP, resetHoraSP, semJanelaAtiva, semLeituraDeCota } from "@/lib/accounts";
import { cn } from "@/lib/cn";

function Barra({ rotulo, pct, reset, semJanela }: { rotulo: string; pct: number; reset: string; semJanela: boolean }) {
  const v = clampPct(pct);
  return (
    <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
      <span className="w-6 flex-none">{rotulo}</span>
      <span
        role="meter"
        aria-label={`Uso em ${rotulo}`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={v}
        className="relative h-1.5 w-14 flex-none overflow-hidden rounded-full bg-muted"
      >
        <span className={cn("absolute inset-y-0 left-0 rounded-full", v >= 90 ? "bg-err" : v >= 70 ? "bg-wait" : "bg-run")} style={{ width: `${v}%` }} />
      </span>
      <span className="w-8 flex-none tabular-nums text-foreground">{v}%</span>
      <span>{reset ? `renova ${reset}` : semJanela ? "sem janela ativa" : ""}</span>
    </div>
  );
}

/** Passou disto, a conta está quase no limite (mesmo corte da barra vermelha). */
const QUASE_NO_LIMITE = 90;

/**
 * Plano 79 (P4), visual do plano 01: linha única para escolher conta. `rotulo` (indicador + nome) fica à esquerda; à direita,
 * barra curta de uso + "X%" (maior das duas janelas) e, perto do teto, o selo "quase no limite". O motivo (leitura velha,
 * sem login…) vai numa segunda linha discreta de uma linha só; texto completo no title e em texto para leitor de tela.
 * Os números de cada janela e a renovação ficam no hover (title) e no sr-only.
 */
function CotaResumo({ a, agora, rotulo }: { a: Account; agora: Date; rotulo?: ReactNode }) {
  const motivo = motivoDaCota(a, agora);
  const semDado = semLeituraDeCota(a);
  const p5 = clampPct(a.window_5h.used_pct);
  const p7 = clampPct(a.window_7d.used_pct);
  const maior = Math.max(p5, p7);
  const r5 = resetEmSP(a.window_5h.resets_at);
  const r7 = resetEmSP(a.window_7d.resets_at);
  const detalhe = `Janela de 5 h: ${p5}% usado${r5 ? `, renova ${r5}` : ""}. Janela de 7 dias: ${p7}% usado${r7 ? `, renova ${r7}` : ""}.`;
  const esgotada = !semDado && maior >= 100;
  const quase = !semDado && !esgotada && maior >= QUASE_NO_LIMITE;
  const rEsgota = [a.window_5h, a.window_7d].filter((w) => clampPct(w.used_pct) >= 100).map((w) => resetHoraSP(w.resets_at)).filter(Boolean).sort().pop() ?? "";
  const textoMotivo = semDado ? (motivo ? motivo.texto : "Sem dado de cota para esta conta.") : motivo?.texto;
  return (
    <>
      <span className="flex w-full items-center gap-2">
        {rotulo}
        {esgotada && <span data-testid="cota-esgotada" className="flex-none rounded-full bg-err/15 px-1.5 py-0.5 text-[11px] font-medium text-err">{rEsgota ? `esgotada, renova ${rEsgota}` : "esgotada"}</span>}
        {quase && <span data-testid="cota-quase-limite" className="flex-none rounded-full bg-err/15 px-1.5 py-0.5 text-[11px] font-medium text-err">quase no limite</span>}
        <span className="flex-1" />
        {semDado ? (
          <span data-testid="cota-sem-dado" className="flex-none text-[11px] text-muted-foreground">sem dado</span>
        ) : (
          <span data-testid="cota-resumo" title={detalhe} className="flex flex-none items-center gap-2 text-[11px]">
            <span
              role="meter"
              aria-label="Maior uso entre as janelas"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={maior}
              className="relative h-1.5 w-16 flex-none overflow-hidden rounded-full bg-muted"
            >
              <span className={cn("absolute inset-y-0 left-0 rounded-full", maior >= 90 ? "bg-err" : maior >= 70 ? "bg-wait" : "bg-run")} style={{ width: `${maior}%` }} />
            </span>
            <span aria-hidden="true" className="w-8 flex-none text-right tabular-nums text-foreground">{maior}%</span>
            <span className="sr-only">{`${maior}% usado. ${detalhe}`}</span>
          </span>
        )}
      </span>
      {textoMotivo && (
        <span
          data-testid="cota-motivo"
          title={textoMotivo}
          className={cn("block w-full truncate pl-6 text-[11px]", semDado ? "text-muted-foreground" : motivo?.pedeLogin ? "text-err" : "text-aviso-texto")}
        >
          {textoMotivo}
        </span>
      )}
    </>
  );
}

/** Cota real da conta: barras de 5 h e 7 d com o texto do uso e da renovação (nunca só cor). Sem leitura nova, diz o motivo (plano 72). */
export function CotaDaConta({ a, agora, resumo, rotulo }: { a: Account; agora: Date; resumo?: boolean; rotulo?: ReactNode }) {
  if (resumo) return <CotaResumo a={a} agora={agora} rotulo={rotulo} />;
  const motivo = motivoDaCota(a, agora);
  if (semLeituraDeCota(a))
    return <p className="text-[11px] text-muted-foreground">{motivo ? motivo.texto : "Sem dado de cota para esta conta."}</p>;
  return (
    <>
      <div className="flex flex-wrap gap-x-4 gap-y-0.5">
        <Barra rotulo="5 h" pct={a.window_5h.used_pct} reset={resetEmSP(a.window_5h.resets_at)} semJanela={semJanelaAtiva(a, a.window_5h)} />
        <Barra rotulo="7 d" pct={a.window_7d.used_pct} reset={resetEmSP(a.window_7d.resets_at)} semJanela={semJanelaAtiva(a, a.window_7d)} />
      </div>
      {motivo && <p className={cn("text-[11px]", motivo.pedeLogin ? "text-err" : "text-aviso-texto")}>{motivo.texto}</p>}
    </>
  );
}
