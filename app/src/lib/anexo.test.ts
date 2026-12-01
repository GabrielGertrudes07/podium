import { describe, expect, it } from "vitest";
import { anexar, caminhoVolatil, colagemSoImagem, ehAnexavel, ehArrasteDeArquivo, escaparCaminho, mensagemAnexo, montarAnexos, MAX_ANEXO, paraPty } from "./anexo";
import { ApiError } from "./api";

describe("escaparCaminho", () => {
  it.each([
    ["/Users/g/foo.png", "/Users/g/foo.png"],
    ["/Users/g/Captura de Tela 2026.png", "/Users/g/Captura\\ de\\ Tela\\ 2026.png"],
    ["/tmp/it's \"x\".png", "/tmp/it\\'s\\ \\\"x\\\".png"],
    ["/tmp/a(1)&b;c.png", "/tmp/a\\(1\\)\\&b\\;c.png"],
    ["/tmp/relatório ação.pdf", "/tmp/relatório\\ ação.pdf"],
    ["/tmp/a\\b.png", "/tmp/a\\\\b.png"],
    ["/tmp/$HOME `x`.png", "/tmp/\\$HOME\\ \\`x\\`.png"],
  ])("%s", (entrada, esperado) => {
    expect(escaparCaminho(entrada)).toBe(esperado);
  });

  it("recusa vazio e caractere de controle (nome com \\n ou ESC viraria comando no pty)", () => {
    expect(escaparCaminho("")).toBeNull();
    expect(escaparCaminho("/tmp/a\nrm -rf ~")).toBeNull();
    expect(escaparCaminho("/tmp/a\u001b[201~b")).toBeNull();
    expect(escaparCaminho("/tmp/a\rb")).toBeNull();
  });
});

describe("montarAnexos", () => {
  it("vários arquivos: separados por espaço, sem Enter", () => {
    const a = montarAnexos([
      ["a.png", "/tmp/a b.png"],
      ["c.pdf", "/tmp/c.pdf"],
    ]);
    expect(a).toEqual({ texto: "/tmp/a\\ b.png /tmp/c.pdf ", n: 2, recusados: [] });
    expect(a.texto).not.toMatch(/[\r\n]/);
  });
  it("arquivo sem caminho (SO não informou) vai para recusados, os outros entram", () => {
    const a = montarAnexos([
      ["x.png", ""],
      ["y.png", "/tmp/y.png"],
    ]);
    expect(a).toEqual({ texto: "/tmp/y.png ", n: 1, recusados: ["x.png"] });
  });
});

describe("mensagemAnexo", () => {
  const ok = (nome: string) => ({ nome, caminho: "/x/" + nome, copiado: false, miniatura: null });
  it("singular, plural e erro nunca silencioso", () => {
    expect(mensagemAnexo({ texto: "x ", anexados: [ok("a")], falhas: [] })).toEqual({ tipo: "ok", texto: "1 arquivo anexado" });
    expect(mensagemAnexo({ texto: "x ", anexados: [ok("a"), ok("b"), ok("c")], falhas: [] }).texto).toBe("3 arquivos anexados");
    expect(mensagemAnexo({ texto: "", anexados: [], falhas: [{ nome: "a.png", motivo: "passa de 20 MB" }] })).toEqual({
      tipo: "erro",
      texto: "Não anexei a.png: passa de 20 MB.",
    });
    expect(mensagemAnexo({ texto: "x ", anexados: [ok("a")], falhas: [{ nome: "b.png", motivo: "tipo" }] })).toEqual({
      tipo: "erro",
      texto: "1 anexado; não anexei b.png: tipo.",
    });
  });
});

describe("paraPty", () => {
  it("bracketed paste só quando o agente liga; ESC no texto é descartado", () => {
    expect(paraPty("/a ", true)).toBe("\u001b[200~/a \u001b[201~");
    expect(paraPty("/a ", false)).toBe("/a ");
    expect(paraPty("/a\u001b[201~ rm", true)).toBe("\u001b[200~/a[201~ rm\u001b[201~");
  });
});

describe("ehArrasteDeArquivo", () => {
  it("só arquivo; texto e link da página não", () => {
    expect(ehArrasteDeArquivo(["Files"])).toBe(true);
    expect(ehArrasteDeArquivo(["text/plain", "text/uri-list"])).toBe(false);
    expect(ehArrasteDeArquivo(undefined)).toBe(false);
  });
});

describe("colagemSoImagem", () => {
  const img = [{ kind: "file", type: "image/png" }];
  it("imagem sem texto envia Ctrl+V", () => {
    expect(colagemSoImagem({ types: ["Files"], items: img })).toBe(true);
  });
  it("só texto não envia", () => {
    expect(colagemSoImagem({ types: ["text/plain"], items: [{ kind: "string", type: "text/plain" }] })).toBe(false);
  });
  it("imagem com texto segue pelo paste normal", () => {
    expect(colagemSoImagem({ types: ["text/plain", "Files"], items: img })).toBe(false);
  });
  it("arquivo que não é imagem, vazio e nulo não enviam", () => {
    expect(colagemSoImagem({ types: ["Files"], items: [{ kind: "file", type: "application/pdf" }] })).toBe(false);
    expect(colagemSoImagem({ types: [], items: [] })).toBe(false);
    expect(colagemSoImagem(null)).toBe(false);
  });
});

describe("caminhoVolatil (H1: o SO apaga ou nega leitura depois)", () => {
  it.each([
    "/var/folders/27/ktp3mtf1/T/TemporaryItems/NSIRD_screencaptureui_AbC/Screenshot 2026-11-29 at 00.27.03.png",
    "/private/var/folders/27/x/T/a.png",
    "/tmp/a.png",
    "/private/tmp/a.png",
    "/var/tmp/a.png",
    "/Users/g/Library/Caches/com.app/a.png",
    "/Users/g/Library/Containers/x/Data/tmp/TemporaryItems/a.png",
  ])("%s é volátil", (p) => expect(caminhoVolatil(p)).toBe(true));
  it.each(["/Users/g/Desktop/a.png", "/Users/g/Downloads/Captura de Tela.png", "/Volumes/HD/tmp-fotos/a.png", "/Users/g/Projetos/tmp/a.png", ""])(
    "%s não é volátil",
    (p) => expect(caminhoVolatil(p)).toBe(false),
  );
});

describe("ehAnexavel (só imagem e PDF vão por bytes)", () => {
  it("pelo tipo ou, sem tipo, pela extensão", () => {
    expect(ehAnexavel("a.png", "image/png")).toBe(true);
    expect(ehAnexavel("a", "application/pdf")).toBe(true);
    expect(ehAnexavel("Foto.JPG", "")).toBe(true);
    expect(ehAnexavel("a.txt", "text/plain")).toBe(false);
    expect(ehAnexavel("a.sh", "")).toBe(false);
  });
});

describe("anexar (cópia estável para o que o SO não garante)", () => {
  const arq = (nome: string, tipo = "image/png", bytes = "x") => new File([bytes], nome, { type: tipo });
  const dep = (caminhos: Record<string, string>, copias: string[] = []) => ({
    caminho: (f: File) => caminhos[f.name] ?? "",
    copiar: async (f: File) => {
      copias.push(f.name);
      return "/Users/g/Library/Application Support/Podium/anexos/s1/20261129-000000.000-" + f.name.replace(/\W+/g, "-");
    },
  });

  it("arquivo comum do disco: caminho direto, nada copiado", async () => {
    const copias: string[] = [];
    const r = await anexar([arq("a b.png")], dep({ "a b.png": "/Users/g/Downloads/a b.png" }, copias));
    expect(copias).toEqual([]);
    expect(r.texto).toBe("/Users/g/Downloads/a\\ b.png ");
    expect(r.anexados[0]).toMatchObject({ nome: "a b.png", copiado: false });
  });

  it("caso 2: miniatura do print (TemporaryItems) → usa o caminho da CÓPIA, nunca o volátil", async () => {
    const vol = "/var/folders/27/x/T/TemporaryItems/NSIRD_screencaptureui_AbC/Screenshot 2026-11-29 at 00.27.03.png";
    const copias: string[] = [];
    const f = arq("Screenshot 2026-11-29 at 00.27.03.png");
    const r = await anexar([f], dep({ [f.name]: vol }, copias));
    expect(copias).toEqual([f.name]);
    expect(r.texto).not.toContain("TemporaryItems");
    expect(r.texto).toContain("Application\\ Support/Podium/anexos/s1/");
    expect(r.anexados[0]).toMatchObject({ copiado: true, miniatura: f });
  });

  it("caso 4: sem caminho (imagem de página do navegador) → grava os bytes", async () => {
    const copias: string[] = [];
    const r = await anexar([arq("image.png")], dep({}, copias));
    expect(copias).toEqual(["image.png"]);
    expect(r.anexados).toHaveLength(1);
    expect(r.falhas).toEqual([]);
  });

  it("sem caminho e que não é imagem/PDF: erro claro de tipo, sem tentar copiar", async () => {
    const copias: string[] = [];
    const r = await anexar([arq("x.txt", "text/plain")], dep({}, copias));
    expect(copias).toEqual([]);
    expect(r.texto).toBe("");
    expect(r.falhas[0]).toMatchObject({ nome: "x.txt" });
    expect(r.falhas[0].motivo).toMatch(/imagem|PDF/);
  });

  it("caminho volátil de arquivo que não é imagem/PDF: segue por caminho direto (comportamento antigo)", async () => {
    const copias: string[] = [];
    const r = await anexar([arq("notas.txt", "text/plain")], dep({ "notas.txt": "/tmp/notas.txt" }, copias));
    expect(copias).toEqual([]);
    expect(r.texto).toBe("/tmp/notas.txt ");
  });

  it("maior que 20 MB: erro em português antes de ler os bytes", async () => {
    const copias: string[] = [];
    const grande = arq("g.png");
    Object.defineProperty(grande, "size", { value: MAX_ANEXO + 1 });
    const r = await anexar([grande], dep({}, copias));
    expect(copias).toEqual([]);
    expect(r.falhas[0].motivo).toMatch(/20 MB/);
  });

  it("falha da cópia no daemon vira motivo legível; os outros arquivos entram", async () => {
    const r = await anexar([arq("a.png"), arq("b.png")], {
      caminho: () => "",
      copiar: async (f) => {
        if (f.name === "a.png") throw new ApiError(400, "invalid_request", "só imagem (PNG, JPEG, GIF, WebP) e PDF podem ser anexados");
        return "/p/b.png";
      },
    });
    expect(r.texto).toBe("/p/b.png ");
    expect(r.falhas).toEqual([{ nome: "a.png", motivo: "só imagem (PNG, JPEG, GIF, WebP) e PDF podem ser anexados" }]);
  });

  it("daemon antigo (rota inexistente ou 501): diz que o daemon precisa reiniciar", async () => {
    for (const e of [new ApiError(404, "not_found", "rota inexistente: /v1/sessions/s1/anexos"), new ApiError(501, "not_implemented", "x")]) {
      const r = await anexar([arq("a.png")], { caminho: () => "", copiar: async () => Promise.reject(e) });
      expect(r.falhas[0].motivo).toMatch(/reinici/i);
    }
  });

  it("daemon fora do ar: motivo claro", async () => {
    const r = await anexar([arq("a.png")], { caminho: () => "", copiar: async () => Promise.reject(new ApiError(0, "network", "Não consegui falar com o daemon.")) });
    expect(r.falhas[0].motivo).toBe("Não consegui falar com o daemon.");
  });

  it("caminho direto com caractere de controle: recusado, nunca vira comando no pty", async () => {
    const r = await anexar([arq("a.png")], dep({ "a.png": "/Users/g/a\nrm -rf ~.png" }));
    expect(r.texto).toBe("");
    expect(r.falhas).toHaveLength(1);
  });

  it("ordem preservada e dois arquivos: um direto, um copiado", async () => {
    const r = await anexar([arq("a.png"), arq("b.png")], dep({ "a.png": "/Users/g/a.png", "b.png": "/tmp/b.png" }));
    expect(r.texto.startsWith("/Users/g/a.png ")).toBe(true);
    expect(r.anexados.map((x) => x.copiado)).toEqual([false, true]);
  });
});
