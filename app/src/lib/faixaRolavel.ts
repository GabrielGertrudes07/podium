// Lógica pura da faixa horizontal rolável (plano 173): quem não tem touchpad precisa de setas,
// da roda vertical rolando a faixa e do foco por teclado trazendo o item para a vista.
export interface MaisEscondido {
  esquerda: boolean;
  direita: boolean;
}

/** Há conteúdo escondido de cada lado? `folga` absorve arredondamento de subpixel. */
export function temMais(scrollLeft: number, clientWidth: number, scrollWidth: number, folga = 1): MaisEscondido {
  if (scrollWidth - clientWidth <= folga) return { esquerda: false, direita: false };
  return { esquerda: scrollLeft > folga, direita: scrollLeft + clientWidth < scrollWidth - folga };
}

/** Roda vertical (sem deltaX) vira rolagem horizontal; devolve o novo scrollLeft ou null para deixar o evento passar. */
export function rolagemDaRoda(deltaX: number, deltaY: number, scrollLeft: number, clientWidth: number, scrollWidth: number): number | null {
  if (deltaX !== 0 || deltaY === 0) return null;
  const max = scrollWidth - clientWidth;
  if (max <= 1) return null;
  const novo = Math.min(max, Math.max(0, scrollLeft + deltaY));
  return novo === scrollLeft ? null : novo;
}
