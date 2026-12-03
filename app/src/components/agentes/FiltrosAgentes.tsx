import { cn } from "@/lib/cn";
import type { ContagemFiltros } from "./estado";
import type { FiltroAgente } from "./tipos";

const ROTULOS: [FiltroAgente, string][] = [
  ["todos", "Todos"],
  ["precisam", "Precisam de mim"],
  ["rodando", "Rodando"],
  ["pausados", "Pausados"],
  ["rascunhos", "Rascunhos"],
  ["falharam", "Falharam"],
];

/** Filtros por estado. Botões nativos com `aria-pressed` (Tab/Enter/Espaço); só aparece o filtro com agente ou o que está ativo. */
export function FiltrosAgentes({ valor, contagem, onChange, celular }: { valor: FiltroAgente; contagem: ContagemFiltros; onChange: (f: FiltroAgente) => void; celular?: boolean }) {
  return (
    <div role="group" aria-label="Filtrar agentes por estado" className="flex flex-wrap gap-1.5">
      {ROTULOS.filter(([k]) => k === "todos" || k === valor || contagem[k] > 0).map(([k, rotulo]) => (
        <button
          key={k}
          type="button"
          aria-pressed={valor === k}
          onClick={() => onChange(k)}
          className={cn(
            "inline-flex items-center gap-1 rounded-full border px-3 text-[12px] font-medium focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
            celular ? "min-h-[44px]" : "min-h-[32px]",
            valor === k ? "border-transparent bg-muted text-foreground" : "border-border text-muted-foreground hover:text-foreground",
          )}
        >
          {rotulo} <span className="tabular-nums">{contagem[k]}</span>
        </button>
      ))}
    </div>
  );
}
