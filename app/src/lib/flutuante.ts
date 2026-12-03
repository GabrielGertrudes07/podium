// Plano 274: posicionamento de menus flutuantes que sempre cabem na área visível (janela menos o que um contêiner com overflow recorta). Funções puras (a medição fica em hooks/useFlutuante.ts).
// Regras: clamp horizontal nas bordas, flip para o lado vertical com mais espaço, max-height com rolagem e, para submenus,
// lado com espaço (preferido primeiro) ou "empilhado" (o submenu toma o lugar do menu, com "Voltar") quando não cabe em nenhum.

export interface Caixa {
  left: number;
  top: number;
  right: number;
  bottom: number;
}
/** Área onde o flutuante pode aparecer: a janela, ou o que sobra dela depois dos contêineres que recortam (overflow). */
export type Area = Caixa;
export const areaDaJanela = (largura: number, altura: number): Area => ({ left: 0, top: 0, right: largura, bottom: altura });
export interface OpcoesFlutuante {
  /** Folga entre o flutuante e a borda da janela. */
  margem?: number;
  /** Distância entre o flutuante e o elemento que o abriu. */
  gap?: number;
}

export const MARGEM_JANELA = 8;
export const GAP_FLUTUANTE = 8;
/** Abaixo disso a rolagem do menu não serve para nada: melhor deixar vazar a altura. */
export const ALTURA_MINIMA = 120;

const entre = (v: number, min: number, max: number) => Math.max(min, Math.min(v, Math.max(min, max)));

export interface AjustePopover {
  /** Deslocamento horizontal (px) que traz o painel para dentro da janela. */
  dx: number;
  vertical: "acima" | "abaixo";
  /** Altura máxima (px) do painel no lado escolhido. */
  alturaMax: number;
  /** O conteúdo não cabe na altura: o painel rola (e submenus laterais viram empilhados). */
  rolagem: boolean;
}

/** Painel de `largura`×`altura` aberto a partir de `ancora`. `alinhar: "fim"` encosta a borda direita do painel na direita da âncora. */
export function ajustarPopover(
  ancora: Caixa,
  painel: { largura: number; altura: number },
  area: Area,
  o: OpcoesFlutuante & { alinhar: "inicio" | "fim"; preferir: "acima" | "abaixo" },
): AjustePopover {
  const margem = o.margem ?? MARGEM_JANELA;
  const gap = o.gap ?? GAP_FLUTUANTE;
  const largura = Math.min(painel.largura, area.right - area.left - 2 * margem);
  const natural = o.alinhar === "fim" ? ancora.right - largura : ancora.left;
  const dx = entre(natural, area.left + margem, area.right - margem - largura) - natural;

  const espaco = { acima: ancora.top - gap - (area.top + margem), abaixo: area.bottom - margem - ancora.bottom - gap };
  const outro = o.preferir === "acima" ? "abaixo" : "acima";
  const vertical = painel.altura > espaco[o.preferir] && espaco[outro] > espaco[o.preferir] ? outro : o.preferir;
  const alturaMax = Math.max(espaco[vertical], ALTURA_MINIMA);
  return { dx, vertical, alturaMax, rolagem: painel.altura > alturaMax };
}

export type LadoSubmenu = "esquerda" | "direita" | "empilhado";

/** Onde abrir um submenu de `largura` ao lado de `painel`: o lado preferido se couber, senão o outro, senão "empilhado". */
export function ladoDoSubmenu(painel: Caixa, largura: number, area: Area, o: OpcoesFlutuante & { preferir: "esquerda" | "direita" }): LadoSubmenu {
  const margem = o.margem ?? MARGEM_JANELA;
  const gap = o.gap ?? GAP_FLUTUANTE;
  const cabe = { esquerda: painel.left - gap - margem - area.left >= largura, direita: area.right - painel.right - gap - margem >= largura };
  const outro = o.preferir === "esquerda" ? "direita" : "esquerda";
  if (cabe[o.preferir]) return o.preferir;
  if (cabe[outro]) return outro;
  return "empilhado";
}

/** Altura de um submenu alinhado pela base em `baseY`: nunca passa do topo da área visível. */
export function alturaDoSubmenu(baseY: number, teto: number, topo = 0, margem = MARGEM_JANELA): number {
  return Math.max(Math.min(teto, baseY - topo - margem), ALTURA_MINIMA);
}

/** A área visível de `el`: a janela cortada por cada ancestral que recorta (overflow ≠ visible). */
export function areaVisivel(el: Element): Area {
  const a = areaDaJanela(window.innerWidth, window.innerHeight);
  for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
    const cs = getComputedStyle(p);
    const cx = cs.overflowX !== "visible" && cs.overflowX !== "";
    const cy = cs.overflowY !== "visible" && cs.overflowY !== "";
    if (!cx && !cy) continue;
    const r = p.getBoundingClientRect();
    if (cx) {
      a.left = Math.max(a.left, r.left);
      a.right = Math.min(a.right, r.right);
    }
    if (cy) {
      a.top = Math.max(a.top, r.top);
      a.bottom = Math.min(a.bottom, r.bottom);
    }
  }
  return a;
}
