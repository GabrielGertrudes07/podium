// Plano 18: ícones (SVG inline, traço de 24 px, estilo Lucide; sem dependência nova) e cores com significado dos menus do compositor.
// Cor = modo/risco/nível, nunca decoração; o rótulo em texto continua ao lado (estado nunca só por cor).
import type { Effort, PermissionModeRequest } from "@contrato/types";
import { cn } from "@/lib/cn";
import { ESFORCOS_ORDEM } from "@/lib/modelos";

const traco = { fill: "none", stroke: "currentColor", strokeWidth: 2, strokeLinecap: "round", strokeLinejoin: "round" } as const;

function Svg({ className = "h-4 w-4", children }: { className?: string; children: React.ReactNode }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false" className={cn("flex-none", className)} {...traco}>
      {children}
    </svg>
  );
}

type Modo = PermissionModeRequest["mode"];

/** Cor (classe de texto), fundo tingido e ícone de cada modo de permissão. Padrão = neutro; Bypass = vermelho (o perigoso). */
export const ESTILO_MODO: Record<Modo | "outro", { texto: string; fundo: string }> = {
  default: { texto: "text-muted-foreground", fundo: "bg-muted" },
  acceptEdits: { texto: "text-run", fundo: "bg-run/10" },
  plan: { texto: "text-done", fundo: "bg-done/10" },
  auto: { texto: "text-primary", fundo: "bg-primary/10" },
  bypassPermissions: { texto: "text-err", fundo: "bg-err/10" },
  outro: { texto: "text-muted-foreground", fundo: "bg-muted" },
};

export function estiloModo(modo?: string) {
  if (modo === "manual") return ESTILO_MODO.default;
  return ESTILO_MODO[(modo ?? "outro") as Modo] ?? ESTILO_MODO.outro;
}

export function IconeModo({ modo, className }: { modo?: string; className?: string }) {
  const m = modo === "manual" ? "default" : modo;
  return (
    <span data-testid="icone-modo" data-modo={m ?? "outro"} className="inline-flex">
      <Svg className={className}>
        {m === "acceptEdits" ? (
          <path d="M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z" />
        ) : m === "plan" ? (
          <>
            <rect x="8" y="2" width="8" height="4" rx="1" />
            <path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2M9 12h6M9 16h6" />
          </>
        ) : m === "auto" ? (
          <path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9ZM19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8Z" />
        ) : m === "bypassPermissions" ? (
          <path d="M13 2 4 14h7l-1 8 9-12h-7Z" />
        ) : (
          <path d="M12 2 4 5v6c0 5 3.4 9.4 8 11 4.6-1.6 8-6 8-11V5Z" />
        )}
      </Svg>
    </span>
  );
}

/** Cadeado: mandar senha ou chave pelo cartão seguro (segredos no Podium). */
export function IconeCadeado({ className }: { className?: string }) {
  return (
    <Svg className={className}>
      <rect x="5" y="11" width="14" height="10" rx="2" />
      <path d="M8 11V7a4 4 0 0 1 8 0v4" />
    </Svg>
  );
}

export function IconeAlerta({ className }: { className?: string }) {
  return (
    <Svg className={className}>
      <path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0ZM12 9v4M12 17h.01" />
    </Svg>
  );
}

export function IconeRelogio({ className }: { className?: string }) {
  return (
    <Svg className={className}>
      <circle cx="12" cy="12" r="10" />
      <path d="M12 6v6l4 2" />
    </Svg>
  );
}

export function IconeCheck({ className }: { className?: string }) {
  return (
    <Svg className={className}>
      <path d="m5 12 5 5L20 7" />
    </Svg>
  );
}

/** Cor do nível de esforço: frio → quente. */
const COR_ESFORCO: Record<Effort, string> = { low: "text-done", medium: "text-run", high: "text-wait-text", xhigh: "text-err", max: "text-err" };

/** Medidor de 5 barras: acende (nível) barras na cor do nível. `data-nivel` = posição 1..5 do esforço. */
export function MedidorEsforco({ nivel, className }: { nivel: Effort; className?: string }) {
  const n = ESFORCOS_ORDEM.indexOf(nivel) + 1;
  return (
    <span aria-hidden="true" data-testid="medidor-esforco" data-nivel={n} className={cn("inline-flex flex-none items-end gap-[2px]", COR_ESFORCO[nivel] ?? "text-muted-foreground", className)}>
      {ESFORCOS_ORDEM.map((_, i) => (
        <span key={i} aria-hidden="true" style={{ height: 4 + i * 2 }} className={cn("w-[3px] rounded-[1px] bg-current", i >= n && "opacity-20")} />
      ))}
    </span>
  );
}

export function SeloRecomendado() {
  return <span className="ml-1.5 rounded-full bg-run/15 px-1.5 py-px text-[10.5px] font-medium text-run">Recomendado</span>;
}
