// Plano 67E: a foto da câmera do celular é reduzida antes de virar bloco de imagem (o daemon recusa mais de 5 MB e o celular não copia arquivo pelo /anexos).
import { afterEach, describe, expect, it, vi } from "vitest";
import { LADO_FOTO_CELULAR, LIMITE_FOTO_CELULAR, prepararFotoCelular } from "./compositor";

const arquivo = (bytes: number, type = "image/jpeg", name = "IMG_0001.jpeg") => new File([new Uint8Array(bytes)], name, { type });

afterEach(() => vi.unstubAllGlobals());

describe("prepararFotoCelular", () => {
  it("foto pequena passa como está (sem decodificar)", async () => {
    const f = arquivo(LIMITE_FOTO_CELULAR);
    expect(await prepararFotoCelular(f)).toBe(f);
  });

  it("GIF e PDF nunca são mexidos, mesmo grandes", async () => {
    const gif = arquivo(LIMITE_FOTO_CELULAR * 4, "image/gif", "a.gif");
    expect(await prepararFotoCelular(gif)).toBe(gif);
    const pdf = arquivo(LIMITE_FOTO_CELULAR * 4, "application/pdf", "a.pdf");
    expect(await prepararFotoCelular(pdf)).toBe(pdf);
  });

  it("sem suporte do navegador (ou decodificação que falha) devolve o original em vez de perder o anexo", async () => {
    const f = arquivo(LIMITE_FOTO_CELULAR * 4);
    expect(await prepararFotoCelular(f)).toBe(f); // jsdom não tem createImageBitmap
    vi.stubGlobal("createImageBitmap", vi.fn().mockRejectedValue(new Error("formato não suportado")));
    expect(await prepararFotoCelular(f)).toBe(f);
  });

  it("foto grande vira JPEG com o lado maior em 2000 px, mantendo a proporção, e o nome troca a extensão", async () => {
    const f = arquivo(LIMITE_FOTO_CELULAR * 4, "image/jpeg", "IMG_0001.HEIC.jpeg");
    vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ width: 4000, height: 3000, close: vi.fn() }));
    const desenhos: number[][] = [];
    const ctx = { drawImage: (_i: unknown, _x: number, _y: number, w: number, h: number) => desenhos.push([w, h]) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
    vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb, tipo, q) => {
      expect(tipo).toBe("image/jpeg");
      expect(q).toBe(0.85);
      cb(new Blob([new Uint8Array(300_000)], { type: "image/jpeg" }));
    });
    const r = await prepararFotoCelular(f);
    expect(desenhos).toEqual([[LADO_FOTO_CELULAR, 1500]]);
    expect(r).not.toBe(f);
    expect(r.type).toBe("image/jpeg");
    expect(r.size).toBe(300_000);
    expect(r.name).toBe("IMG_0001.HEIC.jpg");
  });

  it("se a versão reduzida não ficou menor, fica o original", async () => {
    const f = arquivo(LIMITE_FOTO_CELULAR + 10);
    vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ width: 100, height: 100, close: vi.fn() }));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage: () => {} } as unknown as CanvasRenderingContext2D);
    vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb) => cb(new Blob([new Uint8Array(LIMITE_FOTO_CELULAR * 2)])));
    expect(await prepararFotoCelular(f)).toBe(f);
  });
});
