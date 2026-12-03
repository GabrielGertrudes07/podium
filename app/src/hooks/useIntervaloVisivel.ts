import { useEffect, useRef } from "react";

/**
 * Plano 247: setInterval que para com a janela oculta (`document.hidden`) e, ao voltar, roda `fn` na hora
 * e retoma o ritmo. Não roda `fn` na montagem (quem chama faz a primeira leitura). `ativo=false` desliga.
 */
export function useIntervaloVisivel(fn: () => void, ms: number, ativo = true): void {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    if (!ativo) return;
    let t: ReturnType<typeof setInterval> | undefined;
    const iniciar = () => {
      if (t === undefined) t = setInterval(() => ref.current(), ms);
    };
    const parar = () => {
      if (t !== undefined) clearInterval(t);
      t = undefined;
    };
    const mudou = () => {
      if (document.hidden) {
        parar();
      } else if (t === undefined) {
        ref.current();
        iniciar();
      }
    };
    if (!document.hidden) iniciar();
    document.addEventListener("visibilitychange", mudou);
    return () => {
      document.removeEventListener("visibilitychange", mudou);
      parar();
    };
  }, [ms, ativo]);
}
