// Plano 30, item C: entrar e sair da tela inteira muda o tamanho do contêiner; o pty recebe o tamanho novo uma vez só.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render } from "@testing-library/react";

const t = vi.hoisted(() => ({ tam: { cols: 80, rows: 24 }, instancia: null as { cols: number; rows: number; options: Record<string, unknown> } | null }));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    textarea = document.createElement("textarea");
    options: Record<string, unknown> = {};
    modes = { bracketedPasteMode: false };
    constructor() {
      t.instancia = this;
    }
    loadAddon() {}
    open() {}
    focus() {}
    blur() {}
    attachCustomKeyEventHandler() {}
    onData() {
      return { dispose() {} };
    }
    write() {}
    reset() {}
    dispose() {}
  },
}));
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit() {
      if (t.instancia) Object.assign(t.instancia, t.tam);
    }
  },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));

const resizes = vi.hoisted(() => [] as [number, number][]);
/** Tamanho que o stream leu ao abrir cada conexão (é o que vai na URL do WebSocket). */
const naConexao = vi.hoisted(() => [] as ({ cols: number; rows: number } | null | undefined)[]);
vi.mock("@/lib/terminal", async (orig) => ({
  ...(await orig<typeof import("@/lib/terminal")>()),
  attachStream: (o: { tamanho?: () => { cols: number; rows: number } | null }) => {
    naConexao.push(o.tamanho?.());
    return { sendInput: () => true, resize: (c: number, r: number) => resizes.push([c, r]), close() {} };
  },
}));

import { TerminalView } from "./TerminalView";

let observer: (() => void) | null = null;
beforeEach(() => {
  resizes.length = 0;
  naConexao.length = 0;
  t.tam = { cols: 80, rows: 24 };
  vi.stubGlobal("ResizeObserver", class { constructor(cb: () => void) { observer = cb; } observe() {} disconnect() {} unobserve() {} });
  vi.stubGlobal("requestAnimationFrame", (f: () => void) => { f(); return 1; });
  vi.stubGlobal("cancelAnimationFrame", () => {});
});
afterEach(() => vi.unstubAllGlobals());

describe("TerminalView: tamanho do pty", () => {
  it("avisa o pty ao montar e só de novo quando colunas ou linhas de fato mudam (nada de rajada igual)", () => {
    render(<TerminalView cfg={{ addr: "http://x", token: "t" }} sessionId="s1" />);
    expect(resizes).toEqual([[80, 24]]);
    act(() => observer!()); // contêiner mexeu, mas cabem as mesmas colunas e linhas
    act(() => observer!());
    expect(resizes).toEqual([[80, 24]]);
    t.tam = { cols: 200, rows: 60 }; // tela inteira
    act(() => observer!());
    act(() => observer!());
    expect(resizes).toEqual([[80, 24], [200, 60]]);
    t.tam = { cols: 80, rows: 24 }; // volta
    act(() => observer!());
    expect(resizes).toEqual([[80, 24], [200, 60], [80, 24]]);
  });

  it("plano 35: o stream abre já com o tamanho medido (fit antes de conectar), não com o padrão do xterm", () => {
    t.tam = { cols: 143, rows: 37 };
    render(<TerminalView cfg={{ addr: "http://x", token: "t" }} sessionId="s1" />);
    expect(naConexao).toEqual([{ cols: 143, rows: 37 }]);
  });

  it("plano 35: fonte que termina de carregar depois do primeiro fit refaz a medida e reenvia o tamanho final ao pty", async () => {
    let fonteCarregou!: () => void;
    const carregada = new Promise<void>((ok) => (fonteCarregou = ok));
    vi.stubGlobal("document", Object.assign(document, { fonts: { load: () => carregada.then(() => []), ready: carregada } }));
    try {
      render(<TerminalView cfg={{ addr: "http://x", token: "t" }} sessionId="s1" />);
      expect(resizes).toEqual([[80, 24]]); // medido com a fonte reserva
      t.tam = { cols: 118, rows: 33 }; // com a Geist Mono as células têm outro tamanho
      await act(async () => {
        fonteCarregou();
        await carregada;
      });
      expect(resizes).toEqual([[80, 24], [118, 33]]);
      expect(t.instancia!.options.fontFamily).toContain("Geist Mono"); // o xterm só remede a célula quando a opção muda: voltou à fonte certa
    } finally {
      Reflect.deleteProperty(document, "fonts");
    }
  });

  it("plano 35: rajada de mudanças de layout termina com o último tamanho no pty, uma vez só", () => {
    render(<TerminalView cfg={{ addr: "http://x", token: "t" }} sessionId="s1" />);
    for (const tam of [{ cols: 90, rows: 20 }, { cols: 95, rows: 31 }, { cols: 100, rows: 40 }]) {
      t.tam = tam;
      act(() => observer!());
    }
    expect(resizes.at(-1)).toEqual([100, 40]);
    expect(t.instancia).toMatchObject({ cols: 100, rows: 40 });
  });
});
