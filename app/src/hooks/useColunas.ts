import { useCallback, useEffect, useRef, useState } from "react";
import { ALCA, clampLateral, efetivo, lerLayout, PADRAO, salvarLayout, type Layout } from "@/lib/layout";

export type Lado = "esq" | "dir";

/** Larguras das colunas laterais: medidas na área `ref`, salvas no localStorage e sempre dentro dos limites. */
export function useColunas(trilho = 0) {
  const ref = useRef<HTMLDivElement>(null);
  const [salvo, setSalvo] = useState<Layout>(() => lerLayout());
  const [total, setTotal] = useState(0);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const medir = () => setTotal(el.clientWidth);
    medir();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(medir);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const atual = efetivo(salvo, total, trilho);
  const outrosDe = (lado: Lado, l: Layout) => (trilho > 0 ? trilho + ALCA : (lado === "esq" ? l.dir : l.esq) + 2 * ALCA);

  const mudar = useCallback(
    (lado: Lado, px: number, persistir: boolean) => {
      const base = efetivo(salvo, total, trilho);
      const outros = trilho > 0 ? trilho + ALCA : (lado === "esq" ? base.dir : base.esq) + 2 * ALCA;
      // a outra lateral guarda o que o dono escolheu (não o valor encolhido por uma janela pequena)
      const prox = { ...salvo, [lado]: clampLateral(px, total, outros) };
      if (persistir) salvarLayout(prox);
      setSalvo(prox);
    },
    [salvo, total, trilho],
  );

  const limites = (lado: Lado) => {
    const outros = outrosDe(lado, atual);
    return { min: clampLateral(0, total, outros), max: clampLateral(Number.MAX_SAFE_INTEGER, total, outros) };
  };

  return { ref, atual, mudar, limites, reset: (lado: Lado) => mudar(lado, PADRAO[lado], true) };
}
