import { cn } from "@/lib/cn";

const TAMANHOS = { sm: 14, md: 18 } as const;

/** Spinner pequeno: trilha em `muted`, arco em `primary`. Decorativo (aria-hidden): o texto de status é quem fala. Parado com movimento reduzido. */
export function Spinner({ tamanho = "sm", className }: { tamanho?: keyof typeof TAMANHOS; className?: string }) {
  const px = TAMANHOS[tamanho];
  return (
    <svg
      aria-hidden="true"
      data-testid="spinner"
      data-tamanho={tamanho}
      width={px}
      height={px}
      viewBox="0 0 24 24"
      fill="none"
      className={cn("shrink-0 animate-spin motion-reduce:animate-none", className)}
    >
      <circle cx="12" cy="12" r="9" strokeWidth="3" className="stroke-muted" />
      <path d="M21 12a9 9 0 0 0-9-9" strokeWidth="3" strokeLinecap="round" className="stroke-primary" />
    </svg>
  );
}
