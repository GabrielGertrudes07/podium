// Plano 86: leitura de foto de perfil pelo processo principal (função pura com a imagem injetada).
import { createRequire } from "node:module";
import { describe, expect, it, vi } from "vitest";

const { lerFoto, EXTENSOES_FOTO } = createRequire(import.meta.url)("../../electron/foto.cjs") as {
  lerFoto: (a: { caminho: unknown; abrirImagem: (p: string) => unknown; tamanhoDoArquivo?: (p: string) => number }) => { ok: boolean; dataUrl?: string; erro?: string };
  EXTENSOES_FOTO: string[];
};

function imagem(w: number, h: number, vazia = false) {
  const redimensionada = { isEmpty: () => false, getSize: () => ({ width: 1600, height: 900 }), resize: vi.fn(), toJPEG: () => Buffer.from("jpeg") };
  const img = { isEmpty: () => vazia, getSize: () => ({ width: w, height: h }), resize: vi.fn(() => redimensionada), toJPEG: () => Buffer.from("jpeg") };
  return { img, redimensionada };
}

describe("lerFoto (IPC podium:ler-foto / escolher-foto)", () => {
  it("recusa caminho relativo, vazio ou que não é texto, sem abrir nada", () => {
    const abrirImagem = vi.fn();
    for (const caminho of ["foto.png", "../foto.png", "", undefined, 42, { toString: () => "/a.png" }]) {
      expect(lerFoto({ caminho, abrirImagem })).toEqual({ ok: false, erro: "Arquivo inválido." });
    }
    expect(abrirImagem).not.toHaveBeenCalled();
  });

  it("recusa extensão que não é imagem (texto, chave, script) sem abrir o arquivo", () => {
    const abrirImagem = vi.fn();
    for (const caminho of ["/Users/x/.ssh/id_rsa", "/Users/x/notas.txt", "/Users/x/a.png.sh", "/Users/x/foto", "/etc/passwd"]) {
      expect(lerFoto({ caminho, abrirImagem })).toEqual({ ok: false, erro: "Escolha um arquivo de imagem." });
    }
    expect(abrirImagem).not.toHaveBeenCalled();
  });

  it("aceita todas as extensões de imagem, em maiúscula também, e devolve JPEG em data URL sem o caminho", () => {
    expect(EXTENSOES_FOTO).toEqual(["jpg", "jpeg", "png", "heic", "heif", "gif", "webp", "tif", "tiff", "bmp"]);
    const { img } = imagem(800, 600);
    const r = lerFoto({ caminho: "/Users/x/Fotos/IMG_0001.HEIC", abrirImagem: () => img });
    expect(r).toEqual({ ok: true, dataUrl: "data:image/jpeg;base64," + Buffer.from("jpeg").toString("base64") });
    expect(JSON.stringify(r)).not.toContain("IMG_0001");
    expect(img.resize).not.toHaveBeenCalled(); // pequena: não reduz
  });

  it("reduz o lado maior para 1600 px (paisagem pela largura, retrato pela altura)", () => {
    const paisagem = imagem(4000, 3000);
    lerFoto({ caminho: "/a/b.jpg", abrirImagem: () => paisagem.img });
    expect(paisagem.img.resize).toHaveBeenCalledWith({ width: 1600, quality: "good" });
    const retrato = imagem(3000, 4000);
    lerFoto({ caminho: "/a/b.jpg", abrirImagem: () => retrato.img });
    expect(retrato.img.resize).toHaveBeenCalledWith({ height: 1600, quality: "good" });
  });

  it("arquivo enorme é recusado antes de abrir; imagem vazia ou falha ao abrir dão erro em português", () => {
    const abrirImagem = vi.fn(() => imagem(1, 1).img);
    expect(lerFoto({ caminho: "/a/b.png", abrirImagem, tamanhoDoArquivo: () => 61 * 1024 * 1024 }).erro).toMatch(/grande demais/);
    expect(abrirImagem).not.toHaveBeenCalled();
    expect(lerFoto({ caminho: "/a/b.png", abrirImagem: () => imagem(1, 1, true).img }).erro).toMatch(/iCloud/);
    expect(lerFoto({ caminho: "/a/b.png", abrirImagem: () => { throw new Error("boom"); } })).toEqual({ ok: false, erro: "Não consegui abrir essa imagem." });
  });
});
