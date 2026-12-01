// Plano 65/79: o que saiu do cabeçalho (modelo, conta, pasta, branch e, desde o plano 79, o gasto) mora aqui: tooltip do título e "Detalhes" do menu de ações.
import type { Session } from "@contrato/types";
import { formatUsd } from "@/lib/format";
import { custoTotal } from "@/lib/sessions";

export interface Detalhe {
  chave: "modelo" | "conta" | "pasta" | "branch" | "custo";
  rotulo: string;
  valor: string;
}

/** Linhas de detalhe da sessão, só as que têm valor. "sem commit" entra no texto da branch, discreto, não como selo. */
export function detalhesDaSessao(s: Session): Detalhe[] {
  const out: Detalhe[] = [];
  if (s.model) out.push({ chave: "modelo", rotulo: "Modelo", valor: s.model });
  if (s.account) out.push({ chave: "conta", rotulo: "Conta", valor: s.account });
  if (s.folder) out.push({ chave: "pasta", rotulo: "Pasta", valor: s.folder });
  const g = s.git;
  if (g?.branch) out.push({ chave: "branch", rotulo: "Branch", valor: g.dirty > 0 ? `${g.branch} · ${g.dirty} sem commit` : g.branch });
  const custo = custoTotal(s);
  if (custo > 0) out.push({ chave: "custo", rotulo: "Gasto", valor: formatUsd(custo) });
  return out;
}
