import { useId, type ReactNode } from "react";
import { cn } from "@/lib/cn";

export const CLASSE_CAMPO = "w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[13px] disabled:opacity-50 aria-[invalid=true]:border-err";

/** Rótulo + controle + dica + erro do campo. O controle recebe `id`, `aria-invalid` e `aria-describedby` prontos. */
export function Campo({ rotulo, dica, erro, className, children }: { rotulo: string; dica?: ReactNode; erro?: string; className?: string; children: (p: { id: string; "aria-invalid": boolean; "aria-describedby": string | undefined }) => ReactNode }) {
  const id = useId();
  const desc = [dica ? `${id}-d` : "", erro ? `${id}-e` : ""].filter(Boolean).join(" ") || undefined;
  return (
    <div className={cn("flex flex-col gap-1", className)}>
      <label htmlFor={id} className="text-[12px] font-medium text-muted-foreground">
        {rotulo}
      </label>
      {children({ id, "aria-invalid": !!erro, "aria-describedby": desc })}
      {dica && (
        <p id={`${id}-d`} className="text-[11px] text-muted-foreground/80">
          {dica}
        </p>
      )}
      {erro && (
        <p id={`${id}-e`} role="alert" className="text-[12px] text-err">
          {erro}
        </p>
      )}
    </div>
  );
}
