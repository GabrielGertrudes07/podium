import type { GitState } from "@contrato/types";
import { cn } from "@/lib/cn";
import { selosDeGit, type Tom } from "@/lib/git";
import { Badge } from "./ui";

const TOM: Record<Tom, string> = {
  ok: "!border-run/50 !text-run",
  atencao: "!border-wait/60 !text-wait-text",
  erro: "!border-err/60 !text-err",
  neutro: "",
};

/** Selos de git/PR de uma sessão (branch, alterações, PR, worktree). Sem git (null): não renderiza nada. */
export function GitBadges({
  git,
  compacto = false,
  className,
  onAbrirPR,
  omitir,
}: {
  git: GitState | null | undefined;
  compacto?: boolean;
  className?: string;
  /** Plano 38: com a prop, o selo do PR vira botão que abre o PR no navegador. */
  onAbrirPR?: () => void;
  /** Plano 65: selos que o chamador tira da vista (ex.: branch e "sem commit" ficam nos Detalhes). */
  omitir?: readonly string[];
}) {
  const selos = selosDeGit(git, compacto, omitir);
  if (selos.length === 0) return null;
  return (
    <span data-testid="git-selos" className={cn("flex min-w-0 flex-wrap items-center gap-1", className)}>
      {selos.map((s) =>
        s.chave === "pr" && onAbrirPR ? (
          <button
            key={s.chave}
            type="button"
            onClick={onAbrirPR}
            title={`${s.dica} Abre no navegador (atalho P).`}
            aria-label={`${s.texto}. Abrir no navegador`}
            className="max-w-full rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
          >
            <Badge data-selo={s.chave} className={cn("inline-block max-w-full cursor-pointer truncate align-bottom underline decoration-dotted underline-offset-2 hover:bg-muted", TOM[s.tom])}>
              {s.texto}
            </Badge>
          </button>
        ) : (
        <Badge key={s.chave} title={s.dica} data-selo={s.chave} className={cn("inline-block max-w-full truncate align-bottom", TOM[s.tom])}>
          {s.texto}
        </Badge>
        ),
      )}
    </span>
  );
}
