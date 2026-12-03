import type { FuncionarioExecucao } from "@contrato/types";
import { quandoSP } from "@/lib/funcionarios";
import { Markdown } from "../chat/Markdown";

/** As duas entregas lado a lado: a anterior (à esquerda) e a desta execução. */
export function ComparacaoEntregas({ e, texto, anterior, antes }: { e: FuncionarioExecucao; texto: string; anterior?: FuncionarioExecucao; antes: string }) {
  return (
    <div className="grid gap-3 md:grid-cols-2">
      <div aria-label="Entrega anterior">
        <p className="mb-1 text-[11px] text-muted-foreground">Anterior · {quandoSP(anterior?.iniciou_em)}</p>
        {antes ? <Markdown texto={antes} /> : <p className="text-muted-foreground">Sem texto.</p>}
      </div>
      <div aria-label="Entrega">
        <p className="mb-1 text-[11px] text-muted-foreground">Esta · {quandoSP(e.iniciou_em)}</p>
        {texto ? <Markdown texto={texto} /> : <p className="text-[13px] text-muted-foreground">Esta execução não entregou texto.</p>}
      </div>
    </div>
  );
}
