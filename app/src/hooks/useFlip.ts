import { useLayoutEffect, useRef, type RefObject } from "react";
import { reduceMotion } from "@/lib/motion";

/**
 * Reordenação suave (FLIP, plano 25, item A): quando `assinatura` (a ordem dos itens) muda, cada `[data-flip]` do
 * contêiner anima da posição antiga para a nova só com `transform` (Web Animations, compositor). Os nós não são
 * remontados: o foco do teclado fica onde estava. Sem animação com movimento reduzido ou sem suporte a `animate`.
 */
export function useFlip(raiz: RefObject<HTMLElement | null>, assinatura: string, duracao = 180) {
  const posicoes = useRef(new Map<string, number>());
  const anterior = useRef<string | null>(null);
  const mudou = anterior.current !== null && anterior.current !== assinatura;
  useLayoutEffect(() => {
    const el = raiz.current;
    if (!el) return;
    const nos = [...el.querySelectorAll<HTMLElement>("[data-flip]:not([inert])")];
    const agora = new Map<string, number>();
    for (const n of nos) agora.set(n.dataset.flip!, n.getBoundingClientRect().top + el.scrollTop);
    if (mudou && !reduceMotion()) {
      for (const n of nos) {
        const antes = posicoes.current.get(n.dataset.flip!);
        const depois = agora.get(n.dataset.flip!)!;
        if (antes === undefined || Math.abs(antes - depois) < 1 || typeof n.animate !== "function") continue;
        n.animate([{ transform: `translateY(${antes - depois}px)` }, { transform: "translateY(0)" }], { duration: duracao, easing: "cubic-bezier(.2, .8, .2, 1)" });
      }
    }
    anterior.current = assinatura;
    posicoes.current = agora;
  }, [assinatura, mudou, duracao, raiz]);
}
