import { cn } from "@/lib/cn";
import { formatPct, formatTokens } from "@/lib/format";
import { readContext, type ContextBand } from "@/lib/context";
import { useCatalogoModelos } from "@/lib/modelos";

const BARRA: Record<ContextBand, string> = {
  sem_referencia: "bg-idle",
  normal: "bg-muted-foreground",
  atencao: "bg-wait",
  critico: "bg-err",
};

/**
 * Medidor de contexto, compacto (plano 65): barra fina + porcentagem, sem "atenção" visível; a cor da barra diz a faixa
 * (neutra < 60%, âmbar até 85%, vermelha acima) e o texto completo (tokens, faixa) vai no tooltip e no leitor de tela
 * (role=meter). Plano 84 (R2-1): a porcentagem ganha o rótulo "Contexto" (sem ele o iniciante não sabe do que é o número)
 * e o tooltip explica em uma frase. Modelo sem limite conhecido: sem barra, só o total.
 */
export const EXPLICA_CONTEXTO = "Quanto da memória da conversa já foi usada.";

export function ContextMeter({ tokens, model, className }: { tokens: number; model: string; className?: string }) {
  useCatalogoModelos(); // a janela vem do catálogo do daemon: o medidor se refaz quando ele chega
  const r = readContext(tokens, model);
  const resumo = r.limit === null ? `Contexto ${formatTokens(tokens)}` : `Contexto ${formatTokens(tokens)} de ${formatTokens(r.limit)}, ${formatPct(r.pct)}, ${r.label}`;
  return (
    <div
      className={cn("flex flex-none items-center gap-2 whitespace-nowrap text-[11px] text-muted-foreground", className)}
      data-testid="context-meter"
      data-band={r.band}
      title={r.limit === null ? `${EXPLICA_CONTEXTO} Este modelo não tem limite de contexto conhecido: mostro só o total usado.` : `${EXPLICA_CONTEXTO} ${resumo}`}
    >
      {r.limit !== null && (
        <div
          role="meter"
          aria-label={resumo}
          aria-valuemin={0}
          aria-valuemax={r.limit}
          aria-valuenow={Math.min(tokens, r.limit)}
          aria-valuetext={`${resumo}. ${EXPLICA_CONTEXTO}`}
          className="h-1 w-16 min-w-[64px] flex-none overflow-hidden rounded-full bg-muted"
        >
          <div className={cn("h-full rounded-full", BARRA[r.band])} style={{ width: `${Math.min(100, r.pct)}%` }} />
        </div>
      )}
      <span className="flex-none whitespace-nowrap">
        Contexto{" "}
        <span data-testid="contexto-valor" className="tabular-nums text-foreground">
          {r.limit === null ? formatTokens(tokens) : formatPct(r.pct)}
        </span>
      </span>
    </div>
  );
}
