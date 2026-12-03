import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

/** Plano 36: a coluna do chat (margem lateral + largura máxima centralizada) é uma só: compositor e avisos acima dele usam estas classes. */
export const MARGEM_COLUNA = "px-5 md:px-5";
export const MARGEM_COLUNA_CELULAR = "px-3";
export const CLASSE_COLUNA = "mx-auto max-w-[800px]";

export function margemColuna(celular?: boolean): string {
  return celular ? MARGEM_COLUNA_CELULAR : MARGEM_COLUNA;
}

/** Avisos acima do compositor ficam dentro da mesma coluna dele, alinhados à borda esquerda da caixa. */
export function ColunaChat({ celular, children }: { celular?: boolean; children: ReactNode }) {
  return (
    <div data-testid="coluna-chat" className={cn("flex-none", margemColuna(celular))}>
      <div className={CLASSE_COLUNA}>{children}</div>
    </div>
  );
}
