// Primitivos no padrão shadcn (Button, Badge) sobre os tokens do DESIGN.md: pílulas e cartões arredondados.
import { cva, type VariantProps } from "class-variance-authority";
import type { ButtonHTMLAttributes, HTMLAttributes, ReactNode, Ref } from "react";
import { cn } from "@/lib/cn";

const button = cva(
  "inline-flex items-center justify-center gap-1.5 rounded-full font-medium transition-[color,background-color,transform,opacity] [transition-duration:var(--dur-rapida)] ease-[var(--ease-podium)] motion-reduce:transition-none active:scale-[.97] disabled:opacity-50 disabled:pointer-events-none",
  {
    variants: {
      variant: {
        primary: "bg-primary text-primary-foreground px-4 py-1.5 shadow-[0_2px_10px_-3px_hsl(var(--primary)/0.55)] hover:brightness-110",
        ghost: "px-3 py-1.5 text-muted-foreground hover:bg-muted hover:text-foreground",
        outline: "px-3 py-1 border border-controle text-foreground/90 hover:bg-muted hover:text-foreground",
        danger: "bg-err text-primary-foreground px-3.5 py-1.5 hover:opacity-90",
      },
    },
    defaultVariants: { variant: "outline" },
  },
);

export function Button({
  className,
  variant,
  carregando,
  disabled,
  children,
  ...p
}: ButtonHTMLAttributes<HTMLButtonElement> & VariantProps<typeof button> & { ref?: Ref<HTMLButtonElement>; carregando?: boolean }) {
  return (
    <button type="button" className={cn(button({ variant }), className)} disabled={disabled || carregando} aria-busy={carregando || undefined} {...p}>
      {carregando && <span aria-hidden="true" className="anim-spin inline-block h-3 w-3 flex-none rounded-full border-2 border-current border-t-transparent" />}
      {children}
    </button>
  );
}

export function Badge({ className, ...p }: HTMLAttributes<HTMLSpanElement>) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 whitespace-nowrap rounded-full bg-superficie-3 px-2 text-[11px] font-medium text-muted-foreground",
        className,
      )}
      {...p}
    />
  );
}

// Componentes base das telas fora do chat (plano 173). A hierarquia vem do tom (DESIGN.md: superficie-0..3), não da borda.

/** Cartão: um tom acima do fundo, sem borda. `destaque` (só na ação principal/atenção) usa contorno da cor de atenção. */
export function Cartao({ className, destaque, ...p }: HTMLAttributes<HTMLDivElement> & { destaque?: "atencao" | "primaria" }) {
  return (
    <div
      className={cn("rounded-2xl bg-superficie-2 p-4", destaque === "atencao" && "ring-1 ring-wait/60", destaque === "primaria" && "ring-1 ring-primary/60", className)}
      {...p}
    />
  );
}

/** Cabeçalho de seção: rótulo pequeno em caixa alta, com ação opcional à direita. */
export function CabecalhoSecao({ children, acao, className }: { children: ReactNode; acao?: ReactNode; className?: string }) {
  return (
    <div className={cn("mb-2 flex items-center justify-between gap-2", className)}>
      <h2 className="m-0 text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{children}</h2>
      {acao}
    </div>
  );
}

/** Estado vazio: uma frase curta e, no máximo, uma ação. */
export function EstadoVazio({ children, acao, className }: { children: ReactNode; acao?: ReactNode; className?: string }) {
  return (
    <div role="status" className={cn("flex flex-col items-center gap-2 rounded-2xl bg-superficie-2 p-6 text-center text-muted-foreground", className)}>
      <p className="m-0">{children}</p>
      {acao}
    </div>
  );
}

/** Linha de lista: hover e seleção por tom (superficie-3), sem borda. */
export function LinhaLista({ selecionada, className, ...p }: ButtonHTMLAttributes<HTMLButtonElement> & { selecionada?: boolean }) {
  return (
    <button
      type="button"
      aria-current={selecionada ? "true" : undefined}
      className={cn("flex min-h-[44px] w-full items-center gap-2 rounded-xl px-3 py-2 text-left transition-colors md:min-h-[36px]", selecionada ? "bg-superficie-3 text-foreground" : "text-muted-foreground hover:bg-superficie-3/60 hover:text-foreground", className)}
      {...p}
    />
  );
}

/** Barra de ações: só a principal em destaque (primary); as demais ficam em ghost. */
export function BarraAcoes({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn("flex flex-wrap items-center justify-end gap-2", className)}>{children}</div>;
}
