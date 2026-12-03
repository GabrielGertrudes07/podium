import { aparencia, type AvatarDef, type CorId, CORES } from "@/lib/avatares";
import { cn } from "@/lib/cn";

/** Desenho de uma figura da galeria, sem fundo (usado também nos botões da galeria). */
export function Figura({ def, tamanho }: { def: AvatarDef; tamanho: number }) {
  return (
    <svg viewBox="0 0 32 32" width={tamanho} height={tamanho} fill="none" stroke="currentColor" strokeWidth={1.6} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      {def.tracos.map((t, i) => (
        <path key={i} d={t.d} fill={t.cheio ? "currentColor" : "none"} strokeWidth={t.cheio ? 2.4 : 1.6} />
      ))}
    </svg>
  );
}

export function estiloCor(cor: CorId): { color: string; background: string; borderColor: string } {
  const token = CORES.find((c) => c.id === cor)!.token;
  return { color: `hsl(var(${token}))`, background: `hsl(var(${token}) / 0.16)`, borderColor: `hsl(var(${token}) / 0.5)` };
}

/**
 * O "bonequinho" do agente: figura da galeria sobre a cor da paleta. Decorativo (o nome vem em texto ao lado), por isso aria-hidden.
 * Sem `avatar`/`cor` escolhidos, sai o determinístico pelo id.
 */
export function AvatarFuncionario({ f, tamanho = 32, className }: { f: { id: string; avatar?: string; cor?: string }; tamanho?: number; className?: string }) {
  const a = aparencia(f);
  return (
    <span
      aria-hidden="true"
      data-testid="avatar-funcionario"
      data-avatar={a.avatar.id}
      data-cor={a.cor.id}
      style={{ width: tamanho, height: tamanho, ...estiloCor(a.cor.id) }}
      className={cn("grid flex-none place-items-center rounded-full border", className)}
    >
      <Figura def={a.avatar} tamanho={Math.round(tamanho * 0.7)} />
    </span>
  );
}
