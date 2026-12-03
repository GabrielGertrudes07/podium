import { useRef, type KeyboardEvent } from "react";
import { cn } from "@/lib/cn";

/**
 * Escolha única entre poucas opções (controle segmentado, padrão radiogroup): setas movem e escolhem, Home/End vão às
 * pontas, Tab entra no grupo uma vez só. Usado em "US$ | Tokens" e em "Por tipo | Por conta | Por modelo".
 */
export function Segmentado<T extends string>({ rotulo, opcoes, valor, onChange }: { rotulo: string; opcoes: readonly { id: T; rotulo: string }[]; valor: T; onChange: (v: T) => void }) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  function tecla(e: KeyboardEvent<HTMLButtonElement>, i: number) {
    const n = opcoes.length;
    const para = e.key === "ArrowRight" || e.key === "ArrowDown" ? (i + 1) % n : e.key === "ArrowLeft" || e.key === "ArrowUp" ? (i + n - 1) % n : e.key === "Home" ? 0 : e.key === "End" ? n - 1 : -1;
    if (para < 0) return;
    e.preventDefault();
    onChange(opcoes[para]!.id);
    refs.current[para]?.focus();
  }
  return (
    <div role="radiogroup" aria-label={rotulo} className="flex shrink-0 gap-1 rounded-full bg-muted p-1">
      {opcoes.map((m, i) => {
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
              "rounded-full px-3 py-1 text-[12px] font-medium text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none",
              on && "bg-superficie-3 text-foreground",
            )}
          >
            {m.rotulo}
          </button>
        );
      })}
    </div>
  );
}
