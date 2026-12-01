// Uso por conta no Dashboard (plano 66): nomes, cores das séries e a conta escolhida, sem React (testável).
import type { Account, CostRow, CostSummary } from "@contrato/types";
import { COST_NO_ACCOUNT } from "@contrato/types";

export const SEM_CONTA = COST_NO_ACCOUNT;
const KEY = "podium.cost_conta";

/** Nome mostrado de uma conta pelo id: o nome cadastrado; "Sem conta"; ou o próprio id (conta já removida). */
export function nomeDaConta(id: string | undefined | null, contas: Pick<Account, "id" | "name">[]): string {
  if (!id || id === SEM_CONTA) return "Sem conta";
  return contas.find((c) => c.id === id)?.name || id;
}

/**
 * Cor da série da conta (tokens do tema, boas nos dois temas). A cor nunca é a única pista: a legenda, o cartão
 * "Por conta" e a tabela para leitor de tela trazem o nome. Sem conta é sempre o cinza `idle`; passando de 5
 * contas as cores repetem mais suaves.
 */
const SERIE = ["--primary", "--run", "--wait", "--done", "--err"] as const;
export function corDaConta(id: string, ordem: string[]): string {
  if (id === SEM_CONTA) return "hsl(var(--idle))";
  const i = Math.max(0, ordem.filter((k) => k !== SEM_CONTA).indexOf(id));
  const alfa = i < SERIE.length ? 1 : 0.55;
  return `hsl(var(${SERIE[i % SERIE.length]}) / ${alfa})`;
}

export interface OpcaoConta {
  id: string; // "" = todas
  nome: string;
}

/** "Todas", cada conta cadastrada, e o que aparece no uso mas não está cadastrado (sem conta, conta removida). */
export function opcoesDeConta(contas: Pick<Account, "id" | "name">[], porConta: CostRow[] | undefined): OpcaoConta[] {
  const out: OpcaoConta[] = [{ id: "", nome: "Todas" }];
  const vistos = new Set<string>();
  for (const c of contas) {
    out.push({ id: c.id, nome: c.name || c.id });
    vistos.add(c.id);
  }
  for (const r of porConta ?? []) {
    if (!vistos.has(r.key)) {
      out.push({ id: r.key, nome: nomeDaConta(r.key, contas) });
      vistos.add(r.key);
    }
  }
  return out;
}

/** Ids das contas com uso no período, na ordem da API (do mais caro ao mais barato): é a ordem das cores. */
export function ordemDeContas(s: Pick<CostSummary, "by_account"> | undefined): string[] {
  return (s?.by_account ?? []).map((r) => r.key);
}

export function readConta(storage: Pick<Storage, "getItem"> = localStorage): string {
  try {
    return storage.getItem(KEY) ?? "";
  } catch {
    return "";
  }
}
export function saveConta(id: string, storage: Pick<Storage, "setItem"> = localStorage) {
  try {
    storage.setItem(KEY, id);
  } catch {
    /* sem armazenamento: a escolha vale só nesta abertura */
  }
}
