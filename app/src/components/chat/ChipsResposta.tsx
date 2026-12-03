// Plano 177: respostas rápidas acima do compositor. Toque envia a frase; segurar (~450 ms) ou Shift+clique coloca a frase no campo
// para editar antes. Quem decide quais chips aparecem é `escolherChips` (regras, sem LLM); aqui só o gesto.
import { useRef } from "react";
import type { Chip } from "@/lib/chat/chips";
import { cn } from "@/lib/cn";

export const SEGURAR_MS = 450;

export function ChipsResposta({ chips, onEnviar, onEditar, className }: { chips: Chip[]; onEnviar: (frase: string) => void; onEditar: (frase: string) => void; className?: string }) {
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const longo = useRef(false); // o segurar já editou: o click que vem logo depois não envia

  if (chips.length === 0) return null;
  const limpar = () => {
    if (timer.current) clearTimeout(timer.current);
    timer.current = null;
  };
  return (
    <div data-testid="chips-resposta" role="group" aria-label="Respostas rápidas" className={cn("flex flex-wrap gap-2", className)}>
      {chips.map((c) => (
        <button
          key={c.id}
          type="button"
          data-chip={c.id}
          title="Toque para enviar; segure (ou Shift+clique) para editar antes"
          onPointerDown={() => {
            longo.current = false;
            limpar();
            timer.current = setTimeout(() => {
              timer.current = null;
              longo.current = true;
              onEditar(c.texto);
            }, SEGURAR_MS);
          }}
          onPointerUp={limpar}
          onPointerLeave={limpar}
          onPointerCancel={limpar}
          onContextMenu={(e) => { if (longo.current) e.preventDefault(); }}
          onClick={(e) => {
            if (longo.current) {
              longo.current = false;
              return;
            }
            if (e.shiftKey) onEditar(c.texto);
            else onEnviar(c.texto);
          }}
          className="inline-flex min-h-[44px] select-none items-center rounded-full bg-muted px-4 text-[13px] text-foreground transition-colors hover:bg-muted/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:min-h-[34px]"
        >
          {c.texto}
        </button>
      ))}
    </div>
  );
}
