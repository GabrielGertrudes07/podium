import { beforeEach, describe, expect, it, vi } from "vitest";
import { apagarRascunho, gravarRascunho, guardarAnexosPendentes, lerAnexosPendentes, lerRascunho, limparRascunhosVelhos } from "./rascunho";

const DIA = 24 * 60 * 60 * 1000;
const agora = new Date("2026-11-30T12:00:00Z");
beforeEach(() => { localStorage.clear(); vi.restoreAllMocks(); });

describe("rascunho", () => {
  it("grava com data UTC e lê de volta; sessões não se misturam", () => {
    gravarRascunho("a", "oi", agora);
    gravarRascunho("b", "tchau", agora);
    expect(lerRascunho("a")).toBe("oi");
    expect(lerRascunho("b")).toBe("tchau");
    expect(lerRascunho("c")).toBe("");
    expect(JSON.parse(localStorage.getItem("podium:rascunho:a")!)).toEqual({ texto: "oi", atualizado_em: "2026-11-30T12:00:00.000Z" });
  });
  it("texto vazio e apagar removem a chave", () => {
    gravarRascunho("a", "oi");
    gravarRascunho("a", "");
    expect(localStorage.getItem("podium:rascunho:a")).toBeNull();
    gravarRascunho("a", "oi");
    apagarRascunho("a");
    expect(localStorage.getItem("podium:rascunho:a")).toBeNull();
  });
  it.each([
    ["13 dias", 13 * DIA, true],
    ["15 dias", 15 * DIA, false],
  ])("limpeza: rascunho de %s", (_n, idade, fica) => {
    gravarRascunho("x", "texto", new Date(agora.getTime() - idade));
    localStorage.setItem("outra:chave", "1");
    limparRascunhosVelhos(agora);
    expect(lerRascunho("x") !== "").toBe(fica);
    expect(localStorage.getItem("outra:chave")).toBe("1");
  });
  it("limpeza apaga JSON estragado do prefixo", () => {
    localStorage.setItem("podium:rascunho:lixo", "{não é json");
    limparRascunhosVelhos(agora);
    expect(localStorage.getItem("podium:rascunho:lixo")).toBeNull();
  });
  it("lê JSON estragado como vazio", () => {
    localStorage.setItem("podium:rascunho:lixo", "{não é json");
    expect(lerRascunho("lixo")).toBe("");
  });
  it("localStorage que lança não propaga exceção", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("x"); });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("x"); });
    vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("x"); });
    expect(lerRascunho("a")).toBe("");
    expect(() => gravarRascunho("a", "t")).not.toThrow();
    expect(() => apagarRascunho("a")).not.toThrow();
    expect(() => limparRascunhosVelhos()).not.toThrow();
  });
  it("anexos pendentes: guarda por sessão e esvaziar remove", () => {
    const x = { id: "a1", nome: "n", previa: null, anexo: { name: "n", path: "/p" } };
    guardarAnexosPendentes("s", [x]);
    expect(lerAnexosPendentes("s")).toEqual([x]);
    expect(lerAnexosPendentes("t")).toEqual([]);
    guardarAnexosPendentes("s", []);
    expect(lerAnexosPendentes("s")).toEqual([]);
  });
});

describe("envio em curso (revisão do PR #160, item 1)", () => {
  beforeEach(() => localStorage.clear());
  it("envio que falha depois de a sessão trocar leva o texto para a nova; envio que dá certo não deixa nada", async () => {
    const { iniciarEnvio, envioEmCurso, gravarRascunho: gravar, lerRascunho: ler } = await import("./rascunho");
    gravar("old", "texto");
    const fim = iniciarEnvio("old", "texto");
    envioEmCurso("old")!.rotacionadoPara = "new"; // o que moverRascunho registra quando a troca cai dentro do envio
    fim(false);
    expect(ler("new")).toBe("texto");
    expect(ler("old")).toBe("");
    expect(envioEmCurso("old")).toBeNull();

    gravar("a", "x");
    const fim2 = iniciarEnvio("a", "x");
    envioEmCurso("a")!.rotacionadoPara = "b";
    fim2(true); // entregue: quem apaga é o Compositor; aqui nada vai para a nova
    expect(ler("b")).toBe("");
  });
});
