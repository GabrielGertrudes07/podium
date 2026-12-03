import type { ReactNode } from "react";
import { cn } from "@/lib/cn";

/**
 * Peças de Configurações (plano 287). Uma hierarquia só, em todas as abas:
 * título da seção (17 px) › grupo (rótulo em caixa alta com fio) › cartão do ajuste (13 px semibold) › explicação (muted) › detalhes (12 px).
 * Tudo em cinza dos tokens; roxo só no controle ligado e no botão primário.
 */

/** Cabeçalho da seção aberta: título e uma linha de explicação. */
export function TituloSecao({ titulo, explicacao }: { titulo: string; explicacao?: string }) {
  return (
    <header className="mb-6 border-b border-border pb-4">
      <h2 className="text-[18px] font-semibold leading-tight">{titulo}</h2>
      {explicacao && <p className="mt-1 text-[13px] leading-snug text-muted-foreground">{explicacao}</p>}
    </header>
  );
}

/** Grupo de ajustes dentro de uma seção (ou resultados da busca por seção). */
export function GrupoAjustes({ titulo, children }: { titulo?: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={titulo} className="mb-7 last:mb-0">
      {titulo && <h3 className="mb-2 px-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{titulo}</h3>}
      <div className="space-y-3">{children}</div>
    </div>
  );
}

/** Cartão de um ajuste (ou de um bloco da aba Dados): moldura, título e explicação; o resto entra como filho. */
export function CartaoAjuste({ id, dataAjuste, titulo, explicacao, children, className }: { id: string; dataAjuste: string; titulo: string; explicacao?: string; children?: ReactNode; className?: string }) {
  return (
    <section aria-labelledby={id} data-ajuste={dataAjuste} className={cn("rounded-2xl border border-border bg-superficie-2 p-4", className)}>
      <h3 id={id} className="text-[13px] font-semibold">
        {titulo}
      </h3>
      {explicacao && <p className="mt-1 text-[13px] leading-snug text-muted-foreground">{explicacao}</p>}
      {children}
    </section>
  );
}

/** Pares "Efeito" / "Custo ou risco" de um ajuste, num bloco discreto separado por fio. */
export function DetalhesAjuste({ itens }: { itens: { rotulo: string; texto: string }[] }) {
  return (
    <dl className="mt-3 space-y-1 border-t border-border pt-3 text-[12px] leading-snug">
      {itens.map((i) => (
        <div key={i.rotulo} className="flex gap-1.5">
          <dt className="flex-none font-medium text-foreground">{i.rotulo}:</dt>
          <dd className="text-muted-foreground">{i.texto}</dd>
        </div>
      ))}
    </dl>
  );
}

/** Etiqueta pequena ao lado do título ("Só neste dispositivo", "Avançado", "Alterado"). */
export function Etiqueta({ children, tom = "neutro", testid }: { children: ReactNode; tom?: "neutro" | "contorno" | "forte"; testid?: string }) {
  const cls = { neutro: "bg-muted text-muted-foreground", contorno: "border border-border text-muted-foreground", forte: "bg-superficie-3 text-foreground" }[tom];
  return (
    <span data-testid={testid} className={cn("inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-normal", cls)}>
      {children}
    </span>
  );
}

/** Faixa informativa da tela (fora do ar, conflito, impacto): cinza neutro, sem laranja; erro de verdade usa `err` no texto. */
export function FaixaConfig({ children, role, testid, className }: { children: ReactNode; role?: "alert" | "status"; testid?: string; className?: string }) {
  return (
    <div role={role} data-testid={testid} className={cn("mb-4 flex flex-wrap items-center gap-3 rounded-xl border border-aviso-borda bg-aviso px-4 py-2.5 text-[13px] text-aviso-texto", className)}>
      {children}
    </div>
  );
}
