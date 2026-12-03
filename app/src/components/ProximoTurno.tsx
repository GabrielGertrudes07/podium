import { useEffect, useState } from "react";
import type { SessionCost } from "@contrato/types";
import type { CostStore } from "@/lib/costStore";
import { useSessionCost } from "@/hooks/useCost";
import { useIntervaloVisivel } from "@/hooks/useIntervaloVisivel";
import { formatUsd } from "@/lib/format";

/** Segundos que faltam para o cache expirar (negativo/0 = expirou); null sem uso registrado. */
export function segundosParaExpirar(c: Pick<SessionCost, "ultimo_uso" | "ttl_cache">, agora: number): number | null {
  if (!c.ultimo_uso || c.ttl_cache <= 0) return null;
  const t = Date.parse(c.ultimo_uso);
  if (Number.isNaN(t)) return null;
  return Math.max(0, Math.ceil((t + c.ttl_cache * 1000 - agora) / 1000));
}

export function mmss(seg: number): string {
  const m = Math.floor(seg / 60);
  return `${String(m).padStart(2, "0")}:${String(seg % 60).padStart(2, "0")}`;
}

/** Estimativa do próximo turno com contagem regressiva do cache (plano 110). Sempre rotulada como estimativa. */
export function ProximoTurnoView({ c, agora }: { c: SessionCost; agora: number }) {
  const n = c.custo_proximo_turno_estimado;
  const falta = segundosParaExpirar(c, agora);
  if (!n || falta === null) return null;
  const frio = falta === 0;
  return (
    <span
      data-testid="proximo-turno"
      title="Estimativa só do contexto (sem a resposta). Cache quente relê o contexto; cache frio regrava tudo."
      className={frio ? "text-[11px] text-aviso-texto" : "text-[11px] text-muted-foreground"}
    >
      próximo turno ≈ {formatUsd(frio ? n.frio : n.quente)} (estimativa
      {frio ? "; cache expirou" : `; cache expira em ${mmss(falta)}`})
    </span>
  );
}

/** Plano 247: tick de 1 s só perto do limite (contagem mudando à vista); longe dele, 1 min; sem contagem visível, nada. */
export const TICK_PERTO_MS = 1000;
export const TICK_LONGE_MS = 60_000;
export const JANELA_PERTO_S = 90;
export function intervaloDoTick(c: Pick<SessionCost, "ultimo_uso" | "ttl_cache" | "custo_proximo_turno_estimado"> | undefined, agora: number): number | null {
  if (!c || !c.custo_proximo_turno_estimado) return null;
  const falta = segundosParaExpirar(c, agora);
  if (falta === null || falta === 0) return null; // sem contagem ou já frio: nada muda sozinho
  return falta <= JANELA_PERTO_S ? TICK_PERTO_MS : TICK_LONGE_MS;
}

export function ProximoTurno({ store, sessionId }: { store: CostStore; sessionId: string }) {
  const e = useSessionCost(store, sessionId);
  const [agora, setAgora] = useState(() => Date.now());
  const ms = intervaloDoTick(e.data ?? undefined, agora);
  useEffect(() => setAgora(Date.now()), [ms]); // mudou o ritmo: o relógio mostrado reconfere na hora
  useIntervaloVisivel(() => setAgora(Date.now()), ms ?? TICK_LONGE_MS, ms !== null);
  return e.data ? <ProximoTurnoView c={e.data} agora={agora} /> : null;
}
