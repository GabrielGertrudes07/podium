import type { ChatTurnEndEvent } from "@contrato/types";
import { formatTokens, formatUsd } from "@/lib/format";

/** Custo de UM turno: abaixo de 1 centavo o arredondamento de formatUsd mostraria "US$ 0,00", que parece erro. */
export function rotuloCustoDoTurno(usd: number): string {
  if (!(usd > 0)) return "";
  return usd < 0.005 ? "< US$ 0,01" : formatUsd(usd);
}

/** Rodapé de uma resposta (plano 87): SÓ daquele turno, em três números separados + o custo. Um turno com ferramentas faz várias
 *  chamadas à API e cada uma relê o prefixo fixo (~40 mil) do cache: somar tudo como "entrada" dava "135 mil tokens" para 5 chamadas.
 *  novo = entrada + cache criado; cache = cache lido (barato, ~10% do preço); saída = o que o modelo escreveu.
 *  Ex.: ["novo 2,3 mil", "cache 40,7 mil", "saída 41", "US$ 0,01"]. O total da sessão fica na aba Custo, nunca aqui. */
export function rotuloUsoDoTurno(f: Pick<ChatTurnEndEvent, "input_tokens" | "output_tokens" | "cache_read_tokens" | "cost_usd">): string[] {
  const out: string[] = [];
  if (f.output_tokens || f.input_tokens) {
    const cache = Math.min(f.cache_read_tokens ?? 0, f.input_tokens);
    out.push(`novo ${formatTokens(f.input_tokens - cache)}`);
    if (cache > 0) out.push(`cache ${formatTokens(cache)}`);
    out.push(`saída ${formatTokens(f.output_tokens)}`);
  }
  const custo = rotuloCustoDoTurno(f.cost_usd);
  if (custo) out.push(custo);
  return out;
}
