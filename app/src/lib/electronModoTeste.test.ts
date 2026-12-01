// Plano 56: no e2e o Electron nunca aparece na tela do dono (janela oculta, sem Dock, sem foco). Fora do modo teste nada muda.
import { createRequire } from "node:module";
import { describe, expect, it } from "vitest";

const { modoTeste, opcoesDaJanela } = createRequire(import.meta.url)("../../electron/modo-teste.cjs") as {
  modoTeste: (env: Record<string, string | undefined>) => boolean;
  opcoesDaJanela: (base: Record<string, unknown>, env: Record<string, string | undefined>) => Record<string, unknown>;
};

describe("modo teste do Electron (e2e sem janela visível)", () => {
  it("só liga com PODIUM_E2E=1 E PODIUM_FAKE=1 juntos", () => {
    expect(modoTeste({ PODIUM_E2E: "1", PODIUM_FAKE: "1" })).toBe(true);
    expect(modoTeste({ PODIUM_E2E: "1" })).toBe(false); // sem o daemon fake, nunca esconde a janela de um uso real
    expect(modoTeste({ PODIUM_FAKE: "1" })).toBe(false); // o e2e antigo sem a marca continua visível (e quebra o preflight, de propósito)
    expect(modoTeste({ PODIUM_E2E: "0", PODIUM_FAKE: "1" })).toBe(false);
    expect(modoTeste({})).toBe(false);
  });

  it("em modo teste a janela nasce oculta (show:false não rouba foco nem aparece)", () => {
    const o = opcoesDaJanela({ width: 1360, height: 860, title: "Podium" }, { PODIUM_E2E: "1", PODIUM_FAKE: "1" });
    expect(o.show).toBe(false);
    expect(o).toMatchObject({ width: 1360, height: 860, title: "Podium" }); // o resto das opções passa intacto
  });

  it("em modo teste a janela oculta não é estrangulada, e as webPreferences do app seguem intactas", () => {
    const o = opcoesDaJanela({ title: "Podium", webPreferences: { contextIsolation: true, sandbox: true } }, { PODIUM_E2E: "1", PODIUM_FAKE: "1" });
    expect(o.webPreferences).toEqual({ contextIsolation: true, sandbox: true, backgroundThrottling: false });
    expect(opcoesDaJanela({ title: "Podium" }, { PODIUM_E2E: "1", PODIUM_FAKE: "1" }).webPreferences).toEqual({ backgroundThrottling: false });
  });

  it("fora do modo teste as opções não mudam (`show` não entra)", () => {
    const base = { width: 1360, height: 860, title: "Podium" };
    const o = opcoesDaJanela(base, {});
    expect(o).toEqual(base);
    expect("show" in o).toBe(false);
  });
});
