import { useEffect, useState } from "react";
import type { Session } from "@contrato/types";
import { formatUsd } from "@/lib/format";
import { Button } from "./ui";
import { ColunaChat } from "./chat/ColunaChat";

/** Abaixo disto (tokens de contexto) regravar o cache custa pouco: sem aviso. */
export const CONTEXTO_MINIMO_AVISO = 50_000;

type Campos = Pick<Session, "status" | "context_tokens"> & Partial<Pick<Session, "cache_frio_desde" | "custo_retomar_usd">>;

/** Plano 24: a sessão parada tem o cache de prompt frio e contexto grande (retomar custa uma regravação inteira). */
export function cacheFrioAgora(s: Campos, agora: number): boolean {
  if (s.status !== "parada" || !s.cache_frio_desde || !s.custo_retomar_usd || s.context_tokens <= CONTEXTO_MINIMO_AVISO) return false;
  const t = Date.parse(s.cache_frio_desde);
  return !Number.isNaN(t) && agora >= t;
}

/** Linha discreta acima do compositor. Só informa: nunca bloqueia o envio. */
export function AvisoCacheFrioView({ s, agora, onNovaComResumo, celular, emSegundoPlano = 0 }: { s: Campos; agora: number; onNovaComResumo?: () => void; celular?: boolean; emSegundoPlano?: number }) {
  // Com tarefa em segundo plano pendente o agente retoma sozinho, sem o dono mandar nada: o aviso de "retomar custa" seria ruído.
  if (emSegundoPlano > 0 || !cacheFrioAgora(s, agora)) return null;
  return (
    <ColunaChat celular={celular}>
    <div data-testid="aviso-cache-frio" className="flex flex-wrap items-center gap-x-3 gap-y-1 pb-1 text-[12px] text-wait-text">
      <span>Cache frio: retomar custa ~{formatUsd(s.custo_retomar_usd ?? 0)}. Se for assunto novo, abra sessão nova.</span>
      {onNovaComResumo && (
        <Button type="button" variant="ghost" onClick={onNovaComResumo}>
          Nova sessão com resumo
        </Button>
      )}
    </div>
    </ColunaChat>
  );
}

export function AvisoCacheFrio({ s, onNovaComResumo, celular, emSegundoPlano }: { s: Campos; onNovaComResumo?: () => void; celular?: boolean; emSegundoPlano?: number }) {
  const [agora, setAgora] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setAgora(Date.now()), 15_000);
    return () => clearInterval(t);
  }, []);
  return <AvisoCacheFrioView s={s} agora={agora} onNovaComResumo={onNovaComResumo} celular={celular} emSegundoPlano={emSegundoPlano} />;
}
