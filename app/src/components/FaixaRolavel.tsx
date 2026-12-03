import { useCallback, useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { cn } from "@/lib/cn";
import { rolagemDaRoda, temMais } from "@/lib/faixaRolavel";

interface Props {
  children: ReactNode;
  className?: string;
  /** Classes do contêiner externo (posição/largura). */
  externoClassName?: string;
  role?: string;
  "aria-label"?: string;
  /** Referência à faixa que rola (para quem mede as abas, como o indicador do cabeçalho). */
  faixaRef?: RefObject<HTMLDivElement | null>;
}

// Faixa horizontal sem depender de touchpad: setas ‹ › só quando há conteúdo escondido, degradê na borda,
// roda vertical do mouse rola na horizontal e o foco por teclado traz o item para a vista.
export function FaixaRolavel({ children, className, externoClassName, role, "aria-label": rotulo, faixaRef }: Props) {
  const propria = useRef<HTMLDivElement>(null);
  const ref = faixaRef ?? propria;
  const [mais, setMais] = useState({ esquerda: false, direita: false });

  const medir = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    const m = temMais(el.scrollLeft, el.clientWidth, el.scrollWidth);
    setMais((a) => (a.esquerda === m.esquerda && a.direita === m.direita ? a : m));
  }, [ref]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    medir();
    const aoRolarRoda = (e: WheelEvent) => {
      const novo = rolagemDaRoda(e.deltaX, e.deltaY, el.scrollLeft, el.clientWidth, el.scrollWidth);
      if (novo === null) return;
      e.preventDefault();
      el.scrollLeft = novo;
    };
    const aoFocar = (e: FocusEvent) => (e.target as HTMLElement | null)?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    el.addEventListener("wheel", aoRolarRoda, { passive: false });
    el.addEventListener("focusin", aoFocar);
    el.addEventListener("scroll", medir, { passive: true });
    window.addEventListener("resize", medir);
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(medir) : null;
    ro?.observe(el);
    const mo = typeof MutationObserver !== "undefined" ? new MutationObserver(medir) : null;
    mo?.observe(el, { childList: true, subtree: true });
    return () => {
      el.removeEventListener("wheel", aoRolarRoda);
      el.removeEventListener("focusin", aoFocar);
      el.removeEventListener("scroll", medir);
      window.removeEventListener("resize", medir);
      ro?.disconnect();
      mo?.disconnect();
    };
  }, [ref, medir]);

  const rolar = (sentido: -1 | 1) => {
    const el = ref.current;
    if (!el) return;
    el.scrollBy({ left: sentido * Math.max(80, el.clientWidth * 0.7), behavior: "smooth" });
  };
  const seta = (lado: "esquerda" | "direita") => (
    <button
      type="button"
      tabIndex={-1}
      aria-label={lado === "esquerda" ? "Rolar para a esquerda" : "Rolar para a direita"}
      data-testid={`faixa-seta-${lado}`}
      onClick={() => rolar(lado === "esquerda" ? -1 : 1)}
      className={cn(
        "absolute inset-y-0 z-20 grid w-8 place-items-center text-[16px] text-muted-foreground hover:text-foreground",
        lado === "esquerda" ? "left-0 bg-gradient-to-r from-background via-background/90 to-transparent" : "right-0 bg-gradient-to-l from-background via-background/90 to-transparent",
      )}
    >
      <span aria-hidden="true">{lado === "esquerda" ? "‹" : "›"}</span>
    </button>
  );

  return (
    <div className={cn("relative min-w-0 max-w-full", externoClassName)}>
      <div ref={ref} role={role} aria-label={rotulo} className={cn("overflow-x-auto", className)}>
        {children}
      </div>
      {mais.esquerda && seta("esquerda")}
      {mais.direita && seta("direita")}
    </div>
  );
}
