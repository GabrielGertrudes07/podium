import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useRef } from "react";

// Mock só nas bordas: xterm (precisa de canvas), o WebSocket do stream e o fetch do daemon.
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
  ...(await orig<typeof import("@/lib/terminal")>()),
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

import { AreaAnexo, bloquearArrasteForaDaArea, nomeCurto, TEMPO_CHIP_MS } from "./AreaAnexo";
import { TerminalView, type TerminalHandle } from "./TerminalView";

const cfg = { addr: "http://127.0.0.1:1", token: "t" };
const arq = (nome: string, tipo = "image/png") => new File(["x"], nome, { type: tipo });
const drop = (arquivos: File[], types = ["Files"]) => ({ dataTransfer: { types, files: arquivos, dropEffect: "" } });

let uploads: Array<{ url: string; nome: string }>;
let respostaUpload: () => Response;

function Cena({ comTerminal = true }: { comTerminal?: boolean }) {
  const termRef = useRef<TerminalHandle | null>(null);
  return (
    <AreaAnexo cfg={cfg} termRef={termRef} data-testid="area" aria-label="Terminal">
      <div data-testid="cabecalho">Título da sessão</div>
      {comTerminal ? <TerminalView cfg={cfg} sessionId="s1" handleRef={termRef} /> : <p>Aba de custo</p>}
    </AreaAnexo>
  );
}

function montar(caminhos: Record<string, string> | null, comTerminal = true) {
  window.podium = caminhos
    ? ({ getConfig: vi.fn(), setConfig: vi.fn(), caminhoDoArquivo: (f: File) => caminhos[f.name] ?? "" } as never)
    : undefined;
  render(<Cena comTerminal={comTerminal} />);
  return screen.getByTestId("area");
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} unobserve() {} });
  uploads = [];
  respostaUpload = () =>
    new Response(JSON.stringify({ path: "/Users/g/Library/Application Support/Podium/anexos/s1/20261129-0.000-copia.png", name: "copia.png", bytes: 1, type: "image/png" }), { status: 201 });
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    uploads.push({ url, nome: (init?.body as File)?.name });
    return respostaUpload();
  });
  URL.createObjectURL = vi.fn(() => "blob:miniatura");
  URL.revokeObjectURL = vi.fn();
  stream.aberto = true;
  stream.enviados = [];
  term.bracketed = true;
  term.focus.mockClear();
});
afterEach(() => {
  vi.unstubAllGlobals();
  window.podium = undefined;
});

describe("arrastar arquivo para a área da sessão (terminal e cabeçalho)", () => {
  it("destaca 'Solte para anexar' enquanto arrasta sobre o cabeçalho e some ao sair", () => {
    const area = montar({});
    fireEvent.dragEnter(screen.getByTestId("cabecalho"), drop([]));
    expect(screen.getByTestId("solte-para-anexar")).toBeTruthy();
    fireEvent.dragLeave(area, drop([]));
    expect(screen.queryByTestId("solte-para-anexar")).toBeNull();
  });

  it("dragover de arquivo faz preventDefault (senão o drop não dispara); texto da página não", () => {
    const area = montar({});
    expect(fireEvent.dragOver(area, drop([]))).toBe(false);
    expect(fireEvent.dragOver(area, drop([], ["text/plain"]))).toBe(true);
    fireEvent.dragEnter(area, drop([], ["text/plain"]));
    expect(screen.queryByTestId("solte-para-anexar")).toBeNull();
  });

  it("solta vários arquivos do disco: caminhos escapados, bracketed paste, sem Enter, nada copiado", async () => {
    const area = montar({ "a b.png": "/Users/g/Captura de Tela/a b.png", "ç.pdf": "/Users/g/ç's.pdf" });
    fireEvent.drop(area, drop([arq("a b.png"), arq("ç.pdf", "application/pdf")]));
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(stream.enviados).toEqual(["\u001b[200~/Users/g/Captura\\ de\\ Tela/a\\ b.png /Users/g/ç\\'s.pdf \u001b[201~"]);
    expect(uploads).toEqual([]);
    expect(screen.getByTestId("nota-resumo").textContent).toBe("a b.png +1");
    expect(term.focus).toHaveBeenCalled();
  });

  it("drop no CABEÇALHO tem o mesmo resultado do drop no terminal", async () => {
    montar({ "a.png": "/Users/g/a.png" });
    fireEvent.drop(screen.getByTestId("cabecalho"), drop([arq("a.png")]));
    await waitFor(() => expect(stream.enviados).toEqual(["\u001b[200~/Users/g/a.png \u001b[201~"]));
  });

  it("sem bracketed paste manda o texto puro", async () => {
    term.bracketed = false;
    const area = montar({ "a.png": "/Users/g/a.png" });
    fireEvent.drop(area, drop([arq("a.png")]));
    await waitFor(() => expect(stream.enviados).toEqual(["/Users/g/a.png "]));
  });

  it("caso 2: miniatura do print (caminho volátil) → envia os bytes ao daemon e insere o caminho da CÓPIA", async () => {
    const vol = "/var/folders/27/x/T/TemporaryItems/NSIRD_screencaptureui_AbC/Screenshot 2026-11-29 at 00.27.03.png";
    const area = montar({ "Screenshot 2026-11-29 at 00.27.03.png": vol });
    fireEvent.drop(area, drop([arq("Screenshot 2026-11-29 at 00.27.03.png")]));
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(uploads).toEqual([{ url: "http://127.0.0.1:1/v1/sessions/s1/anexos?name=Screenshot%202026-11-29%20at%2000.27.03.png", nome: "Screenshot 2026-11-29 at 00.27.03.png" }]);
    expect(stream.enviados[0]).toContain("Application\\ Support/Podium/anexos/s1/");
    expect(stream.enviados[0]).not.toContain("TemporaryItems");
    // feedback: chip curto (nome), sem o caminho longo, com miniatura de src válido (blob:)
    const chip = screen.getByTestId("nota-anexo");
    expect(chip.textContent).toContain("Screenshot 2026-11-29");
    expect(chip.textContent).not.toContain("anexos/s1/");
    expect(chip.getAttribute("title")).toContain("anexos/s1/");
    await waitFor(() => expect(screen.getByTestId("anexo-miniatura").getAttribute("src")).toBe("blob:miniatura"));
  });

  it("chip: no canto inferior direito (não centralizado sobre o chat), fecha no X e some sozinho em ~3 s", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const area = montar({ "a.png": "/Users/g/a.png" });
      fireEvent.drop(area, drop([arq("a.png")]));
      const chip = await screen.findByTestId("nota-anexo");
      expect(chip.className).toContain("right-2");
      expect(chip.className).toContain("bottom-2");
      expect(chip.className).not.toContain("left-1/2");
      fireEvent.click(screen.getByTestId("nota-fechar"));
      expect(screen.queryByTestId("nota-anexo")).toBeNull();
      fireEvent.drop(area, drop([arq("a.png")]));
      await screen.findByTestId("nota-anexo");
      act(() => void vi.advanceTimersByTime(TEMPO_CHIP_MS - 100));
      expect(screen.queryByTestId("nota-anexo")).not.toBeNull();
      act(() => void vi.advanceTimersByTime(200));
      expect(screen.queryByTestId("nota-anexo")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("CSP libera blob: em img-src (sem isso a miniatura do chip aparece quebrada)", async () => {
    const { readFileSync } = await import("node:fs");
    const html = readFileSync(`${process.cwd()}/index.html`, "utf8");
    expect(/img-src[^;]*\bblob:/.test(html)).toBe(true);
  });

  it("nomeCurto preserva a extensão", () => {
    expect(nomeCurto("a.png")).toBe("a.png");
    expect(nomeCurto("Screenshot 2026-11-29 at 00.27.03.png")).toBe("Screenshot 2026-11-29 a….png");
  });

  it("caso 4: imagem de página (sem caminho) também vira cópia; e no navegador (sem ponte) idem", async () => {
    const area = montar(null);
    fireEvent.drop(area, drop([arq("image.png")]));
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(uploads).toHaveLength(1);
  });

  it("falha da cópia (tipo recusado pelo daemon): erro claro com o motivo e nada inserido", async () => {
    respostaUpload = () => new Response(JSON.stringify({ error: { code: "invalid_request", message: "só imagem (PNG, JPEG, GIF, WebP) e PDF podem ser anexados" } }), { status: 400 });
    const area = montar({});
    fireEvent.drop(area, drop([arq("x.png")]));
    const alerta = await screen.findByRole("alert");
    expect(alerta.textContent).toMatch(/x\.png.*só imagem/);
    expect(stream.enviados).toEqual([]);
  });

  it("sessão sem terminal conectado: erro claro e nada inserido", async () => {
    stream.aberto = false;
    const area = montar({ "a.png": "/Users/g/a.png" });
    fireEvent.drop(area, drop([arq("a.png")]));
    expect((await screen.findByRole("alert")).textContent).toMatch(/sem terminal conectado/);
    expect(stream.enviados).toEqual([]);
  });

  it("aba sem terminal (custo/linha): avisa para abrir o Terminal, sem copiar nada", async () => {
    const area = montar({}, false);
    fireEvent.drop(area, drop([arq("a.png")]));
    expect((await screen.findByRole("alert")).textContent).toMatch(/aba Terminal/);
    expect(uploads).toEqual([]);
  });

  it("soltar não deixa o arquivo ser aberto pela janela (preventDefault no drop)", () => {
    const area = montar({ "a.png": "/Users/g/a.png" });
    expect(fireEvent.drop(area, drop([arq("a.png")]))).toBe(false);
  });
});

describe("arrastar para fora da área da sessão", () => {
  it("o arquivo não é aberto pela janela: dragover e drop fora da área têm preventDefault e efeito 'none'", () => {
    const fora = document.createElement("div");
    document.body.appendChild(fora);
    const off = bloquearArrasteForaDaArea();
    const dt = { types: ["Files"], files: [arq("a.png")], dropEffect: "copy" };
    const over = new Event("dragover", { bubbles: true, cancelable: true }) as DragEvent;
    Object.defineProperty(over, "dataTransfer", { value: dt });
    fora.dispatchEvent(over);
    expect(over.defaultPrevented).toBe(true);
    expect(dt.dropEffect).toBe("none");
    const sol = new Event("drop", { bubbles: true, cancelable: true }) as DragEvent;
    Object.defineProperty(sol, "dataTransfer", { value: dt });
    fora.dispatchEvent(sol);
    expect(sol.defaultPrevented).toBe(true);
    // texto da página arrastado (não é arquivo) não é mexido
    const txt = new Event("dragover", { bubbles: true, cancelable: true }) as DragEvent;
    Object.defineProperty(txt, "dataTransfer", { value: { types: ["text/plain"], dropEffect: "copy" } });
    fora.dispatchEvent(txt);
    expect(txt.defaultPrevented).toBe(false);
    off();
    fora.remove();
  });
});

describe("intermitência: nunca falhar em silêncio (relato do dono, 29/11 00:55)", () => {
  it("(a) arquivo sem caminho e sem tipo/extensão: o daemon decide pelo conteúdo (não recusa na ponta)", async () => {
    const area = montar({});
    fireEvent.drop(area, drop([new File(["x"], "Screenshot", { type: "" })]));
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(uploads.map((u) => u.nome)).toEqual(["Screenshot"]);
  });

  it("(a) getPathForFile que LANÇA exceção vira cópia dos bytes, não erro mudo", async () => {
    window.podium = {
      getConfig: vi.fn(),
      setConfig: vi.fn(),
      caminhoDoArquivo: () => {
        throw new Error("boom");
      },
    } as never;
    render(<Cena />);
    fireEvent.drop(screen.getByTestId("area"), drop([arq("a.png")]));
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(uploads).toHaveLength(1);
  });

  it("(a) files vazio mas com items do tipo arquivo (promessa de arquivo do SO): usa os items", async () => {
    const area = montar({});
    const f = arq("print.png");
    fireEvent.drop(area, { dataTransfer: { types: ["Files"], files: [], items: [{ kind: "file", getAsFile: () => f }], dropEffect: "" } });
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(uploads.map((u) => u.nome)).toEqual(["print.png"]);
  });

  it("(a) o SO não entregou nada: aviso claro, nada é inserido", async () => {
    const area = montar({});
    fireEvent.drop(area, { dataTransfer: { types: ["Files"], files: [], items: [], dropEffect: "" } });
    expect((await screen.findByRole("alert")).textContent).toMatch(/não entregou nenhum arquivo/);
    expect(stream.enviados).toEqual([]);
  });

  it("(a) erro inesperado no meio do anexar vira aviso (nunca promessa rejeitada sem ninguém ver)", async () => {
    window.podium = { getConfig: vi.fn(), setConfig: vi.fn(), caminhoDoArquivo: (f: File) => (f.name === "a.png" ? "/Users/g/a.png" : "") } as never;
    vi.stubGlobal("fetch", async () => {
      throw new TypeError("Failed to fetch");
    });
    render(<Cena />);
    fireEvent.drop(screen.getByTestId("area"), drop([arq("b.png")]));
    expect((await screen.findByRole("alert")).textContent).toMatch(/b\.png/);
  });

  it("(d) arraste de link/imagem de PÁGINA (sem Files, com text/uri-list): bloqueia a navegação e AVISA", async () => {
    const area = montar({});
    expect(fireEvent.dragOver(area, drop([], ["text/uri-list", "text/html"]))).toBe(false);
    fireEvent.drop(area, drop([], ["text/uri-list", "text/html"]));
    expect((await screen.findByRole("alert")).textContent).toMatch(/link|página/i);
    expect(stream.enviados).toEqual([]);
  });

  it("(d) types sem 'Files' mas items do tipo arquivo: tratado como arquivo", () => {
    const area = montar({});
    expect(fireEvent.dragOver(area, { dataTransfer: { types: ["application/x-arquivo"], items: [{ kind: "file", type: "image/png" }], files: [] } })).toBe(false);
  });

  it("(c) dragleave desbalanceado (cancelou com Esc depois de entrar em filhos): o destaque não trava", () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      montar({});
      fireEvent.dragEnter(screen.getByTestId("area"), drop([]));
      fireEvent.dragEnter(screen.getByTestId("cabecalho"), drop([]));
      fireEvent.dragLeave(screen.getByTestId("cabecalho"), drop([])); // só um leave: contador fica em 1
      expect(screen.getByTestId("solte-para-anexar")).toBeTruthy();
      act(() => {
        vi.advanceTimersByTime(1500); // sem dragover por 1,5 s: o arraste acabou
      });
      expect(screen.queryByTestId("solte-para-anexar")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("(c) dragover contínuo mantém o destaque (o relógio só vale sem eventos)", () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      const area = montar({});
      fireEvent.dragEnter(area, drop([]));
      for (let i = 0; i < 5; i++) {
        act(() => {
          vi.advanceTimersByTime(600);
        });
        fireEvent.dragOver(area, drop([]));
      }
      expect(screen.getByTestId("solte-para-anexar")).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });

  it("(c) drop depois de contador desbalanceado ainda anexa e limpa o destaque", async () => {
    const area = montar({ "a.png": "/Users/g/a.png" });
    fireEvent.dragEnter(area, drop([]));
    fireEvent.dragEnter(screen.getByTestId("cabecalho"), drop([]));
    fireEvent.drop(screen.getByTestId("cabecalho"), drop([arq("a.png")]));
    await waitFor(() => expect(stream.enviados).toHaveLength(1));
    expect(screen.queryByTestId("solte-para-anexar")).toBeNull();
  });

  it("(b) soltar arquivo FORA da área da sessão (lista, barra de topo): não abre o arquivo e AVISA onde soltar", async () => {
    montar({});
    const off = bloquearArrasteForaDaArea();
    const fora = document.createElement("div");
    document.body.appendChild(fora);
    const sol = new Event("drop", { bubbles: true, cancelable: true }) as DragEvent;
    Object.defineProperty(sol, "dataTransfer", { value: { types: ["Files"], files: [arq("a.png")] } });
    fora.dispatchEvent(sol);
    expect(sol.defaultPrevented).toBe(true);
    expect((await screen.findByRole("alert")).textContent).toMatch(/solte.*área da sessão|dentro da sessão/i);
    off();
    fora.remove();
  });
});
