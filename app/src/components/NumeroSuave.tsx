import { useEffect, useRef, useState } from "react";
import { reduceMotion } from "@/lib/motion";

/** Intervalo mínimo entre trocas visíveis: contador que muda a cada tick não pisca (plano 25, item D). */
export const INTERVALO_NUMERO_MS = 1000;

/**
 * Número que muda de valor: a troca visível acontece no máximo 1× por segundo (a primeira é imediata, as seguintes
 * esperam; o valor final sempre chega) e vem com uma transição curta de opacidade + 2 px (compositor).
 * Movimento reduzido: mostra o valor na hora, sem agrupar nem animar.
 */
export function NumeroSuave({ valor, formato, className, title }: { valor: number; formato: (n: number) => string; className?: string; title?: string }) {
  const [exibido, setExibido] = useState(valor);
  const exibidoRef = useRef(valor);
  const alvo = useRef(valor);
  const ultimaTroca = useRef(-Infinity);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const span = useRef<HTMLSpanElement>(null);
  const reduzido = reduceMotion();
  alvo.current = valor;

  useEffect(() => {
    if (reduzido || valor === exibidoRef.current || timer.current !== undefined) return; // com timer pendente, ele lê o alvo mais recente
    const espera = Math.max(0, ultimaTroca.current + INTERVALO_NUMERO_MS - Date.now());
    timer.current = setTimeout(() => {
      timer.current = undefined;
      ultimaTroca.current = Date.now();
      exibidoRef.current = alvo.current;
      setExibido(alvo.current);
    }, espera);
  }, [valor, reduzido]);

  useEffect(() => () => clearTimeout(timer.current), []);

  const primeiro = useRef(true);
  useEffect(() => {
    if (primeiro.current) {
      primeiro.current = false;
      return;
    }
    const el = span.current;
    if (!reduzido && el && typeof el.animate === "function") el.animate([{ opacity: 0.35, transform: "translateY(2px)" }, { opacity: 1, transform: "translateY(0)" }], { duration: 160, easing: "cubic-bezier(.2, .8, .2, 1)" });
  }, [exibido, reduzido]);

  return (
    <span ref={span} className={className} title={title}>
      {formato(reduzido ? valor : exibido)}
    </span>
  );
}
