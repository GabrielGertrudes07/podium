// Ordem manual dos cartões da lista de Sessões (plano 17). Funções puras + persistência só neste cliente
// (localStorage): o daemon não guarda preferência de tela e o celular (PWA) mantém a ordem própria.

export const CHAVE_ORDEM = "podium.ordem.sessoes.v1";

/** Lê a lista de ids salva; qualquer coisa fora do formato (ou sem armazenamento) vira "nunca arrastou". */
export function lerOrdem(): string[] {
  try {
    const bruto = localStorage.getItem(CHAVE_ORDEM);
    if (bruto === null) return [];
    const v: unknown = JSON.parse(bruto);
    if (!Array.isArray(v)) return [];
    return [...new Set(v.filter((x): x is string => typeof x === "string"))];
  } catch {
    return [];
  }
}

/** Grava a ordem; lista vazia apaga a chave (volta ao padrão). */
export function gravarOrdem(ids: string[]): void {
  try {
    if (ids.length === 0) localStorage.removeItem(CHAVE_ORDEM);
    else localStorage.setItem(CHAVE_ORDEM, JSON.stringify(ids));
  } catch {
    /* sem armazenamento: a ordem só vale até fechar o app */
  }
}

/**
 * Aplica a ordem salva a `itens` (já na ordem padrão). Quem não está na lista (sessão nova) fica no topo,
 * mantendo a ordem padrão entre si; quem está segue a posição salva. Ids salvos que não existem mais são ignorados.
 */
export function ordenar<T extends { id: string }>(itens: T[], ordem: string[]): T[] {
  if (ordem.length === 0) return itens;
  const pos = new Map(ordem.map((id, i) => [id, i]));
  const novos = itens.filter((s) => !pos.has(s.id));
  const salvos = itens.filter((s) => pos.has(s.id)).sort((a, b) => pos.get(a.id)! - pos.get(b.id)!);
  return [...novos, ...salvos];
}

/**
 * Move `id` para antes/depois de `alvo`. `completa` é a ordem inteira do grupo (visíveis e ocultos pelo filtro);
 * `visiveis` é a subsequência que aparece na tela. Só os lugares dos visíveis são reatribuídos, então a posição
 * relativa dos ocultos não se perde. Devolve `completa` (mesma referência) quando nada muda.
 */
export function mover(completa: string[], visiveis: string[], id: string, alvo: string, depois: boolean): string[] {
  if (id === alvo || !visiveis.includes(id) || !visiveis.includes(alvo)) return completa;
  const resto = visiveis.filter((x) => x !== id);
  resto.splice(resto.indexOf(alvo) + (depois ? 1 : 0), 0, id);
  if (resto.every((x, i) => x === visiveis[i])) return completa;
  const lugares = new Set(visiveis);
  let k = 0;
  return completa.map((x) => (lugares.has(x) ? resto[k++] : x));
}

/** Teclado: move `id` uma posição entre os visíveis (delta -1 sobe, +1 desce). Mesma referência se já está na ponta. */
export function moverPasso(completa: string[], visiveis: string[], id: string, delta: -1 | 1): string[] {
  const i = visiveis.indexOf(id);
  const vizinho = visiveis[i + delta];
  if (i < 0 || vizinho === undefined) return completa;
  return mover(completa, visiveis, id, vizinho, delta > 0);
}
