import { useCallback, useEffect, useState } from "react";
import { marcarTourVisto, tourAuto, tourVisto } from "@/lib/tour";

/**
 * Estado do tour (plano 74). Abre sozinho uma vez por instalação, quando `podeAbrir` (a tela certa já está na frente da pessoa,
 * depois dos Primeiros passos); o "visto" é gravado na abertura, então recarregar no meio não repete. `abrir` refaz a pedido.
 */
export function useTour(podeAbrir: boolean) {
  const [aberto, setAberto] = useState(false);
  useEffect(() => {
    if (!podeAbrir || !tourAuto.ligado || tourVisto()) return;
    marcarTourVisto();
    setAberto(true);
  }, [podeAbrir]);
  const abrir = useCallback(() => setAberto(true), []);
  const fechar = useCallback(() => {
    marcarTourVisto(); // pular também conta: a pessoa viu e escolheu seguir
    setAberto(false);
  }, []);
  return { aberto, abrir, fechar };
}
