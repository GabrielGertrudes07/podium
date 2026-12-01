import type { ButtonHTMLAttributes, ReactNode } from "react";
import { cn } from "@/lib/cn";

/**
 * Botão de ícone do cabeçalho (plano 46): 36 px visuais, alvo de toque de 44 px (área invisível extra).
 * Estado sem texto: `ativo` = preenchido com a cor de destaque; desligado = contorno apagado;
 * `erro` = ponto vermelho no canto. O nome acessível (aria-label) e a dica (title) levam o estado por extenso.
 */
export function IconeChave({
  ativo,
  erro,
  className,
  children,
  ...rest
}: { ativo?: boolean; erro?: boolean; children: ReactNode } & ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button
      type="button"
      {...rest}
      className={cn(
        "relative grid h-9 w-9 flex-none place-items-center rounded-full border transition-[color,background-color,border-color] [transition-duration:var(--dur-rapida)] before:absolute before:-inset-1 before:content-[''] motion-reduce:transition-none disabled:opacity-60",
        ativo ? "border-primary bg-primary text-primary-foreground" : "border-border text-muted-foreground hover:bg-muted hover:text-foreground",
        className,
      )}
    >
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        {children}
      </svg>
      {erro && <span data-testid="ponto-erro" aria-hidden="true" className="absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full border border-card bg-err" />}
    </button>
  );
}

/** Caminhos SVG (estilo Lucide, traço 2) usados pelas chaves do cabeçalho. */
export const ICONES = {
  tema: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 3a9 9 0 0 1 0 18z" fill="currentColor" />
    </>
  ),
  somLigado: (
    <>
      <path d="M11 5 6 9H2v6h4l5 4z" />
      <path d="M15.5 8.5a5 5 0 0 1 0 7" />
      <path d="M19 5a10 10 0 0 1 0 14" />
    </>
  ),
  somDesligado: (
    <>
      <path d="M11 5 6 9H2v6h4l5 4z" />
      <path d="m22 9-6 6" />
      <path d="m16 9 6 6" />
    </>
  ),
  semAviso: (
    <>
      <path d="M11 5 6 9H2v6h4l5 4z" />
      <path d="M15.5 8.5a5 5 0 0 1 0 7" />
      <path d="m3 3 18 18" />
    </>
  ),
  telaAcesa: (
    <>
      <path d="M10 2v2" />
      <path d="M14 2v2" />
      <path d="M6 8h11v7a4 4 0 0 1-4 4H10a4 4 0 0 1-4-4z" />
      <path d="M17 10h1.5a2.5 2.5 0 0 1 0 5H17" />
    </>
  ),
  retomada: (
    <>
      <path d="M21 12a9 9 0 1 1-3-6.7" />
      <path d="M21 3v6h-6" />
    </>
  ),
  ajuda: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M9.1 9a3 3 0 0 1 5.8 1c0 2-3 2.5-3 4.5" />
      <path d="M12 17.5v.01" />
    </>
  ),
  orquestracao: (
    <>
      <circle cx="12" cy="5" r="2.5" />
      <circle cx="5" cy="19" r="2.5" />
      <circle cx="19" cy="19" r="2.5" />
      <path d="M12 7.5V12M12 12 6 16.8M12 12l6 4.8" />
    </>
  ),
} as const;
