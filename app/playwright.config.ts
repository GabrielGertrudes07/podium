import { defineConfig } from "@playwright/test";

// Plano 56: o e2e nunca abre janela na tela do dono. O Electron dos specs herda esta marca (junto com PODIUM_FAKE=1 dos specs) e sobe
// oculto, sem Dock e sem foco (electron/modo-teste.cjs). Não remova: sem ela as janelas voltam a aparecer.
process.env.PODIUM_E2E = "1";

export default defineConfig({
  testDir: "e2e",
  timeout: 60_000,
  workers: 1,
  reporter: "line",
});
