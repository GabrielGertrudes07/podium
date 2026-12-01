import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/cn";
import { duracaoSaida, reduceMotion } from "@/lib/motion";
import { Button } from "./ui";

/** Quanto tempo o aviso "Encerrada. Desfazer" fica na tela (plano 19, item E). */
export const TEMPO_DESFAZER_MS = 8000;

interface Props {
  texto: string;
  onDesfazer: () => void;
  onExpirar: () => void;
}

/** Aviso flutuante com a ação de desfazer; some sozinho em 8 s (entra e sai deslizando; a barra mostra o tempo que falta). */
export function DesfazerAviso({ texto, onDesfazer, onExpirar }: Props) {
  const expirar = useRef(onExpirar);
  expirar.current = onExpirar;
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const timerSaida = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const [saindo, setSaindo] = useState(false);

  useEffect(() => {
    timer.current = setTimeout(() => {
      if (reduceMotion()) return expirar.current();
      setSaindo(true);
      timerSaida.current = setTimeout(() => expirar.current(), duracaoSaida());
    }, TEMPO_DESFAZER_MS);
    return () => {
      clearTimeout(timer.current);
      clearTimeout(timerSaida.current);
    };
  }, []);

  return (
    <div
      role="status"
      data-testid="aviso-desfazer"
      className={cn(
        "fixed bottom-4 left-1/2 z-50 flex max-w-[calc(100vw-32px)] -translate-x-1/2 items-center gap-2 overflow-hidden rounded-full border border-border bg-card py-1.5 pl-5 pr-2 shadow-lg",
        saindo ? "anim-aviso-sai" : "anim-aviso",
      )}
    >
      <span>{texto}</span>
      <Button
        variant="primary"
        className="min-h-[44px]"
        onClick={() => {
          clearTimeout(timer.current); // desfazer decidido: o aviso não expira por baixo da ação
          clearTimeout(timerSaida.current);
          onDesfazer();
        }}
      >
        Desfazer
      </Button>
      <span aria-hidden="true" data-testid="aviso-barra" className="anim-barra absolute inset-x-0 bottom-0 h-0.5 bg-primary/70" style={{ animationDuration: `${TEMPO_DESFAZER_MS}ms` }} />
    </div>
  );
}
