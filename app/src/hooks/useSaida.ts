import { useCallback, useEffect, useRef, useState } from "react";
import { duracaoSaida, reduceMotion } from "@/lib/motion";

/**
 * Fechar de trás para frente (plano 25, item C): `fechar` marca `saindo` (a caixa toca a animação inversa) e só chama
 * `onClose` ao fim da saída. Com movimento reduzido chama na hora. Só para dispensas sem efeito colateral (Esc, fundo):
 * ação que decide algo chama `onClose` direto, sem esperar animação.
 */
export function useSaida(onClose: () => void) {
  const fecha = useRef(onClose);
  fecha.current = onClose;
  const [saindo, setSaindo] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const jaPediu = useRef(false);
  useEffect(() => () => clearTimeout(timer.current), []);
  const fechar = useCallback(() => {
    if (jaPediu.current) return;
    jaPediu.current = true;
    if (reduceMotion()) {
      jaPediu.current = false; // sem espera: cada pedido vale
      fecha.current();
      return;
    }
    setSaindo(true);
    timer.current = setTimeout(() => fecha.current(), duracaoSaida());
  }, []);
  return { saindo, fechar };
}
