import { cn } from "@/lib/cn";

/**
 * Ícone de orquestradora: o glifo `workflow` da biblioteca Lucide (ISC), copiado como está — nunca desenhado à mão
 * (DESIGN.md). O app não tem biblioteca de ícones e o plano 16 não autoriza dependência nova, então só este glifo
 * vem de lá. Cor primary, 16 px; o nome acessível é "Orquestradora" (sem número: a contagem fica no estado).
 */
export function OrquestradoraIcon({ className, decorativo = false }: { className?: string; /** Plano 79: ao lado do texto "Orquestradora" o ícone é enfeite (sem nome próprio, para não ler duas vezes). */ decorativo?: boolean }) {
  return (
    <svg
      className={cn("h-4 w-4 flex-none text-foreground", className)}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      {...(decorativo ? { "aria-hidden": true } : { role: "img", "aria-label": "Orquestradora" })}
    >
      {!decorativo && <title>Orquestradora</title>}
      <rect width="8" height="8" x="3" y="3" rx="2" />
      <path d="M7 11v4a2 2 0 0 0 2 2h4" />
      <rect width="8" height="8" x="13" y="13" rx="2" />
    </svg>
  );
}
