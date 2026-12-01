// Plano 74: o tour de primeiro uso abre sozinho num perfil novo e cobriria as telas que os specs testam.
// Os specs marcam o tour como visto (a mesma chave que o app grava) e recarregam; o tour em si é coberto no vitest.
import type { BrowserContext, Page } from "@playwright/test";

export const TOUR_VISTO = JSON.stringify({ visto: true });

/** Janela já aberta (Electron): grava o "visto" e recarrega, para o app subir sem o tour. */
export async function semTour(page: Page): Promise<Page> {
  await page.evaluate((v) => localStorage.setItem("podium.tour", v), TOUR_VISTO);
  await page.reload();
  return page;
}

/** Contexto de navegador (PWA no celular): o "visto" já está lá antes de qualquer página carregar. */
export async function contextoSemTour(ctx: BrowserContext): Promise<void> {
  await ctx.addInitScript((v) => {
    try {
      localStorage.setItem("podium.tour", v);
    } catch {
      /* sem storage */
    }
  }, TOUR_VISTO);
}
