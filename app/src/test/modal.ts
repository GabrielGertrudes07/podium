import { expect } from "vitest";

const LARGURAS = { sm: 380, md: 480, lg: 640 } as const;

/** Plano 26: a caixa do diálogo usa exatamente o token de largura e nunca passa de 80% da altura da janela. */
export function expectLimitesDoModal(dialog: HTMLElement, tamanho: keyof typeof LARGURAS) {
  const classes = dialog.className.split(/\s+/);
  const larguras = classes.filter((c) => /^(sm:)?max-w-\[\d+px\]$/.test(c));
  expect(larguras, `diálogo "${dialog.getAttribute("aria-label") ?? dialog.textContent?.slice(0, 30)}" sem token de largura`).toEqual([`sm:max-w-[${LARGURAS[tamanho]}px]`]);
  expect(classes).toContain("max-h-[80vh]");
}
