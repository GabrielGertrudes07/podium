// Estado de git/PR de uma sessão (plano 08): textos e tons dos selos. Puro, sem React. O estado nunca é só cor.
import type { GitPR, GitState, Session } from "@contrato/types";

export type Tom = "ok" | "atencao" | "erro" | "neutro";

export interface Selo {
  chave: string;
  texto: string;
  tom: Tom;
  /** Explicação completa (title/tooltip e leitor de tela). */
  dica: string;
}

export function seloDoPR(pr: GitPR): Selo {
  const base = `PR #${pr.number}`;
  if (pr.state === "mergeado") return { chave: "pr", texto: `${base} · mergeado`, tom: "ok", dica: `${base} já foi mergeado.` };
  if (pr.state === "fechado") return { chave: "pr", texto: `${base} · fechado`, tom: "neutro", dica: `${base} foi fechado sem merge.` };
  const c = pr.checks;
  switch (c.state) {
    case "falhando":
      return { chave: "pr", texto: `${base} · ${c.failing} check${c.failing === 1 ? "" : "s"} falhando`, tom: "erro", dica: `${base} aberto: ${c.failing} de ${c.total} checks falhando.` };
    case "pendente":
      return { chave: "pr", texto: `${base} · checks rodando`, tom: "atencao", dica: `${base} aberto: ${c.pending} de ${c.total} checks ainda rodando.` };
    case "ok":
      return { chave: "pr", texto: `${base} · checks ok`, tom: "ok", dica: `${base} aberto: ${c.total} checks passaram.` };
    default:
      return { chave: "pr", texto: `${base} · sem checks`, tom: "neutro", dica: `${base} aberto, sem checks configurados.` };
  }
}

/** Selos do git de uma sessão, na ordem em que aparecem. `compacto` (lista) mostra só o que importa de relance. */
export function selosDeGit(g: GitState | null | undefined, compacto = false, omitir: readonly string[] = []): Selo[] {
  if (!g) return [];
  const out: Selo[] = [];
  if (g.branch) out.push({ chave: "branch", texto: g.branch, tom: "neutro", dica: `Branch ${g.branch}` });
  if (g.dirty > 0)
    out.push({ chave: "sujo", texto: `${g.dirty} sem commit`, tom: "atencao", dica: `${g.dirty} arquivo(s) alterado(s) ou novo(s) ainda sem commit.` });
  if (!compacto && g.ahead > 0) out.push({ chave: "ahead", texto: `↑${g.ahead}`, tom: "neutro", dica: `${g.ahead} commit(s) à frente.` });
  if (!compacto && g.behind > 0) out.push({ chave: "behind", texto: `↓${g.behind}`, tom: "atencao", dica: `${g.behind} commit(s) atrás.` });
  if (g.pr) out.push(seloDoPR(g.pr));
  if (g.worktree) out.push({ chave: "wt", texto: "worktree", tom: "neutro", dica: `Worktree em ${g.worktree.path}` });
  if (g.degradado) out.push({ chave: "degradado", texto: "git parcial", tom: "atencao", dica: g.degradado });
  return out.filter((x) => !omitir.includes(x.chave));
}

/** Mescla a sessão do evento com o git já conhecido: `session.updated` por evento sai com git null (o daemon não lê git a cada evento). */
export function preservaGit(velho: Session | undefined, novo: Session): Session {
  if (novo.git != null || !velho?.git) return novo;
  return { ...novo, git: velho.git };
}

/** Worktrees que o dono pode precisar remover: sessão encerrada com worktree do Podium. */
export function comWorktree(items: Session[]): Session[] {
  return items.filter((s) => s.git?.worktree != null);
}
