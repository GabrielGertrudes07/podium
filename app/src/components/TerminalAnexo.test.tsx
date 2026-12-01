import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

// Mock só nas bordas: xterm (precisa de canvas) e o WebSocket do stream.
const term = vi.hoisted(() => ({ bracketed: true, focus: vi.fn() }));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    textarea = document.createElement("textarea");
    options = {};
    get modes() {
      return { bracketedPasteMode: term.bracketed };
    }
    loadAddon() {}
    open() {}
    focus = term.focus;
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
vi.mock("@xterm/addon-fit", () => ({ FitAddon: class { fit() {} } }));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));

const stream = vi.hoisted(() => ({ aberto: true, enviados: [] as string[] }));
vi.mock("@/lib/terminal", async (orig) => ({
  ...(await orig<typeof import("@/lib/terminal")>()), // agruparPorQuadro é lógica pura: fica real
  attachStream: () => ({
    sendInput: (d: string) => {
      if (!stream.aberto) return false;
      stream.enviados.push(d);
      return true;
    },
    resize() {},
    close() {},
  }),
}));

import { TerminalView } from "./TerminalView";

const cfg = { addr: "http://127.0.0.1:1", token: "t" };

function montar(caminhos: Record<string, string> | null) {
  window.podium = caminhos
    ? ({ getConfig: vi.fn(), setConfig: vi.fn(), caminhoDoArquivo: (f: File) => caminhos[f.name] ?? "" } as never)
    : undefined;
  render(<TerminalView cfg={cfg} sessionId="s1" />);
  return screen.getByTestId("chat");
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} unobserve() {} });
  stream.aberto = true;
  stream.enviados = [];
  term.bracketed = true;
  term.focus.mockClear();
});
afterEach(() => {
  vi.unstubAllGlobals();
  window.podium = undefined;
});

describe("colar imagem", () => {
  const colar = (chat: HTMLElement, types: string[], items: Array<{ kind: string; type: string }>) =>
    fireEvent.paste(chat, { clipboardData: { types, items, getData: () => "" } });

  it("só imagem: envia Ctrl+V (0x16) ao pty", () => {
    const chat = montar({});
    colar(chat, ["Files"], [{ kind: "file", type: "image/png" }]);
    expect(stream.enviados).toEqual(["\u0016"]);
  });

  it("só texto: não envia Ctrl+V", () => {
    const chat = montar({});
    colar(chat, ["text/plain"], [{ kind: "string", type: "text/plain" }]);
    expect(stream.enviados).toEqual([]);
  });

  it("imagem com texto: não envia Ctrl+V (paste normal)", () => {
    const chat = montar({});
    colar(chat, ["text/plain", "Files"], [{ kind: "file", type: "image/png" }]);
    expect(stream.enviados).toEqual([]);
  });

  it("sessão sem terminal: erro claro", () => {
    stream.aberto = false;
    const chat = montar({});
    colar(chat, ["Files"], [{ kind: "file", type: "image/png" }]);
    expect(screen.getByRole("alert").textContent).toMatch(/sem terminal conectado/);
  });

  it("no navegador: avisa que a imagem não chega ao computador da sessão", () => {
    const chat = montar(null);
    colar(chat, ["Files"], [{ kind: "file", type: "image/png" }]);
    expect(stream.enviados).toEqual([]);
    expect(screen.getByRole("alert").textContent).toMatch(/app instalado/);
  });
});
