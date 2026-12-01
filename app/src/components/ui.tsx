// Primitivos no padrão shadcn (Button, Badge) sobre os tokens do DESIGN.md: pílulas e cartões arredondados.
import { cva, type VariantProps } from "class-variance-authority";
import type { ButtonHTMLAttributes, HTMLAttributes, Ref } from "react";
import { cn } from "@/lib/cn";

const button = cva(
  "inline-flex items-center justify-center gap-1.5 rounded-full font-medium transition-[color,background-color,transform,opacity] [transition-duration:var(--dur-rapida)] ease-[var(--ease-podium)] motion-reduce:transition-none active:scale-[.97] disabled:opacity-50 disabled:pointer-events-none",
  {
    variants: {
      variant: {
        primary: "bg-primary text-primary-foreground px-4 py-1.5 shadow-[0_2px_10px_-3px_hsl(var(--primary)/0.55)] hover:brightness-110",
        ghost: "px-3 py-1.5 text-muted-foreground hover:bg-muted hover:text-foreground",
        outline: "px-3 py-1 border border-border text-foreground/90 hover:bg-muted hover:text-foreground",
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
        "inline-flex items-center gap-1 whitespace-nowrap rounded-full border border-border px-2 text-[11px] font-medium text-muted-foreground",
        className,
      )}
      {...p}
    />
  );
}
