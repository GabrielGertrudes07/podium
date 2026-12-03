// Plano 241: lógica pura do Tray e do "Abrir ao iniciar" (lado Electron; app e login item injetados).
import { createRequire } from "node:module";
import { describe, expect, it, vi } from "vitest";

const B = createRequire(import.meta.url)("../../electron/bandeja.cjs") as {
  contagemValida: (n: unknown) => number;
  textoContagem: (n: unknown) => string;
  tituloDaBandeja: (n: unknown) => string;
  modeloDoMenu: (n: number, a: { abrir: () => void; sessoes: () => void; sair: () => void }) => { label?: string; type?: string; enabled?: boolean; click?: () => void }[];
  definirAbrirAoIniciar: (app: unknown, plat: string, ligar: unknown) => { ok: boolean; ligado: boolean };
  abrirAoIniciarLigado: (app: unknown, plat: string) => boolean;
};

describe("contagem da bandeja", () => {
  it.each([
    [0, 0], [3, 3], [-1, 0], [1.5, 0], ["7", 0], [null, 0], [NaN, 0], [5000, 999],
  ])("contagemValida(%j) = %j", (entrada, esperado) => {
    expect(B.contagemValida(entrada)).toBe(esperado);
  });
  it("textos em português, singular e plural", () => {
    expect(B.textoContagem(0)).toBe("Nada precisa de você");
    expect(B.textoContagem(1)).toBe("1 precisa de você");
    expect(B.textoContagem(4)).toBe("4 precisam de você");
    expect(B.tituloDaBandeja(0)).toBe("");
    expect(B.tituloDaBandeja(4)).toBe("4");
  });
  it("menu: Abrir Podium, Sessões e Sair chamam as ações certas", () => {
    const a = { abrir: vi.fn(), sessoes: vi.fn(), sair: vi.fn() };
    const m = B.modeloDoMenu(2, a);
    expect(m[0].label).toBe("2 precisam de você");
    for (const l of ["Abrir Podium", "Sessões", "Sair do Podium"]) m.find((i) => i.label === l)?.click?.();
    expect(a.abrir).toHaveBeenCalledOnce();
    expect(a.sessoes).toHaveBeenCalledOnce();
    expect(a.sair).toHaveBeenCalledOnce();
  });
});

describe("abrir ao iniciar", () => {
  const appFalso = () => {
    let aberto = false;
    return { getLoginItemSettings: () => ({ openAtLogin: aberto }), setLoginItemSettings: vi.fn((o: { openAtLogin: boolean }) => { aberto = o.openAtLogin; }) };
  };
  it("começa desligado e liga/desliga lendo o estado de volta", () => {
    const app = appFalso();
    expect(B.abrirAoIniciarLigado(app, "darwin")).toBe(false);
    expect(B.definirAbrirAoIniciar(app, "darwin", true)).toEqual({ ok: true, ligado: true });
    expect(B.definirAbrirAoIniciar(app, "darwin", false)).toEqual({ ok: true, ligado: false });
  });
  it("recusa valor que não é boolean e plataforma sem suporte, sem tocar no sistema", () => {
    const app = appFalso();
    expect(B.definirAbrirAoIniciar(app, "darwin", "sim").ok).toBe(false);
    expect(B.definirAbrirAoIniciar(app, "linux", true).ok).toBe(false);
    expect(app.setLoginItemSettings).not.toHaveBeenCalled();
  });
});
