import type { Account, Session } from "@contrato/types";
import { clampPct, semLeituraDeCota } from "@/lib/accounts";

/** Plano 238: pastas das sessões já conhecidas, da atividade mais recente para a mais antiga, sem repetir (até `max`). Ignora pasta vazia e "~". */
export function pastasRecentes(sessoes: Session[], max = 5): string[] {
  const ordenadas = [...sessoes].sort((a, b) => (a.updated_at < b.updated_at ? 1 : a.updated_at > b.updated_at ? -1 : 0));
  const out: string[] = [];
  for (const s of ordenadas) {
    const f = s.folder?.trim().replace(/\/+$/, "") ?? "";
    if (f === "" || ehPastaPessoal(f) || out.includes(f)) continue;
    out.push(f);
    if (out.length >= max) break;
  }
  return out;
}

/** "~" ou "~/" (a pasta pessoal inteira): o agente veria todos os arquivos do dono. */
export function ehPastaPessoal(p: string): boolean {
  return p.trim().replace(/\/+$/, "") === "~";
}

function uso(a: Account): number {
  return Math.max(clampPct(a.window_5h.used_pct), clampPct(a.window_7d.used_pct));
}

/** Esgotada: com leitura de cota e uma das janelas em 100%. */
export function contaEsgotada(a: Account): boolean {
  return !semLeituraDeCota(a) && uso(a) >= 100;
}

/**
 * Plano 238: conta pré-escolhida = a da sessão mais recente (se ainda existe e não está esgotada);
 * senão a de menor uso (mais cota sobrando). Sem contas: "".
 */
export function contaPreEscolhida(contas: Account[], sessoes: Session[]): string {
  if (contas.length === 0) return "";
  const ordenadas = [...sessoes].sort((a, b) => (a.updated_at < b.updated_at ? 1 : -1));
  for (const s of ordenadas) {
    const c = contas.find((x) => x.id === s.account);
    if (c) {
      if (!contaEsgotada(c)) return c.id;
      break; // a última usada está esgotada: cai para a com mais cota
    }
  }
  const livres = contas.filter((c) => !contaEsgotada(c));
  const base = livres.length > 0 ? livres : contas;
  return [...base].sort((a, b) => uso(a) - uso(b))[0].id;
}
