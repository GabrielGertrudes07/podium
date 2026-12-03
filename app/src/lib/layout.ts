// Largura das colunas laterais da tela Sessões (plano 14, item A). Funções puras: sem React, testáveis.
// Só as laterais são guardadas; o centro ocupa o que sobra (flex-1) e nunca fica abaixo de MIN_CENTRO.

export interface Layout {
  esq: number;
  dir: number;
}

export const CHAVE_LAYOUT = "podium.layout.v1";
/** Plano 267: 320/300 (era 280/280) para caber a fonte maior; o clamp abaixo continua limitando em janela pequena. */
export const PADRAO: Layout = { esq: 320, dir: 300 };
/** Padrão antigo (plano 86): se foi ele que ficou salvo, ninguém escolheu aquela largura, então vale o novo padrão. */
const PADRAO_ANTIGO: Layout = { esq: 280, dir: 280 };
export const MIN_LATERAL = 220;
export const MAX_FRACAO = 0.5;
export const MIN_CENTRO = 360;
export const PASSO = 16;
/** Largura da alça de arrastar (alvo de pegada ≥ 8 px). */
export const ALCA = 12;

/**
 * Limita a largura de uma lateral. `total` é a largura da área das 3 colunas (0 = ainda desconhecida:
 * só vale o mínimo) e `outros` o que as outras colunas fixas e as alças ocupam.
 * Em janela pequena demais o mínimo da lateral vence (o centro encolhe, sem rolagem horizontal).
 */
export function clampLateral(valor: number, total: number, outros: number): number {
  const v = Number.isNaN(valor) ? MIN_LATERAL : valor;
  const max = total > 0 ? Math.max(MIN_LATERAL, Math.min(total * MAX_FRACAO, total - outros - MIN_CENTRO)) : Infinity;
  return Math.round(Math.min(max, Math.max(MIN_LATERAL, v)));
}

/**
 * Larguras efetivas das duas laterais para a janela atual. Com a orquestradora recolhida em tira
 * (`trilho` = largura dela em px), só há uma alça e a esquerda não conta.
 */
export function efetivo(l: Layout, total: number, trilho = 0): Layout {
  if (trilho > 0) return { esq: l.esq, dir: clampLateral(l.dir, total, trilho + ALCA) };
  const esq = clampLateral(l.esq, total, l.dir + 2 * ALCA);
  const dir = clampLateral(l.dir, total, esq + 2 * ALCA);
  return { esq, dir };
}

function valido(v: unknown): v is number {
  return typeof v === "number" && Number.isFinite(v) && v >= MIN_LATERAL && v <= 4000;
}

/** Lê o layout salvo; ausente, inválido ou storage quebrado = padrão (campo a campo). */
export function lerLayout(storage?: Pick<Storage, "getItem">): Layout {
  try {
    const s = storage ?? localStorage;
    const bruto = s.getItem(CHAVE_LAYOUT);
    if (!bruto) return { ...PADRAO };
    const o = JSON.parse(bruto) as Partial<Layout> | null;
    if (o?.esq === PADRAO_ANTIGO.esq && o?.dir === PADRAO_ANTIGO.dir) return { ...PADRAO };
    return { esq: valido(o?.esq) ? o.esq : PADRAO.esq, dir: valido(o?.dir) ? o.dir : PADRAO.dir };
  } catch {
    return { ...PADRAO };
  }
}

export function salvarLayout(l: Layout, storage?: Pick<Storage, "setItem">): void {
  try {
    (storage ?? localStorage).setItem(CHAVE_LAYOUT, JSON.stringify({ esq: Math.round(l.esq), dir: Math.round(l.dir) }));
  } catch {
    /* sem storage (ou cheio): a largura vale só nesta sessão */
  }
}
