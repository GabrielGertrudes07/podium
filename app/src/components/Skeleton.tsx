import { useEffect, useState, type ReactNode } from "react";
import { cn } from "@/lib/cn";
import { Spinner } from "./Spinner";

/** Só mostra o esqueleto se o carregamento passar disso: resposta rápida não pisca (plano 63). */
export const ATRASO_ESQUELETO_MS = 150;

/** `true` só depois de `ms` seguidos com `ativo`; volta a `false` na hora em que `ativo` cai. */
export function useAtraso(ativo: boolean, ms = ATRASO_ESQUELETO_MS): boolean {
  const [passou, setPassou] = useState(false);
  useEffect(() => {
    if (!ativo) {
      setPassou(false);
      return;
    }
    const t = setTimeout(() => setPassou(true), ms);
    return () => clearTimeout(t);
  }, [ativo, ms]);
  return ativo && passou;
}

/** Bloco do esqueleto: cor do token `muted`, pulso suave (parado com movimento reduzido). */
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden="true" data-testid="skeleton" className={cn("anim-skeleton rounded-xl bg-muted", className)} />;
}

/**
 * Região "carregando": o aviso para leitor de tela existe desde o primeiro instante; o esqueleto (com o formato final do
 * painel) entra só se demorar mais que ~150 ms. Fora de `ativo` não renderiza nada.
 */
export function Carregando({ ativo, rotulo, className, spinner = false, children }: { ativo: boolean; rotulo: string; className?: string; spinner?: boolean; children: ReactNode }) {
  const mostrar = useAtraso(ativo);
  if (!ativo) return null;
  return (
    <div role="status" aria-busy="true" aria-label={rotulo} data-testid="carregando" className={className}>
      <span className="sr-only">{rotulo}</span>
      {mostrar && spinner && (
        <div aria-hidden="true" className="flex items-center gap-2 text-[12px] text-muted-foreground">
          <Spinner />
          <span>{rotulo}</span>
        </div>
      )}
      {mostrar && children}
    </div>
  );
}
