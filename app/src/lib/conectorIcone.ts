// Plano 43: ícone dos conectores no menu "+". O daemon baixa e valida o ícone; aqui ficam a inicial e a cor de quando não há ícone
// (ou enquanto ele carrega) e o cache em memória das imagens já recebidas.

/** Nome do serviço sem o prefixo da origem: "claude.ai HubSpot" → "HubSpot"; "plugin:docs:context7" → "context7". */
export function nomeDoServico(nome: string): string {
  let n = nome.trim();
  if (/^claude\.ai\s+/i.test(n)) n = n.replace(/^claude\.ai\s+/i, "");
  else if (n.toLowerCase().startsWith("plugin:")) n = n.slice(n.lastIndexOf(":") + 1);
  return n.trim() || nome.trim();
}

/** Inicial do NOME do serviço ("H" de "claude.ai HubSpot", nunca "C" de claude.ai); "?" quando não há letra nem número. */
export function inicialDoConector(nome: string): string {
  const m = nomeDoServico(nome).match(/[\p{L}\p{N}]/u);
  return m ? m[0].toLocaleUpperCase("pt-BR") : "?";
}

// Matizes bem separados; saturação e luz fixas dão contraste com o texto branco nos dois temas.
const MATIZES = [8, 32, 140, 170, 200, 225, 262, 300, 335];

/** Cor estável por nome do serviço (o mesmo conector tem sempre a mesma cor, em qualquer sessão). */
export function corDoConector(nome: string): string {
  const s = nomeDoServico(nome).toLowerCase();
  let h = 0;
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
  return `hsl(${MATIZES[h % MATIZES.length]} 48% 42%)`;
}

/**
 * Cache dos ícones já recebidos (data URL, ou null = o daemon disse que não há ícone). Erro (daemon fora, timeout) não fica em cache:
 * a próxima abertura do menu tenta de novo. Pedidos simultâneos do mesmo conector compartilham a mesma promessa.
 */
const cache = new Map<string, Promise<string | null>>();

export function iconeEmCache(chave: string, buscar: () => Promise<string | null>): Promise<string | null> {
  const atual = cache.get(chave);
  if (atual) return atual;
  const p = buscar();
  cache.set(chave, p);
  p.catch(() => cache.delete(chave));
  return p;
}

/** Só testes. */
export function limparCacheDeIcones(): void {
  cache.clear();
}
