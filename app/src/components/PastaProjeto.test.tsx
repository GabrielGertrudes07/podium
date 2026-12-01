// Plano 86: funções puras do navegador de pastas (expectativas escritas à mão).
import { describe, expect, it } from "vitest";
import { pastaAtual, problemaNoNome, trechos } from "./PastaProjeto";

describe("navegador de pastas", () => {
  it("pastaAtual: a pasta navegada é a do último trecho completo", () => {
    expect(pastaAtual("~/Projetos/po")).toBe("~/Projetos");
    expect(pastaAtual("~/Projetos/")).toBe("~/Projetos");
    expect(pastaAtual("~")).toBe("~");
    expect(pastaAtual("/usr/lo")).toBe("/usr");
    expect(pastaAtual("/")).toBe("/");
    expect(pastaAtual("projetos")).toBe("~"); // inválido: cai no início
  });

  it("trechos: cada parte clicável leva ao caminho até ela, com barra final", () => {
    expect(trechos("~/Projetos/app")).toEqual([
      { nome: "~", caminho: "~/" },
      { nome: "Projetos", caminho: "~/Projetos/" },
      { nome: "app", caminho: "~/Projetos/app/" },
    ]);
    expect(trechos("/usr/local")).toEqual([
      { nome: "/", caminho: "/" },
      { nome: "usr", caminho: "/usr/" },
      { nome: "local", caminho: "/usr/local/" },
    ]);
    expect(trechos("/")).toEqual([{ nome: "/", caminho: "/" }]);
  });

  it("problemaNoNome: vazio, barra, ponto e dois pontos são recusados; nome comum passa", () => {
    expect(problemaNoNome("  ")).toMatch(/Digite um nome/);
    expect(problemaNoNome("a/b")).toMatch(/barra/);
    expect(problemaNoNome(".")).toMatch(/outro nome/);
    expect(problemaNoNome("..")).toMatch(/outro nome/);
    expect(problemaNoNome("meu-app")).toBe("");
  });
});
