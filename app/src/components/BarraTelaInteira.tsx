import { tituloOuPadrao } from "@/lib/titulo";
import type { Session } from "@contrato/types";
import { formatUsd } from "@/lib/format";
import { custoTotal, dicaSegundoPlano, esperandoSegundoPlano, motivoParada, ROTULO_SEGUNDO_PLANO } from "@/lib/sessions";
import { AgentIcon } from "./AgentIcon";
import { StatusDot } from "./StatusDot";

/** Barra fina do modo tela inteira (plano 30): título, estado, custo e o botão "Sair da tela inteira" (plano 73: sempre visível, com ícone e texto). */
export function BarraTelaInteira({ session: s, onVoltar }: { session: Session; onVoltar: () => void }) {
  return (
    <div data-testid="barra-tela-inteira" className="flex flex-none items-center gap-3 border-b border-border px-4 py-1.5">
      <AgentIcon agent={s.agent} />
      <span title={tituloOuPadrao(s.title)} className="min-w-0 flex-1 truncate text-[13px] font-semibold">
        {tituloOuPadrao(s.title)}
      </span>
      <span className="flex-none whitespace-nowrap">
        <StatusDot status={esperandoSegundoPlano(s) ? "ativa" : s.status} rotulo={esperandoSegundoPlano(s) ? ROTULO_SEGUNDO_PLANO : undefined} motivo={motivoParada(s)} dica={dicaSegundoPlano(s, new Date())} semCorte />
      </span>
      <span className="flex-none whitespace-nowrap text-[12px] font-medium tabular-nums text-run">{formatUsd(custoTotal(s))}</span>
      <button
        type="button"
        onClick={onVoltar}
        data-testid="sair-tela-inteira"
        title="Sair da tela inteira e voltar à lista (Ctrl+Q)"
        className="inline-flex min-h-[44px] flex-none items-center gap-1.5 whitespace-nowrap rounded-full border border-border bg-card px-3 text-[12px] font-medium hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary md:min-h-[32px]"
      >
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M8 3v3a2 2 0 0 1-2 2H3M21 8h-3a2 2 0 0 1-2-2V3M3 16h3a2 2 0 0 1 2 2v3M16 21v-3a2 2 0 0 1 2-2h3" />
        </svg>
        Sair da tela inteira <span className="hidden text-muted-foreground sm:inline">· Esc ou Ctrl+Q</span>
      </button>
    </div>
  );
}
