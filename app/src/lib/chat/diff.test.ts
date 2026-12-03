import { describe, expect, it } from "vitest";
import type { DiffArquivo, DiffLinha } from "@contrato/types";
import { avisoDoArquivo, chaveDaLinha, localDaLinha, montarPedidoDeComentarios } from "./diff";

const add = (b: number, texto: string): DiffLinha => ({ t: "+", texto, a: 0, b });
const del = (a: number, texto: string): DiffLinha => ({ t: "-", texto, a, b: 0 });
const arq = (o: Partial<DiffArquivo>): DiffArquivo => ({ caminho: "x.go", status: "modificado", binario: false, adicoes: 1, remocoes: 0, ...o });

describe("avisoDoArquivo (limites e omissões do daemon)", () => {
  it.each([
    ["segredo", arq({ omitido: "segredo" }), /segredo.*não é exibido/i],
    ["acima do teto por arquivo", arq({ omitido: "grande" }), /grande demais/i],
    ["acima do teto total", arq({ omitido: "limite" }), /teto \(2 MB\)/],
    ["binário", arq({ binario: true }), /binário/i],
    ["sem mudança de conteúdo", arq({ adicoes: 0, remocoes: 0 }), /sem mudança/i],
  ])("%s mostra aviso", (_n, a, re) => expect(avisoDoArquivo(a)).toMatch(re));
  it("arquivo normal não tem aviso", () => expect(avisoDoArquivo(arq({}))).toBeNull());
});

describe("montarPedidoDeComentarios", () => {
  it("sem comentário (ou só em branco) não gera mensagem", () => {
    expect(montarPedidoDeComentarios([])).toBe("");
    expect(montarPedidoDeComentarios([{ caminho: "a.go", linha: add(3, "x"), comentario: "   " }])).toBe("");
  });

  it("junta tudo numa mensagem só, agrupada por arquivo e ordenada por linha, com o local e a linha citada", () => {
    const msg = montarPedidoDeComentarios([
      { caminho: "a.go", linha: add(20, "return nil"), comentario: "trate o erro" },
      { caminho: "b.ts", linha: add(1, "const x = 1"), comentario: "renomeie" },
      { caminho: "a.go", linha: del(5, "old()"), comentario: "por que saiu?" },
    ]);
    expect(msg).toBe(
      "Revisei o diff e deixei 3 comentários. Resolva cada ponto e me diga o que mudou:\n\n" +
        "a.go:5 (linha removida)\n> old()\npor que saiu?\n\n" +
        "a.go:20\n> return nil\ntrate o erro\n\n" +
        "b.ts:1\n> const x = 1\nrenomeie",
    );
  });

  it("singular com um comentário e linha longa citada é cortada", () => {
    const msg = montarPedidoDeComentarios([{ caminho: "a.go", linha: add(2, "y".repeat(300)), comentario: "curto" }]);
    expect(msg.startsWith("Revisei o diff e deixei 1 comentário.")).toBe(true);
    expect(msg).toContain(`> ${"y".repeat(160)}…`);
    expect(msg).not.toContain("y".repeat(161));
  });
});

describe("chave e local da linha", () => {
  it("o mesmo número em lados diferentes não colide", () => {
    expect(chaveDaLinha(add(7, ""))).not.toBe(chaveDaLinha(del(7, "")));
    expect(localDaLinha("a.go", del(7, ""))).toBe("a.go:7 (linha removida)");
  });
});
