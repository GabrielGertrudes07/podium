import { afterEach, describe, expect, it, vi } from "vitest";
import { exportarMarcado, legendaDasMarcas, type Marca } from "./marcas";

const circulo: Marca = { tipo: "circulo", x1: 540, y1: 160, x2: 740, y2: 260 };

describe("legendaDasMarcas", () => {
  it("vazio não gera legenda", () => expect(legendaDasMarcas([])).toBe(""));
  it("uma marca: círculo no centro", () => expect(legendaDasMarcas([circulo])).toBe("1 marca: círculo em 640×210"));
  it("várias marcas, na ordem", () => {
    const l = legendaDasMarcas([circulo, { tipo: "seta", x1: 10, y1: 20, x2: 300, y2: 80 }, { tipo: "texto", x1: 5, y1: 6, x2: 5, y2: 6, texto: "aqui" }]);
    expect(l).toBe('3 marcas: círculo em 640×210; seta de 10×20 até 300×80; texto "aqui" em 5×6');
  });
});

describe("exportarMarcado", () => {
  afterEach(() => vi.restoreAllMocks());

  function falsoCanvas(tamanhoPng: number) {
    const chamadas: string[] = [];
    const ctx = new Proxy({ chamadas }, { get: (_t, k) => (k === "chamadas" ? chamadas : (...a: unknown[]) => void chamadas.push(`${String(k)}:${a.length}`)), set: () => true });
    const c = { width: 0, height: 0, getContext: () => ctx, toBlob: (cb: (b: Blob) => void, tipo = "image/png") => cb(new Blob([new Uint8Array(tipo === "image/jpeg" ? 500 : tamanhoPng)], { type: tipo })) };
    const orig = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((t: string) => (t === "canvas" ? c : orig(t))) as typeof document.createElement);
    return { c, chamadas };
  }

  it("grava as marcas no canvas na resolução da imagem e devolve PNG", async () => {
    const { c, chamadas } = falsoCanvas(1000);
    const f = await exportarMarcado({ naturalWidth: 800, naturalHeight: 400 } as unknown as HTMLImageElement, [circulo], "tela.png");
    expect([c.width, c.height]).toEqual([800, 400]);
    expect(chamadas).toContain("ellipse:7");
    expect(f.type).toBe("image/png");
    expect(f.name).toBe("tela-marcado.png");
  });

  it("imagem grande é reduzida a 2000 px de lado maior", async () => {
    const { c } = falsoCanvas(1000);
    await exportarMarcado({ naturalWidth: 6000, naturalHeight: 3000 } as unknown as HTMLImageElement, [circulo], "x.png");
    expect([c.width, c.height]).toEqual([2000, 1000]);
  });

  it("PNG acima do limite (>5 MB) sai como JPEG reduzido, pelo caminho do #269", async () => {
    falsoCanvas(6 * 1024 * 1024);
    vi.stubGlobal("createImageBitmap", async () => ({ width: 100, height: 100, close() {} }));
    const f = await exportarMarcado({ naturalWidth: 100, naturalHeight: 100 } as unknown as HTMLImageElement, [circulo], "x.png");
    vi.unstubAllGlobals();
    expect(f.type).toBe("image/jpeg");
    expect(f.size).toBeLessThan(5 * 1024 * 1024);
  });
});
