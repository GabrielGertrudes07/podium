// Plano 248: o renderer não pode reter terminal nem iframe depois de trocar de sessão ou fechar a prévia.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, waitFor } from "@testing-library/react";

const vivos = vi.hoisted(() => ({ terms: 0, descartados: 0, streams: 0, fechados: 0 }));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    textarea = document.createElement("textarea");
    options: Record<string, unknown> = {};
    constructor() {
      vivos.terms++;
    }
    loadAddon() {}
    open() {}
    blur() {}
    attachCustomKeyEventHandler() {}
    onData() {
      return { dispose() {} };
    }
    write() {}
    reset() {}
    dispose() {
      vivos.descartados++;
    }
  },
}));
vi.mock("@xterm/addon-fit", () => ({ FitAddon: class { fit() {} } }));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@/lib/terminal", async (orig) => ({
  ...(await orig<typeof import("@/lib/terminal")>()),
  attachStream: () => {
    vivos.streams++;
    return { sendInput: () => true, resize() {}, close: () => vivos.fechados++ };
  },
}));

import { TerminalView } from "./TerminalView";
import { PainelPreviaApp } from "./previa/PainelPreviaApp";

describe("memória do renderer", () => {
  beforeEach(() => {
    vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} unobserve() {} });
  });

  it("trocar de sessão e desmontar descartam o xterm e fecham o stream de cada uma (nenhum fica vivo)", () => {
    const cfg = { addr: "http://x", token: "t" };
    const { rerender, unmount } = render(<TerminalView cfg={cfg} sessionId="a" />);
    for (const id of ["b", "c", "d"]) rerender(<TerminalView cfg={cfg} sessionId={id} />);
    expect(vivos.terms).toBe(4);
    expect(vivos.descartados).toBe(3);
    unmount();
    expect(vivos.descartados).toBe(4);
    expect(vivos.fechados).toBe(vivos.streams);
  });

  it("fechar a prévia remove o iframe do DOM (o processo do iframe some com ele)", async () => {
    const { container, unmount } = render(<PainelPreviaApp url="http://127.0.0.1:5173" onFechar={() => {}} />);
    await waitFor(() => expect(container.querySelector("iframe")).not.toBeNull());
    unmount();
    expect(document.querySelector("iframe")).toBeNull();
  });
});
