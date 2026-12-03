import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { DAY_OPTIONS, DIAS_MAX, DIAS_MIN, diasDoMes, parseDias, rotuloDias, type DayOption } from "@/lib/budget";

const PILULA = "rounded-full px-3 py-1 text-[12px] font-medium text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none";

/**
 * Período do Dashboard (plano 270): atalhos Hoje, 7, 30, 90 dias e Este mês; "Outro…" abre ali mesmo o campo de dias
 * (1 a 90). Um período fora dos atalhos já mostra o campo aberto, com o número. Enter ou sair do campo aplica; valor
 * inválido volta ao período atual.
 */
export function FiltroPeriodo({ days, onPick }: { days: DayOption; onPick: (d: DayOption) => void }) {
  const mes = diasDoMes();
  const ehAtalho = (DAY_OPTIONS as readonly number[]).includes(days);
  const ehMes = days === mes && !ehAtalho;
  const livre = !ehAtalho && !ehMes;
  const [aberto, setAberto] = useState(livre);
  const [rascunho, setRascunho] = useState(String(days));
  const campo = useRef<HTMLInputElement>(null);
  const focar = useRef(false);

  useEffect(() => setRascunho(String(days)), [days]);
  useEffect(() => {
    if (livre) setAberto(true);
  }, [livre]);
  useEffect(() => {
    if (aberto && focar.current) {
      focar.current = false;
      campo.current?.focus();
      campo.current?.select();
    }
  }, [aberto]);

  function escolher(d: DayOption) {
    setAberto(false);
    onPick(d);
  }
  function aplicar() {
    const n = parseDias(rascunho);
    if (n === null) setRascunho(String(days));
    else if (n !== days) onPick(n);
  }

  return (
    <div role="group" aria-label="Período" className="flex flex-wrap items-center gap-1 rounded-[18px] bg-muted p-1">
      {DAY_OPTIONS.map((d) => (
        <button key={d} type="button" aria-pressed={days === d} onClick={() => escolher(d)} className={cn(PILULA, days === d && "bg-superficie-3 text-foreground")}>
          {rotuloDias(d)}
        </button>
      ))}
      <button type="button" aria-pressed={ehMes} onClick={() => escolher(mes)} title="Do dia 1 até hoje" className={cn(PILULA, ehMes && "bg-superficie-3 text-foreground")}>
        Este mês
      </button>
      {!aberto ? (
        <button
          type="button"
          aria-pressed={false}
          aria-label="Outro período"
          onClick={() => {
            focar.current = true;
            setAberto(true);
          }}
          className={PILULA}
        >
          Outro…
        </button>
      ) : (
        <label className={cn("flex items-center gap-1 rounded-full px-2 text-[12px]", livre ? "bg-superficie-3 text-foreground" : "text-muted-foreground")}>
          Últimos
          <input
            ref={campo}
            type="number"
            inputMode="numeric"
            min={DIAS_MIN}
            max={DIAS_MAX}
            aria-label="Número de dias"
            value={rascunho}
            onChange={(e) => setRascunho(e.target.value)}
            onBlur={aplicar}
            onKeyDown={(e) => e.key === "Enter" && aplicar()}
            className={cn("w-12 rounded-full border bg-background px-1.5 py-0.5 text-center tabular-nums text-foreground", parseDias(rascunho) === null ? "border-err" : "border-border")}
          />
          {Number(rascunho) === 1 ? "dia" : "dias"}
        </label>
      )}
    </div>
  );
}
