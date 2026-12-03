// Plano 274: medição para lib/flutuante.ts. Só lê geometria do DOM e guarda o resultado em estado; sem reposicionar na mão.
import { useLayoutEffect, useState, type RefObject } from "react";
import { ajustarPopover, areaVisivel, ladoDoSubmenu, type AjustePopover, type LadoSubmenu } from "@/lib/flutuante";

const igual = (a: AjustePopover, b: AjustePopover) => a.dx === b.dx && a.vertical === b.vertical && a.alturaMax === b.alturaMax && a.rolagem === b.rolagem;

/** Observa resize da janela e do elemento; chama `medir` agora e a cada mudança. Devolve a limpeza. */
function observar(el: Element | null, medir: () => void): () => void {
  medir();
  window.addEventListener("resize", medir);
  const ro = typeof ResizeObserver === "undefined" || !el ? null : new ResizeObserver(medir);
  if (el) ro?.observe(el);
  return () => {
    window.removeEventListener("resize", medir);
    ro?.disconnect();
  };
}

const INICIAL: AjustePopover = { dx: 0, vertical: "acima", alturaMax: Infinity, rolagem: false };

/** Mantém o painel aberto a partir de `ancora` dentro da janela: clamp horizontal, flip vertical e altura máxima com rolagem. */
export function useAjustePopover(aberto: boolean, painel: RefObject<HTMLElement | null>, ancora: RefObject<HTMLElement | null>, o: { alinhar: "inicio" | "fim"; preferir: "acima" | "abaixo" }): AjustePopover {
  const [ajuste, setAjuste] = useState<AjustePopover>({ ...INICIAL, vertical: o.preferir });
  const { alinhar, preferir } = o;
  useLayoutEffect(() => {
    const p = painel.current;
    const a = ancora.current;
    if (!aberto || !p || !a) return;
    // offsetWidth/scrollHeight não mudam com o transform nem com o max-height que nós mesmos aplicamos.
    const medir = () => {
      const novo = ajustarPopover(a.getBoundingClientRect(), { largura: p.offsetWidth, altura: p.scrollHeight }, areaVisivel(p), { alinhar, preferir });
      setAjuste((atual) => (igual(atual, novo) ? atual : novo));
    };
    return observar(p, medir);
  }, [aberto, painel, ancora, alinhar, preferir]);
  return ajuste;
}

/**
 * Lado do submenu em relação ao painel `painel` (o que já está aberto). Mede quando `ativo` liga (submenu aberto) e quando a janela muda.
 * Painel com rolagem (`data-rolagem` no popover) não deixa nada flutuar para fora dele: vira "empilhado".
 */
export function useLadoSubmenu(ativo: boolean, painel: RefObject<HTMLElement | null>, largura: number, preferir: "esquerda" | "direita"): LadoSubmenu {
  const [lado, setLado] = useState<LadoSubmenu>(preferir);
  useLayoutEffect(() => {
    const p = painel.current;
    if (!ativo || !p) return;
    const medir = () => {
      const pop = p.closest<HTMLElement>("[data-popover-compositor]") ?? p;
      if (pop.dataset.rolagem === "true") return setLado("empilhado");
      setLado(ladoDoSubmenu(pop.getBoundingClientRect(), largura, areaVisivel(pop), { preferir }));
    };
    medir();
    // o resize da janela também move o painel (clamp): espera o quadro para ler a posição já corrigida.
    let q = 0;
    const aoRedimensionar = () => {
      cancelAnimationFrame(q);
      q = requestAnimationFrame(medir);
    };
    window.addEventListener("resize", aoRedimensionar);
    return () => {
      cancelAnimationFrame(q);
      window.removeEventListener("resize", aoRedimensionar);
    };
  }, [ativo, painel, largura, preferir]);
  return lado;
}
