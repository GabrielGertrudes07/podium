import { describe, expect, it } from "vitest";
import { blobDoConteudo, nomeDoDownload } from "./baixar";

describe("baixar artifact", () => {
  it("nome do arquivo: tira caminho e caracteres perigosos, garante a extensão", () => {
    expect(nomeDoDownload("grafico.html", "html")).toBe("grafico.html");
    expect(nomeDoDownload("../../etc/passwd", "md")).toBe("_.._etc_passwd.md");
    expect(nomeDoDownload("", "svg")).toBe("artifact.svg");
    expect(nomeDoDownload(".oculto", "html")).toBe("oculto.html");
    expect(nomeDoDownload("foto.png", "image")).toBe("foto.png");
  });

  it("texto vira blob do mesmo tipo, byte a byte", async () => {
    const b = blobDoConteudo({ tipo: "html", mime: "text/html; charset=utf-8", texto: "<h1>olá</h1>", omitidos: 0 });
    expect(b.type).toBe("text/html");
    expect(await b.text()).toBe("<h1>olá</h1>");
  });

  it("imagem decodifica o data URI para os bytes originais", async () => {
    const b = blobDoConteudo({ tipo: "image", mime: "image/png", texto: "", dataUrl: "data:image/png;base64,AAEC/w==", omitidos: 0 });
    expect(b.type).toBe("image/png");
    expect([...new Uint8Array(await b.arrayBuffer())]).toEqual([0, 1, 2, 255]);
  });
});
